package appserver

import (
	"context"
	"encoding/json"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementreceipts "forgeos/forge-core/internal/deviceplacement/receipts"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	"forgeos/forge-core/internal/runtimebridge/model"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sessionRunnerReceiptObservationPathURL(conversationID, runID string) string {
	return "/api/v1/conversations/" + conversationID + "/runs/" + runID + "/runner-receipt-observation/preview"
}

func assertAcceptedSessionRunnerReceiptE2E(
	t *testing.T, observation placementreceipts.SessionRunnerReceiptObservation,
	owner placementowner.Owner, conversationID, promptID, runID string,
) {
	t.Helper()
	if err := observation.Validate(); err != nil || observation.Owner != owner ||
		observation.ConversationID != conversationID || observation.PromptID != promptID ||
		observation.RunID != runID || observation.SelectedTargetID != nil ||
		!observation.PromptRunBindingValid || !observation.ReceiptBindingValid ||
		observation.ReceiptObservation.DispositionKind != "completed" ||
		!observation.ReceiptObservation.ReceiptValid || observation.ReceiptObservation.Uncertain ||
		observation.ReceiptObservation.ReconciliationRequired ||
		observation.ReceiptObservation.ManualReviewRequired || observation.ReceiptObservation.AutomaticRetry ||
		observation.ReceiptObservation.FollowUp != "none" ||
		observation.Authority != (placementreceipts.SessionRunnerReceiptAuthority{}) ||
		observation.ReceiptObservation.Authority != (placementrunner.RunnerTerminalReceiptAuthority{}) {
		t.Fatalf("accepted session Runner receipt=%#v err=%v", observation, err)
	}
}

func runForgeRuntimeSessionRunnerReceiptRemoteCLI(
	t *testing.T, executable, apiURL, accessToken string, body []byte,
	owner placementowner.Owner, conversationID, promptID, runID string,
) {
	t.Helper()
	inputPath := filepath.Join(t.TempDir(), "session-runner-receipt-observation.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write session Runner receipt request for Runtime CLI: %v", err)
	}
	output, stderr, err := runForgeRuntimeCLI(t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "session-runner-receipt", "preview", "--input", inputPath)
	if err != nil {
		t.Fatalf("authenticated session Runner receipt Runtime CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var value placementreceipts.SessionRunnerReceiptObservation
	if err := json.Unmarshal([]byte(output), &value); err != nil {
		t.Fatalf("decode session Runner receipt Runtime CLI: %v stdout=%q", err, output)
	}
	assertAcceptedSessionRunnerReceiptE2E(t, value, owner, conversationID, promptID, runID)
}

func runForgeRuntimeSessionRunnerReceiptRemoteTUI(
	t *testing.T, executable, apiURL, accessToken string, body []byte, conversationID string,
) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("session Runner receipt TUI E2E requires script: %v", err)
	}
	inputPath := filepath.Join(t.TempDir(), "session-runner-receipt-observation.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write session Runner receipt request for TUI: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript, "-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("open " + conversationID + "\nsession-runner-receipt-preview --input " + inputPath + "\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated session Runner receipt TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("session Runner receipt TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"authenticated session Runner terminal receipt observation [forge.session-runner-receipt-observation/v1]",
		"disposition=completed", "receipt_valid=true uncertain=false",
		"follow_up=none reconciliation_required=false manual_review_required=false automatic_retry=false",
		"selected_target=none", "receipt_persisted=false execution_authorized=false",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("session Runner receipt TUI output omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, "fence-001") || strings.Contains(output, "forge-task") || strings.Contains(output, "/api/v1/devices") {
		t.Fatalf("session Runner receipt TUI leaked proof or device request: %q", output)
	}
}

func runForgeConsoleSessionRunnerReceiptE2EWithToken(
	t *testing.T, apiURL, token string, body []byte, owner placementowner.Owner,
	conversationID, promptID, runID string,
) {
	t.Helper()
	consoleRoot := forgeConsoleTestRoot(t)
	flutterExecutable := forgeConsoleTestFlutter(t, "Flutter is required for session Runner receipt E2E")
	inputJSON := forgeConsoleSessionRunnerReceiptInputJSON(t, apiURL, token, body, owner, conversationID, promptID, runID)
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "session-runner-receipt-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write Flutter session Runner receipt input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable, "test", "--no-pub", "test/forge_session_runner_receipt_observation_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(forgeConsoleTestEnvironment(inputPath, flutterHome), "FORGE_SESSION_RUNNER_RECEIPT_E2E_INPUT="+inputPath)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter session Runner receipt E2E failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("session Runner receipt Flutter output exceeded the size limit")
	}
}

func forgeConsoleSessionRunnerReceiptInputJSON(
	t *testing.T, apiURL, token string, body []byte, owner placementowner.Owner,
	conversationID, promptID, runID string,
) []byte {
	t.Helper()
	var observation placementreceipts.SessionRunnerReceiptObservation
	if err := json.Unmarshal(body, &observation); err != nil {
		t.Fatalf("decode Flutter session Runner receipt input: %v", err)
	}
	inputJSON, err := json.Marshal(struct {
		APIURL       string                                            `json:"api_url"`
		AccessToken  string                                            `json:"access_token"`
		Owner        model.Owner                                       `json:"owner"`
		Observation  placementreceipts.SessionRunnerReceiptObservation `json:"observation"`
		Conversation string                                            `json:"conversation_id"`
		Prompt       string                                            `json:"prompt_id"`
		Run          string                                            `json:"run_id"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner:       model.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		Observation: observation, Conversation: conversationID, Prompt: promptID, Run: runID,
	})
	if err != nil {
		t.Fatalf("encode Flutter session Runner receipt input: %v", err)
	}
	return inputJSON
}

func runForgeConsoleSessionRunnerReceiptGateE2EWithToken(
	t *testing.T, apiURL, token string, body []byte,
	conversationID, promptID, runID string,
) {
	t.Helper()
	consoleRoot := forgeConsoleTestRoot(t)
	flutterExecutable := forgeConsoleTestFlutter(t, "Flutter is required for session Runner receipt Gate E2E")
	inputJSON := forgeConsoleSessionRunnerReceiptGateInputJSON(t, apiURL, token, body, conversationID, promptID, runID)
	runForgeConsoleSessionRunnerReceiptGateFlutter(t, consoleRoot, flutterExecutable, apiURL, inputJSON)
}

func forgeConsoleSessionRunnerReceiptGateInputJSON(
	t *testing.T, apiURL, token string, body []byte, conversationID, promptID, runID string,
) []byte {
	t.Helper()
	var observation placementreceipts.SessionRunnerReceiptObservation
	if err := json.Unmarshal(body, &observation); err != nil {
		t.Fatalf("decode Flutter session Runner receipt Gate input: %v", err)
	}
	inputJSON, err := json.Marshal(struct {
		APIURL       string                                            `json:"api_url"`
		AccessToken  string                                            `json:"access_token"`
		Observation  placementreceipts.SessionRunnerReceiptObservation `json:"observation"`
		Conversation string                                            `json:"conversation_id"`
		Prompt       string                                            `json:"prompt_id"`
		Run          string                                            `json:"run_id"`
	}{
		APIURL: apiURL, AccessToken: token, Observation: observation,
		Conversation: conversationID, Prompt: promptID, Run: runID,
	})
	if err != nil {
		t.Fatalf("encode Flutter session Runner receipt Gate input: %v", err)
	}
	return inputJSON
}

func runForgeConsoleSessionRunnerReceiptGateFlutter(
	t *testing.T, consoleRoot, flutterExecutable, apiURL string, inputJSON []byte,
) {
	t.Helper()
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "session-runner-receipt-gate-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter session Runner receipt Gate input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_session_runner_receipt_observation_gate_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_SESSION_RUNNER_RECEIPT_GATE_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter session Runner receipt Gate E2E failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("session Runner receipt Gate Flutter output exceeded the size limit")
	}
}
