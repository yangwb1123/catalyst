//go:build linux && !android

package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventoryleasefiles "forgeos/forge-core/internal/deviceinventory/leasefiles"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementdispatch "forgeos/forge-core/internal/deviceplacement/dispatch"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	"forgeos/forge-core/internal/executionleaseregistry"
	"forgeos/forge-core/internal/runnertransport"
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

// TestRunAcceptedExecuteRunnerTransportAdmissionAcrossClients crosses the
// accepted EXECUTE + P4 boundary with one already fenced lease and one D3
// transport observation. Core, Runtime CLI, and Runtime TUI consume the same
// display-only value; releasing the proof turns the same request inactive.
func TestRunAcceptedExecuteRunnerTransportAdmissionAcrossClients(t *testing.T) {
	configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredRuntime == "" {
		t.Skip("Runner transport admission E2E requires a configured Forge Runtime binary for durable Run binding")
	}
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-runner-transport-admission-e2e")
	runtimeStateDir := filepath.Join(root, "runtime-state-runner-transport-admission-e2e")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := runnerTransportAdmissionRuntimeExecutable(t, root, runtimeStateDir, configuredRuntime)
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	conversationID, runID := seedRunnerTransportAdmissionRun(t, root, runtimeStateDir, runtimeExecutable, configuredRuntime, owner)
	registryPath, leasePath, entry := claimRunnerTransportAdmissionLease(t, owner, conversationID, runID)
	config := runnerTransportAdmissionServerConfig(t, issuer, ssoClient, stateDir, runtimeStateDir, runtimeExecutable, registryPath, leasePath)
	ready := startRunnerTransportAdmissionServer(t, config)

	request := runnerTransportAdmissionE2ERequest(t, owner, entry)
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	post := newRunnerTransportAdmissionPost(t, client, token, ready.Listen, request.ConversationID, request.RunID)
	status, responseBody := post(body)
	assertRunnerTransportAdmissionResponse(t, status, responseBody, request, entry, owner)

	runRunnerTransportAdmissionClients(t, runtimeExecutable, configuredRuntime, ready.Listen, token, body, request, entry, owner)
	releaseRunnerTransportAdmissionLease(t, client, token, ready.Listen, entry)
	status, responseBody = post(body)
	assertReleasedRunnerTransportAdmission(t, status, responseBody)
}

func runnerTransportAdmissionRuntimeExecutable(t *testing.T, root, runtimeStateDir, configuredRuntime string) string {
	t.Helper()
	runtimeExecutable := filepath.Join(root, "forge-runtime-runner-transport-admission-e2e")
	if configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	return runtimeExecutable
}

