package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	"forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func runForgeRuntimeRegistryPlacementRemoteCLI(
	t *testing.T,
	executable, apiURL, accessToken string,
	owner model.Owner,
) {
	t.Helper()
	inputPath := filepath.Join(t.TempDir(), "registry-placement-requirements.json")
	if err := os.WriteFile(inputPath, []byte(registryPlacementRequirementsBody(t)), 0o600); err != nil {
		t.Fatalf("write registry placement requirements for Runtime CLI: %v", err)
	}
	output, stderr, err := runForgeRuntimeCLI(
		t,
		executable,
		apiURL,
		accessToken,
		t.TempDir(),
		"--json", "remote", "placement", "registry-preview", "--input", inputPath,
	)
	if err != nil {
		t.Fatalf("authenticated registry placement Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode authenticated registry placement Rust CLI: %v stdout=%q", err, output)
	}
	if !validDevicePlacementRegistryCandidateResult(decoded, sessionOwner(owner), int64(decoded.EvaluatedAtMS)) ||
		len(decoded.Decisions) != 2 || decoded.SelectedDeviceID != nil || decoded.SelectedInstanceID != nil ||
		decoded.Authority != (placementinventory.PersistedInventoryPlacementBatchAuthority{}) {
		t.Fatalf("authenticated registry placement Rust CLI=%#v", decoded)
	}
}

func runForgeRuntimeSchedulerSelectionRemoteCLI(
	t *testing.T,
	executable, apiURL, accessToken string,
	owner model.Owner,
	conversationID, runID string,
) {
	t.Helper()
	var placementRequest devicePlacementRegistryCandidateRequest
	if err := json.Unmarshal([]byte(registryPlacementRequirementsBody(t)), &placementRequest); err != nil {
		t.Fatalf("decode scheduler selection requirements for Runtime CLI: %v", err)
	}
	request := schedulerSelectionPreviewRequest{
		ConversationID: conversationID,
		RunID:          runID,
		AttemptID:      "attempt-1",
		Requirements:   placementRequest.Requirements,
	}
	runForgeRuntimeSchedulerSelectionRemoteCLIWithRequest(
		t, executable, apiURL, accessToken, owner, request,
		schedulerSelectionPreviewExpectation{
			SelectionReason: "no_eligible_candidate",
		},
	)
}

func runForgeRuntimeLifecycleRegistryRemoteCLI(
	t *testing.T,
	executable, apiURL, accessToken, issuer string,
) {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(
		t,
		executable,
		apiURL,
		accessToken,
		t.TempDir(),
		"--json", "remote", "lifecycle-registry", "show",
	)
	if err != nil {
		t.Fatalf("authenticated lifecycle registry Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded lifecycleRegistryCandidateEnvelope
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode authenticated lifecycle registry Rust CLI: %v stdout=%q", err, output)
	}
	if decoded.Owner.Issuer != issuer || decoded.Owner.Subject != snaplinkForgeTestUser ||
		decoded.Owner.TenantID != snaplinkForgeTestTenant || len(decoded.States) != 2 || decoded.SchemaVersion == "" {
		t.Fatalf("authenticated lifecycle registry Rust CLI=%#v", decoded)
	}
}

func runForgeRuntimeLifecycleRegistryRemoteTUI(
	t *testing.T,
	executable, apiURL, accessToken, issuer string,
) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("authenticated lifecycle registry TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("lifecycle-registry show\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated lifecycle registry Rust TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("authenticated lifecycle registry Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"remote lifecycle registry [forge.device-enrollment-heartbeat-lifecycle-file-set/v1]",
		"owner=" + issuer + "/" + snaplinkForgeTestUser,
		"tenant=" + snaplinkForgeTestTenant,
		"states=2",
		"device=device-a",
		"device=device-b",
		"observation_only:",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("authenticated lifecycle registry Rust TUI output omitted %q: %q", want, output)
		}
	}
}

type liveRefreshTUIProcess struct {
	command        *exec.Cmd
	stdin          io.WriteCloser
	stdout, stderr *synchronizedCLIOutput
}

