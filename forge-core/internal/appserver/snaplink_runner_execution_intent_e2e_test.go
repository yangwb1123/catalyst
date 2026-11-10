//go:build linux && !android

package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/runtimebridge"
	"forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunAcceptedExecuteRunnerExecutionIntentAcrossClients crosses the
// accepted EXECUTE + P4 assembly with one owner-bound Prompt/Run/Runner
// binding. Core, Runtime CLI/TUI, and the opt-in Console API consume the same
// metadata-only result. No lease, selection, command persistence, transport,
// execution, or Audit authority is enabled by this route.
func TestRunAcceptedExecuteRunnerExecutionIntentAcrossClients(t *testing.T) {
	configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredRuntime == "" {
		t.Skip("Runner execution-intent E2E requires a configured Forge Runtime binary for durable Prompt/Run binding")
	}
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-runner-execution-intent-e2e")
	runtimeStateDir := filepath.Join(root, "runtime-state-runner-execution-intent-e2e")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := runnerExecutionIntentRuntimeExecutable(t, root, runtimeStateDir, configuredRuntime)
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	conversationID, promptID, runID := seedRunnerExecutionIntentRun(t, root, runtimeStateDir, runtimeExecutable, owner)
	state := lifecycleRegistrySourceState(t, owner, "device-a", "runner-execution-intent-e2e", 1)
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{state})
	config := runnerExecutionIntentServerConfig(t, issuer, ssoClient, stateDir, runtimeStateDir, runtimeExecutable, registryPath)
	ready := startRunnerExecutionIntentServer(t, config)

	request := acceptedRunnerExecutionIntentRequest(owner, conversationID, promptID, runID)
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	post := newRunnerExecutionIntentPost(t, client, token, ready.Listen, conversationID, runID)
	status, responseBody := post(body)
	assertRunnerExecutionIntentResponse(t, status, responseBody, request, owner)
	runRunnerExecutionIntentClients(t, configuredRuntime, runtimeExecutable, ready.Listen, token, body, request, owner)
}

func runnerExecutionIntentRuntimeExecutable(t *testing.T, root, runtimeStateDir, configuredRuntime string) string {
	t.Helper()
	runtimeExecutable := filepath.Join(root, "forge-runtime-runner-execution-intent-e2e")
	runtimeExecutable = configuredRuntime
	initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	return runtimeExecutable
}