func transportAdmissionRuntimeBridge(t *testing.T, root, runtimeStateDir, runtimeExecutable string) (*runtimebridge.Client, string, string) {
	t.Helper()
	projectPath, projectID, _ := seedRuntimeConversationScopes(t, runtimeExecutable, runtimeStateDir)
	if err := os.WriteFile(filepath.Join(projectPath, "README.md"), []byte("deterministic Runner transport admission fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridgeStateDir := filepath.Join(root, "bridge-state-runner-transport-admission-e2e")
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

func seedRunnerTransportAdmissionRun(t *testing.T, root, runtimeStateDir, runtimeExecutable, configuredRuntime string, owner deviceidentity.Owner) (string, string) {
	t.Helper()
	conversationID := "conversation-transport-admission-e2e"
	runID := "run-transport-admission-e2e"
	if configuredRuntime == "" {
		return conversationID, runID
	}
	bridge, projectPath, projectID := transportAdmissionRuntimeBridge(t, root, runtimeStateDir, runtimeExecutable)
	conversation, err := bridge.CreateOwnedConversation(context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		model.ConversationScope{Kind: "project", ID: projectID}, "Runner transport admission E2E", "runner-transport-admission-e2e-create")
	if err != nil {
		t.Fatalf("create Runtime conversation for transport admission E2E: %v", err)
	}
	conversationID = conversation.ID
	prompt, _, replayed, err := bridge.AppendOwnedPrompt(
		context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		conversationID, "review this Runner transport admission", "runner-transport-admission-e2e-prompt", 1,
	)
	if err != nil || replayed || prompt.ID == "" {
		t.Fatalf("append Runtime Prompt for transport admission E2E: prompt=%#v replayed=%v err=%v", prompt, replayed, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	command := exec.CommandContext(ctx, runtimeExecutable,
		"--state-dir", runtimeStateDir, "--json", "--idempotency-key", "runner-transport-admission-e2e-start",
		"-C", projectPath, "run", "start", conversationID, prompt.ID, "--read", "README.md")
	command.Env = []string{}
	output, err := command.CombinedOutput()
	cancel()
	if err != nil || len(output) == 0 {
		t.Fatalf("seed deterministic transport admission Run: %v: %s", err, output)
	}
	page, err := bridge.OwnedConversationRuns(
		context.Background(),
		model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		conversationID, nil, 25,
	)
	if err != nil || len(page.Runs) != 1 || page.Runs[0].PromptID != prompt.ID {
		t.Fatalf("read seeded transport admission Run page=%#v err=%v", page, err)
	}
	return conversationID, page.Runs[0].RunID
}

func claimRunnerTransportAdmissionLease(t *testing.T, owner deviceidentity.Owner, conversationID, runID string) (string, string, executionleaseregistry.RegistryEntry) {
	t.Helper()
	state := lifecycleRegistrySourceState(t, owner, "device-a", "runner-a", 1)
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{state})
	leasePath := filepath.Join(filepath.Dir(registryPath), "leases.json")
	leaseAdapter, err := inventoryleasefiles.NewPersistedExecutionLeaseRegistryFileSetWriteAdapterWithTokenSource(
		leasePath, owner, func() (string, error) { return "token-transport-admission-a", nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	now := uint64(time.Now().UnixMilli())
	entry, replayed, err := leaseAdapter.Claim(context.Background(), executionleaseregistry.ClaimRequest{
		ConversationID: conversationID, RunID: runID, AttemptID: "attempt-transport-admission-e2e",
		IdempotencyKey: "transport-admission-claim-key-00001", RequestSHA256: executionleaseregistry.RequestDigest([]byte("transport-admission-claim")),
		IssuedAtMS: now - 1_000, TTLMS: 30_000,
	}, []executionleaseregistry.ClaimCandidate{{DeviceID: "device-a", InstanceID: "runner-a", Revision: 1, Generation: 1, HeartbeatSequence: 1}})
	if err != nil || replayed {
		t.Fatalf("transport admission lease entry=%#v replayed=%v err=%v", entry, replayed, err)
	}
	return registryPath, leasePath, entry
}

func runnerTransportAdmissionServerConfig(
	t *testing.T, issuer string, ssoClient *http.Client, stateDir, runtimeStateDir, runtimeExecutable, registryPath, leasePath string,
) Config {
	t.Helper()
	activation := acceptedInventoryActivation()
	activation.Mode = devicefabricgate.ModeExecute
	activation.P4 = devicefabricgate.Decision{Status: "accepted", AcceptanceID: "p4-runner-transport-admission-e2e-001", AcceptedAtUnixMS: 1}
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
		DeviceInventoryLifecycleRegistryFile: registryPath, DeviceExecutionLeaseRegistryFile: leasePath,
	}
}

func startRunnerTransportAdmissionServer(t *testing.T, config Config) Ready {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	readyChannel := make(chan Ready, 1)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, config, func(ready Ready) error {
			readyChannel <- ready
			return nil
		})
	}()
	var ready Ready
	select {
	case ready = <-readyChannel:
	case err := <-result:
		t.Fatalf("runner transport admission E2E server failed before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("runner transport admission E2E server did not announce readiness")
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})
	return ready
}

func newRunnerTransportAdmissionPost(t *testing.T, client *http.Client, token, listen, conversationID, runID string) func([]byte) (int, []byte) {
	t.Helper()
	return func(payload []byte) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost,
			listen+runnerTransportAdmissionPathIDsURL(conversationID, runID),
			strings.NewReader(string(payload)))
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

func assertRunnerTransportAdmissionResponse(t *testing.T, status int, responseBody []byte, request placementdispatch.RunnerTransportAdmissionRequest, entry executionleaseregistry.RegistryEntry, owner deviceidentity.Owner) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("runner transport admission status=%d body=%q", status, responseBody)
	}
	var observation placementdispatch.RunnerTransportAdmissionObservation
	if err := json.Unmarshal(responseBody, &observation); err != nil {
		t.Fatalf("decode runner transport admission: %v body=%q", err, responseBody)
	}
	assertRunnerTransportAdmissionE2EReady(t, observation, request, entry, owner)
	for _, forbidden := range []string{"fencing_token", "argv", "workspace", "payload_body"} {
		if strings.Contains(string(responseBody), forbidden) {
			t.Fatalf("runner transport admission leaked %q: %q", forbidden, responseBody)
		}
	}
}

func runRunnerTransportAdmissionClients(
	t *testing.T, runtimeExecutable, configuredRuntime, listen, token string, body []byte,
	request placementdispatch.RunnerTransportAdmissionRequest, entry executionleaseregistry.RegistryEntry, owner deviceidentity.Owner,
) {
	t.Helper()
	if configuredRuntime != "" {
		runForgeRuntimeRunnerTransportAdmissionRemoteCLI(t, runtimeExecutable, listen, token, body, request, entry, owner)
		runForgeRuntimeRunnerTransportAdmissionRemoteTUI(t, runtimeExecutable, listen, token, body, request, entry)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleRunnerTransportAdmissionE2EWithToken(t, listen, token, request, owner)
		if configuredRuntime != "" {
			runForgeConsoleRunnerTransportAdmissionGateE2EWithToken(t, listen, token, request)
		}
	}
}

func releaseRunnerTransportAdmissionLease(t *testing.T, client *http.Client, token, listen string, entry executionleaseregistry.RegistryEntry) {
	t.Helper()
	releaseBody, err := json.Marshal(schedulerSelectionLeaseReleaseRequest{
		ConversationID: entry.ConversationID, RunID: entry.RunID, AttemptID: entry.AttemptID,
		TargetID: entry.Grant.TargetID, Epoch: entry.Grant.Epoch, FencingToken: entry.Grant.FencingToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	releaseRequest, err := http.NewRequest(http.MethodPost, listen+schedulerSelectionLeaseReleasePath, strings.NewReader(string(releaseBody)))
	if err != nil {
		t.Fatal(err)
	}
	releaseRequest.Header.Set("Authorization", "Bearer "+token)
	releaseRequest.Header.Set("Content-Type", "application/json")
	releaseRequest.Header.Set("Idempotency-Key", "transport-admission-release-key-00001")
	releaseResponse, err := client.Do(releaseRequest)
	if err != nil {
		t.Fatal(err)
	}
	releasePayload, err := io.ReadAll(releaseResponse.Body)
	_ = releaseResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if releaseResponse.StatusCode != http.StatusOK {
		t.Fatalf("runner transport admission release status=%d body=%q", releaseResponse.StatusCode, releasePayload)
	}
}

func assertReleasedRunnerTransportAdmission(t *testing.T, status int, responseBody []byte) {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("released runner transport admission status=%d body=%q", status, responseBody)
	}
	var observation placementdispatch.RunnerTransportAdmissionObservation
	if err := json.Unmarshal(responseBody, &observation); err != nil {
		t.Fatal(err)
	}
	if err := observation.Validate(); err != nil || observation.AdmissionReady || observation.LeaseActive ||
		!containsAdmissionReason(observation.RejectionReasons, "lease_inactive_at_evaluated_time") ||
		observation.Authority != (placementdispatch.RunnerTransportAdmissionAuthority{}) {
		t.Fatalf("released runner transport admission=%#v err=%v", observation, err)
	}
}

func runnerTransportAdmissionPathIDsURL(conversationID, runID string) string {
	return "/api/v1/conversations/" + conversationID + "/runs/" + runID + "/runner-transport-admission/preview"
}

func runnerTransportAdmissionE2ERequest(t *testing.T, owner deviceidentity.Owner, entry executionleaseregistry.RegistryEntry) placementdispatch.RunnerTransportAdmissionRequest {
	t.Helper()
	path := placementdispatch.TransportPayloadBindingPath(entry.Grant.TargetID)
	payload := []byte(`{"attempt_id":"attempt-transport-admission-e2e","command_id":"command-transport-admission-e2e-1","target_id":"runner-a"}`)
	timestamp := time.Now().Unix()
	// secret-scan:ignore — deterministic HMAC fixture, never used outside this test.
	const secret = "runner-transport-admission-e2e-secret"
	signature, err := runnertransport.Sign(secret, http.MethodPost, path, timestamp, "transport-admission-e2e-nonce", payload)
	if err != nil {
		t.Fatal(err)
	}
	transport, err := runnertransport.Verify(secret, http.MethodPost, path, runnertransport.Envelope{
		TS: timestamp, Nonce: "transport-admission-e2e-nonce", Sig: signature, Payload: json.RawMessage(payload),
	}, timestamp, runnertransport.NewReplayCache(4))
	if err != nil {
		t.Fatal(err)
	}
	command := placementrunner.RunnerExecutionCommand{
		V: 1, CommandID: "command-transport-admission-e2e-1",
		LeaseProof: placementrunner.RunnerExecutionLeaseProof{
			AttemptID: entry.AttemptID, TargetID: entry.Grant.TargetID, Epoch: entry.Grant.Epoch, FencingToken: entry.Grant.FencingToken,
		},
		IdempotencyKey: entry.RunID + ":" + entry.AttemptID + ":command-transport-admission-e2e-1",
		WorkspaceRef:   "workspace-transport-admission-e2e", Argv: []string{"forge-task", "--prompt-ref", "prompt-transport-admission-e2e"},
		TimeoutMS: 5_000, MaxOutputBytes: 65_536,
	}
	return placementdispatch.RunnerTransportAdmissionRequest{
		Owner: ownerToPlacement(owner), ConversationID: entry.ConversationID, RunID: entry.RunID, AttemptID: entry.AttemptID,
		AttemptState: "accepted", Command: command,
		Lease:     placementdispatch.RunnerDispatchAdmissionLease{TargetID: entry.InstanceID, Epoch: entry.Grant.Epoch, IssuedAtMS: entry.Grant.IssuedAtMS, ExpiresAtMS: entry.Grant.ExpiresAtMS, Current: true, Active: true},
		Transport: transport, ExpectedPayloadSHA256: transport.PayloadSHA256, EvaluatedAtMS: 1,
	}
}

func assertRunnerTransportAdmissionE2EReady(t *testing.T, observation placementdispatch.RunnerTransportAdmissionObservation, request placementdispatch.RunnerTransportAdmissionRequest, entry executionleaseregistry.RegistryEntry, owner deviceidentity.Owner) {
	t.Helper()
	if err := observation.Validate(); err != nil || !observation.AdmissionReady || !observation.TransportBindingValid || !observation.LeaseProofCurrent || !observation.LeaseActive ||
		!observation.CommandBindingValid || !observation.AttemptStateAdmissible || observation.ConversationID != request.ConversationID || observation.RunID != request.RunID || observation.AttemptID != request.AttemptID ||
		observation.TargetID != entry.Grant.TargetID || observation.LeaseEpoch != entry.Grant.Epoch || observation.Owner != ownerToPlacement(owner) || observation.TransportPath != placementdispatch.TransportPayloadBindingPath(entry.Grant.TargetID) ||
		observation.Authority != (placementdispatch.RunnerTransportAdmissionAuthority{}) || len(observation.RejectionReasons) != 0 {
		t.Fatalf("runner transport admission observation=%#v err=%v", observation, err)
	}
}

func runForgeRuntimeRunnerTransportAdmissionRemoteCLI(t *testing.T, executable, apiURL, accessToken string, body []byte, request placementdispatch.RunnerTransportAdmissionRequest, entry executionleaseregistry.RegistryEntry, owner deviceidentity.Owner) {
	t.Helper()
	inputPath := filepath.Join(t.TempDir(), "runner-transport-admission-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write Runner transport admission request for Runtime CLI: %v", err)
	}
	output, stderr, err := runForgeRuntimeCLI(t, executable, apiURL, accessToken, t.TempDir(), "--json", "remote", "placement", "runner-transport-admission-preview", "--input", inputPath)
	if err != nil {
		t.Fatalf("authenticated Runner transport admission Runtime CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var value placementdispatch.RunnerTransportAdmissionObservation
	if err := json.Unmarshal([]byte(output), &value); err != nil {
		t.Fatalf("decode Runner transport admission Runtime CLI: %v stdout=%q", err, output)
	}
	assertRunnerTransportAdmissionE2EReady(t, value, request, entry, owner)
}

func runForgeRuntimeRunnerTransportAdmissionRemoteTUI(t *testing.T, executable, apiURL, accessToken string, body []byte, request placementdispatch.RunnerTransportAdmissionRequest, entry executionleaseregistry.RegistryEntry) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("Runner transport admission TUI E2E requires script: %v", err)
	}
	inputPath := filepath.Join(t.TempDir(), "runner-transport-admission-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write Runner transport admission request for TUI: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript, "-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("open " + request.ConversationID + "\nrunner-transport-admission-remote-preview --input " + inputPath + "\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated Runner transport admission TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Runner transport admission TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{"Runner transport admission", "target=" + entry.Grant.TargetID, "ready=true", "transport payload, fencing token, argv, workspace, and output withheld"} {
		if !strings.Contains(output, want) {
			t.Fatalf("Runner transport admission TUI output omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, entry.Grant.FencingToken) || strings.Contains(output, "fencing_token") || strings.Contains(output, "prompt-transport-admission-e2e") {
		t.Fatalf("Runner transport admission TUI leaked proof or command material: %q", output)
	}
}

func runForgeConsoleRunnerTransportAdmissionE2EWithToken(t *testing.T, apiURL, token string, request placementdispatch.RunnerTransportAdmissionRequest, owner deviceidentity.Owner) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "Runner transport admission E2E")
	input := struct {
		APIURL      string                                            `json:"api_url"`
		AccessToken string                                            `json:"access_token"`
		Owner       model.Owner                                       `json:"owner"`
		Request     placementdispatch.RunnerTransportAdmissionRequest `json:"request"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner: model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}, Request: request,
	}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "runner-transport-admission-e2e-input.json",
		"encode Flutter Runner transport admission input: %v", "write Flutter Runner transport admission input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_RUNNER_TRANSPORT_ADMISSION_E2E_INPUT="+inputPath,
		"Flutter Runner transport admission E2E failed", "Runner transport admission Flutter output exceeded the size limit",
		"test", "--no-pub", "test/forge_runner_transport_admission_api_e2e_test.dart")
}

func runForgeConsoleRunnerTransportAdmissionGateE2EWithToken(
	t *testing.T, apiURL, token string, request placementdispatch.RunnerTransportAdmissionRequest,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "Runner transport admission Gate E2E")
	input := struct {
		APIURL      string                                            `json:"api_url"`
		AccessToken string                                            `json:"access_token"`
		Request     placementdispatch.RunnerTransportAdmissionRequest `json:"request"`
	}{APIURL: apiURL, AccessToken: token, Request: request}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "runner-transport-admission-gate-e2e-input.json",
		"encode Flutter Runner transport admission Gate input: %v", "write private Flutter Runner transport admission Gate input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_RUNNER_TRANSPORT_ADMISSION_GATE_E2E_INPUT="+inputPath,
		"Flutter Runner transport admission Gate E2E failed", "Runner transport admission Gate Flutter output exceeded the size limit",
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_runner_transport_admission_gate_e2e_test.dart")
}