func startLiveRefreshTUI(
	t *testing.T, executable, apiURL, accessToken, label string, timeout time.Duration,
) *liveRefreshTUIProcess {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("%s TUI E2E requires script: %v", label, err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui",
	)
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatalf("%s TUI stdin pipe: %v", label, err)
	}
	var stdoutBuffer, stderrBuffer synchronizedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Start(); err != nil {
		t.Fatalf("%s TUI start: stdout=%q stderr=%q err=%v", label,
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	return &liveRefreshTUIProcess{command: command, stdin: stdin, stdout: &stdoutBuffer, stderr: &stderrBuffer}
}

func (process *liveRefreshTUIProcess) write(t *testing.T, label, input string) {
	t.Helper()
	if _, err := process.stdin.Write([]byte(input)); err != nil {
		t.Fatalf("%s TUI input %q: %v", label, input, err)
	}
}

func (process *liveRefreshTUIProcess) finish(t *testing.T, label string) {
	t.Helper()
	if err := process.stdin.Close(); err != nil {
		t.Fatalf("%s TUI stdin close: %v", label, err)
	}
	if err := process.command.Wait(); err != nil {
		t.Fatalf("%s TUI failed: stdout=%q stderr=%q err=%v", label,
			process.stdout.String(), process.stderr.String(), err)
	}
	if process.stdout.Exceeded() || process.stderr.Exceeded() {
		t.Fatalf("%s TUI output exceeded the size limit", label)
	}
}

func runForgeRuntimePersistedInventoryV2TUILiveRefreshE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, registryPath string,
	owner deviceidentity.Owner,
) {
	t.Helper()
	const label = "live persisted inventory"
	process := startLiveRefreshTUI(t, executable, apiURL, accessToken, label, 45*time.Second)
	process.write(t, label, "inventory read-v2\n")
	waitForTUIOutput(t, process.stdout, "remote device inventory [forge.device-inventory-observation/v2]")

	updated := lifecycleRegistrySourceStateRevision(t, owner, "device-a", "runner-a", 2)
	second := lifecycleRegistrySourceState(t, owner, "device-b", "runner-b", 1)
	writeLifecycleRegistrySourceFileAtPath(t, registryPath, owner,
		[]inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{second, updated})

	process.write(t, label, "sync\nquit\n")
	process.finish(t, label)
	output := process.stdout.String()
	for _, want := range []string{
		"Selected inventory observation refreshed.",
		"revision=2 generation=1 heartbeat=2",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("live persisted inventory TUI output omitted %q: %q", want, output)
		}
	}
}

func runForgeRuntimeClientInstanceViewsTUILiveRefreshE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, clientInstancePath string,
	owner deviceidentity.Owner,
) {
	t.Helper()
	const label = "live client-instance views"
	writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, clientInstanceLiveRefreshRows("001"))

	process := startLiveRefreshTUI(t, executable, apiURL, accessToken, label, 45*time.Second)
	process.write(t, label, "client-instances session-view\n")
	waitForTUIOutput(t, process.stdout, "remote client-instance/session-view [forge.client-instance-session-view/v1]")
	waitForTUIOutput(t, process.stdout, "instance client-cli-live-001:")
	process.write(t, label, "client-instances resource-view\n")
	waitForTUIOutput(t, process.stdout, "remote client-instance/resource-view [forge.client-instance-resource-view/v1]")
	waitForTUIOutput(t, process.stdout, "instance client-web-live-001:")

	writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, clientInstanceLiveRefreshRows("002"))
	process.write(t, label, "sync\nquit\n")
	process.finish(t, label)
	output := process.stdout.String()
	for _, want := range []string{
		"Selected client-instance/session-view refreshed.",
		"Selected client-instance/resource-view refreshed.",
		"instance client-cli-live-002:",
		"instance client-web-live-002:",
		"device device-a: runner=runner-a",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("live client-instance views TUI output omitted %q: %q", want, output)
		}
	}
}