func executionIntentRuntimeBridge(t *testing.T, root, runtimeStateDir, runtimeExecutable string) (*runtimebridge.Client, string, string) {
	t.Helper()
	projectPath, projectID, _ := seedRuntimeConversationScopes(t, runtimeExecutable, runtimeStateDir)
	if err := os.WriteFile(filepath.Join(projectPath, "README.md"), []byte("deterministic Runner execution-intent fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridgeStateDir := filepath.Join(root, "bridge-state-runner-execution-intent-e2e")
	if err := os.Mkdir(bridgeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bridge, err := runtimebridge.New(runtimebridge.Config{
		Executable: runtimeExecutable, AppServerStateDir: bridgeStateDir, RuntimeStateDir: runtimeStateDir,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return bridge, projectPath, projectID
}

func seedRunnerExecutionIntentRun(t *testing.T, root, runtimeStateDir, runtimeExecutable string, owner deviceidentity.Owner) (string, string, string) {
	t.Helper()
	bridge, projectPath, projectID := executionIntentRuntimeBridge(t, root, runtimeStateDir, runtimeExecutable)
	conversation, err := bridge.CreateOwnedConversation(context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		model.ConversationScope{Kind: "project", ID: projectID}, "Runner execution-intent E2E", "runner-execution-intent-e2e-create")
	if err != nil {
		t.Fatalf("create Runtime conversation for Runner execution-intent E2E: %v", err)
	}
	conversationID := conversation.ID
	prompt, _, replayed, err := bridge.AppendOwnedPrompt(context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		conversationID, "review this Runner execution intent", "runner-execution-intent-e2e-prompt", 1)
	if err != nil || replayed || prompt.ID == "" {
		t.Fatalf("append Runtime Prompt for Runner execution-intent E2E: prompt=%#v replayed=%v err=%v", prompt, replayed, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	command := exec.CommandContext(ctx, runtimeExecutable,
		"--state-dir", runtimeStateDir, "--json", "--idempotency-key", "runner-execution-intent-e2e-start",
		"-C", projectPath, "run", "start", conversationID, prompt.ID, "--read", "README.md")
	command.Env = []string{}
	output, err := command.CombinedOutput()
	cancel()
	if err != nil || len(output) == 0 {
		t.Fatalf("seed deterministic Runner execution-intent Run: %v: %s", err, output)
	}
	bridgeRuns, err := bridge.OwnedConversationRuns(context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		conversationID, nil, 25)
	if err != nil || len(bridgeRuns.Runs) != 1 || bridgeRuns.Runs[0].PromptID != prompt.ID {
		t.Fatalf("read seeded Runner execution-intent Run page=%#v err=%v", bridgeRuns, err)
	}
	return conversationID, prompt.ID, bridgeRuns.Runs[0].RunID
}

func runnerExecutionIntentServerConfig(
	t *testing.T, issuer string, ssoClient *http.Client, stateDir, runtimeStateDir, runtimeExecutable, registryPath string,
) Config {
	t.Helper()
	activation := acceptedInventoryActivation()
	activation.Mode = devicefabricgate.ModeExecute
	activation.P4 = devicefabricgate.Decision{
		Status: "accepted", AcceptanceID: "p4-runner-execution-intent-e2e-001", AcceptedAtUnixMS: 1,
	}
	activation.Evidence.RunnerIsolation = true
	activation.Evidence.LeaseFencing = true
	activation.Evidence.CancellationAndUncertainWork = true
	activation.Evidence.VaultArtifactAuthorization = true
	activation.Evidence.AuditOutbox = true
	return Config{
		ListenAddress: "127.0.0.1:0", StateDir: stateDir, Build: BuildInfo{Version: "test"},
		RuntimeExecutable: runtimeExecutable, RuntimeStateDir: runtimeStateDir,
		SnaplinkIssuer: issuer, SnaplinkAudience: snaplinkForgeTestAudience,
		SnaplinkJWKSURL: issuer + "/.well-known/jwks.json", ExpectedTenantID: snaplinkForgeTestTenant,
		ExpectedSubjectID: snaplinkForgeTestUser, JWKSHTTPClient: ssoClient,
		JWKSRefreshInterval: 24 * time.Hour, DeviceFabricActivation: ptrDeviceFabricRequest(activation),
		DeviceInventoryLifecycleRegistryFile: registryPath,
	}
}

func startRunnerExecutionIntentServer(t *testing.T, config Config) Ready {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	readyChannel := make(chan Ready, 1)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, config, func(ready Ready) error { readyChannel <- ready; return nil })
	}()
	var ready Ready
	select {
	case ready = <-readyChannel:
	case err := <-result:
		t.Fatalf("Runner execution-intent E2E server failed before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("Runner execution-intent E2E server did not announce readiness")
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})
	return ready
}

func newRunnerExecutionIntentPost(t *testing.T, client *http.Client, token, listen, conversationID, runID string) func([]byte) (int, []byte) {
	t.Helper()
	return func(payload []byte) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost,
			listen+runnerExecutionIntentPreviewPathURL(conversationID, runID), strings.NewReader(string(payload)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		value, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, value
	}
}

func assertRunnerExecutionIntentResponse(t *testing.T, status int, responseBody []byte, request placementrunner.RunnerExecutionIntentRequest, owner deviceidentity.Owner) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("Runner execution-intent status=%d body=%q", status, responseBody)
	}
	var observation placementrunner.RunnerExecutionIntentObservation
	if err := json.Unmarshal(responseBody, &observation); err != nil {
		t.Fatalf("decode Runner execution-intent: %v body=%q", err, responseBody)
	}
	assertAcceptedRunnerExecutionIntentE2E(t, observation, request, owner)
	for _, forbidden := range []string{"fencing_token", "argv", "workspace_ref"} {
		if strings.Contains(string(responseBody), forbidden) {
			t.Fatalf("Runner execution-intent leaked %q: %q", forbidden, responseBody)
		}
	}
}

func runRunnerExecutionIntentClients(
	t *testing.T, configuredRuntime, runtimeExecutable, listen, token string, body []byte,
	request placementrunner.RunnerExecutionIntentRequest, owner deviceidentity.Owner,
) {
	t.Helper()
	if configuredRuntime != "" {
		runForgeRuntimeRunnerExecutionIntentRemoteCLI(t, runtimeExecutable, listen, token, body, request, owner)
		runForgeRuntimeRunnerExecutionIntentRemoteTUI(t, runtimeExecutable, listen, token, body, request)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleRunnerExecutionIntentE2EWithToken(t, listen, token, body, request)
		if configuredRuntime != "" {
			runForgeConsoleRunnerExecutionIntentGateE2EWithToken(t, listen, token, request)
		}
	}
}

func runnerExecutionIntentPreviewPathURL(conversationID, runID string) string {
	return "/api/v1/conversations/" + conversationID + "/runs/" + runID + "/runner-execution-intent/preview"
}

func acceptedRunnerExecutionIntentRequest(owner deviceidentity.Owner, conversationID, promptID, runID string) placementrunner.RunnerExecutionIntentRequest {
	attemptID := "attempt-runner-execution-intent-e2e"
	commandID := "command-runner-execution-intent-e2e"
	targetID := "runner-execution-intent-e2e"
	idempotencyKey := runID + ":" + attemptID + ":" + commandID
	command := placementrunner.RunnerExecutionCommand{
		V: 1, CommandID: commandID,
		// secret-scan:ignore — deterministic lease-proof fixture, never used for execution.
		LeaseProof:     placementrunner.RunnerExecutionLeaseProof{AttemptID: attemptID, TargetID: targetID, Epoch: 1, FencingToken: "fence-runner-execution-intent-e2e"},
		IdempotencyKey: idempotencyKey, WorkspaceRef: "workspace-runner-execution-intent-e2e",
		Argv: []string{"forge-task", "--prompt-ref", promptID}, TimeoutMS: 5_000, MaxOutputBytes: 65_536,
	}
	digest, err := (placementrunner.RunnerTerminalCommand{
		V: command.V, CommandID: command.CommandID,
		LeaseProof: placementrunner.RunnerTerminalLeaseProof{
			AttemptID: command.LeaseProof.AttemptID, TargetID: command.LeaseProof.TargetID,
			Epoch: command.LeaseProof.Epoch, FencingToken: command.LeaseProof.FencingToken,
		}, IdempotencyKey: command.IdempotencyKey, WorkspaceRef: command.WorkspaceRef,
		Argv: command.Argv, TimeoutMS: command.TimeoutMS, MaxOutputBytes: command.MaxOutputBytes,
	}).CommandSHA256()
	if err != nil {
		panic("Runner execution-intent E2E command digest: " + err.Error())
	}
	return placementrunner.RunnerExecutionIntentRequest{
		Owner: ownerToPlacement(owner), ConversationID: conversationID,
		Prompt: placementsession.RunIntentPromptReceipt{
			PromptID: promptID, ConversationID: conversationID, Role: "user", AcceptedAtMS: 200,
			IntentID: "intent-runner-execution-intent-e2e", InitialEventID: "event-runner-execution-intent-e2e", InitialEventSequence: 1, InitialEventType: "submitted",
		},
		Run: placementsession.RunIntentRunReference{
			RunID: runID, ConversationID: conversationID, PromptID: promptID, CreatedAtMS: 200,
			LatestSequence: 5, Status: "completed",
		},
		Binding: placementrunner.RunnerExecutionIntentBinding{
			ConversationID: conversationID, PromptID: promptID, RunID: runID, AttemptID: attemptID,
			CommandID: commandID, TargetID: targetID, CommandSHA256: digest, IdempotencyKey: idempotencyKey,
		},
		Command: command,
	}
}

func assertAcceptedRunnerExecutionIntentE2E(t *testing.T, observation placementrunner.RunnerExecutionIntentObservation, request placementrunner.RunnerExecutionIntentRequest, owner deviceidentity.Owner) {
	t.Helper()
	expected, err := placementrunner.ObserveRunnerExecutionIntent(request)
	if err != nil || observation != expected || observation.Owner != ownerToPlacement(owner) {
		t.Fatalf("unexpected Runner execution-intent observation=%#v expected=%#v err=%v", observation, expected, err)
	}
}

func runForgeRuntimeRunnerExecutionIntentRemoteCLI(t *testing.T, executable, apiURL, accessToken string, body []byte, request placementrunner.RunnerExecutionIntentRequest, owner deviceidentity.Owner) {
	t.Helper()
	inputPath := filepath.Join(t.TempDir(), "runner-execution-intent-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	output, stderr, err := runForgeRuntimeCLI(t, executable, apiURL, accessToken, t.TempDir(), "--json", "remote", "runner-execution-intent-preview", "--input", inputPath)
	if err != nil {
		t.Fatalf("authenticated Runner execution-intent Runtime CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var observation placementrunner.RunnerExecutionIntentObservation
	if err := json.Unmarshal([]byte(output), &observation); err != nil {
		t.Fatalf("decode Runner execution-intent Runtime CLI: %v stdout=%q", err, output)
	}
	assertAcceptedRunnerExecutionIntentE2E(t, observation, request, owner)
}

func runForgeRuntimeRunnerExecutionIntentRemoteTUI(t *testing.T, executable, apiURL, accessToken string, body []byte, request placementrunner.RunnerExecutionIntentRequest) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("Runner execution-intent TUI E2E requires script: %v", err)
	}
	inputPath := filepath.Join(t.TempDir(), "runner-execution-intent-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript, "-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("open " + request.ConversationID + "\nrunner-execution-intent-remote-preview --input " + inputPath + "\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated Runner execution-intent TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Runner execution-intent TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{"remote Runner execution intent preview", "conversation=" + request.ConversationID, "prompt_run_binding_valid=true runner_command_binding_valid=true preview_only=true selected_target=none", "execution_authorized=false", "dispatch_performed=false"} {
		if !strings.Contains(output, want) {
			t.Fatalf("Runner execution-intent TUI omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, request.Command.LeaseProof.FencingToken) || strings.Contains(output, request.Command.WorkspaceRef) || strings.Contains(output, request.Command.Argv[0]) {
		t.Fatalf("Runner execution-intent TUI leaked command proof: %q", output)
	}
}

func runForgeConsoleRunnerExecutionIntentE2EWithToken(t *testing.T, apiURL, token string, body []byte, request placementrunner.RunnerExecutionIntentRequest) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "Runner execution-intent E2E")
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, map[string]any{
		"api_url": apiURL, "access_token": token, "request": request,
	}, "runner-execution-intent-e2e-input.json", "", "", "")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_RUNNER_EXECUTION_INTENT_E2E_INPUT="+inputPath,
		"Flutter Runner execution-intent E2E failed", "Runner execution-intent Flutter output exceeded the size limit",
		"test", "--no-pub", "--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_runner_execution_intent_api_e2e_test.dart")
}

func runForgeConsoleRunnerExecutionIntentGateE2EWithToken(t *testing.T, apiURL, token string, request placementrunner.RunnerExecutionIntentRequest) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "Runner execution-intent Gate E2E")
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, map[string]any{
		"api_url": apiURL, "access_token": token, "request": request,
	}, "runner-execution-intent-gate-e2e-input.json", "", "", "")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_RUNNER_EXECUTION_INTENT_GATE_E2E_INPUT="+inputPath,
		"Flutter Runner execution-intent Gate E2E failed", "Runner execution-intent Gate Flutter output exceeded the size limit",
		"test", "--no-pub", "--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_runner_execution_intent_gate_e2e_test.dart")
}