func runForgeRuntimeClientInstanceLiveRefreshPromptE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, clientInstancePath string,
	owner deviceidentity.Owner,
	conversationID string,
) string {
	t.Helper()
	const label = "live client-instance Prompt"
	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		clientInstancePath,
		owner,
		clientInstanceLiveRefreshRowsForConversations("001", "conversation-a", conversationID),
	)

	process := startLiveRefreshTUI(t, executable, apiURL, accessToken, label, 45*time.Second)
	process.write(t, label, "client-instances session-view\n")
	waitForTUIOutput(t, process.stdout, "remote client-instance/session-view [forge.client-instance-session-view/v1]")
	process.write(t, label, "instance client-tui-live-001\n")
	waitForTUIOutput(t, process.stdout, `Client-instance filter set to "client-tui-live-001"`)
	process.write(t, label, "open "+conversationID+"\n")
	waitForTUIOutput(t, process.stdout, "Opened session")

	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		clientInstancePath,
		owner,
		clientInstanceLiveRefreshRowsForConversations("002", "conversation-a", conversationID),
	)
	process.write(t, label, "sync\n")
	waitForTUIOutput(t, process.stdout, "Selected client-instance/session-view refreshed.")
	process.write(t, label, "instance client-tui-live-002\n")
	waitForTUIOutput(t, process.stdout, `Client-instance filter set to "client-tui-live-002"`)
	process.write(t, label, "open "+conversationID+"\n")
	waitForTUIOutput(t, process.stdout, "Opened session")
	process.write(t, label, "prompt Prompt submitted after client-instance refresh\n")
	waitForTUIOutput(t, process.stdout, "Prompt stored. No Run was started.")
	process.write(t, label, "quit\n")
	process.finish(t, label)
	return process.stdout.String()
}

func runForgeRuntimeClientInstanceExternalPromptConvergenceE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, clientInstancePath string,
	owner deviceidentity.Owner,
	conversationID string,
) string {
	t.Helper()
	const label = "external Prompt convergence"
	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		clientInstancePath,
		owner,
		clientInstanceLiveRefreshRowsForConversations("005", "conversation-a", conversationID),
	)

	process := startLiveRefreshTUI(t, executable, apiURL, accessToken, label, 60*time.Second)
	process.write(t, label, "client-instances session-view\n")
	waitForTUIOutput(t, process.stdout, "remote client-instance/session-view [forge.client-instance-session-view/v1]")
	process.write(t, label, "instance client-tui-live-005\n")
	waitForTUIOutput(t, process.stdout, `Client-instance filter set to "client-tui-live-005"`)
	process.write(t, label, "open "+conversationID+"\n")
	waitForTUIOutput(t, process.stdout, "Opened session")

	const content = "Prompt from external Runtime CLI after client-instance refresh"
	appendExternalClientInstancePrompt(t, executable, apiURL, accessToken, conversationID, "client-cli-live-005", content)
	process.write(t, label, "sync\n")
	waitForTUIOutput(t, process.stdout, "Prompt history refreshed for the selected session.")
	waitForTUIOutput(t, process.stdout, content)
	process.write(t, label, "quit\n")
	process.finish(t, label)
	return process.stdout.String()
}

func appendExternalClientInstancePrompt(
	t *testing.T, executable, apiURL, accessToken, conversationID, instanceID, content string,
) {
	t.Helper()
	sessionsOutput, sessionsStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "sessions", "list", "--instance", instanceID,
	)
	if err != nil {
		t.Fatalf("external Prompt convergence CLI session read failed: stderr=%q stdout=%q err=%v", sessionsStderr, sessionsOutput, err)
	}
	var sessions model.OwnedConversationPage
	if err := json.Unmarshal([]byte(sessionsOutput), &sessions); err != nil {
		t.Fatalf("decode external Prompt convergence CLI sessions: %v stdout=%q", err, sessionsOutput)
	}
	var expectedVersion uint64
	for _, entry := range sessions.Conversations {
		if entry.Conversation.ID == conversationID {
			expectedVersion = entry.AggregateVersion
			break
		}
	}
	if expectedVersion == 0 {
		t.Fatalf("external Prompt convergence CLI session page omitted %q: %#v", conversationID, sessions)
	}
	cliOutput, cliStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "--idempotency-key", "accepted-production-external-cli-prompt",
		"remote", "prompts", "add", conversationID,
		"--expected-version", strconv.FormatUint(expectedVersion, 10),
		"--instance", instanceID, content,
	)
	if err != nil || !strings.Contains(cliOutput, content) {
		t.Fatalf("external Prompt convergence CLI write failed: stderr=%q stdout=%q err=%v", cliStderr, cliOutput, err)
	}
}
