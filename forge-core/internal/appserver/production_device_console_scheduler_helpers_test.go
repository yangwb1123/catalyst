package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceplacement"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func runForgeConsoleClientInstanceExternalPromptConvergenceE2EWithToken(
	t *testing.T,
	apiURL, accessToken, runtimeExecutable string,
	owner model.Owner,
	conversationID, instanceID, content string,
) {
	t.Helper()
	consoleRoot := os.Getenv("SNAPLINK_CONSOLE_ROOT")
	if consoleRoot == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			t.Fatalf("resolve Console repository: %v", err)
		}
		repoRoot := filepath.Clean(filepath.Join(workingDirectory, "..", "..", ".."))
		consoleRoot = filepath.Join(filepath.Dir(repoRoot), "workspace", "demo", "snaplink-console")
	}
	if _, err := os.Stat(filepath.Join(consoleRoot, "pubspec.yaml")); err != nil {
		t.Fatalf("SNAPLINK_CONSOLE_ROOT must name the Flutter Console repository: %v", err)
	}
	flutterBinary := os.Getenv("FLUTTER_BIN")
	if flutterBinary == "" {
		flutterBinary = "flutter"
	}
	flutterExecutable, err := exec.LookPath(flutterBinary)
	if err != nil {
		t.Fatalf("Flutter is required for client-instance external Prompt convergence: %v", err)
	}
	input := struct {
		APIURL            string `json:"api_url"`
		AccessToken       string `json:"access_token"`
		ConversationID    string `json:"conversation_id"`
		InstanceID        string `json:"instance_id"`
		Issuer            string `json:"issuer"`
		Subject           string `json:"subject"`
		Tenant            string `json:"tenant_id"`
		RuntimeExecutable string `json:"runtime_executable"`
		Content           string `json:"content"`
		IdempotencyKey    string `json:"idempotency_key"`
	}{
		APIURL: apiURL, AccessToken: accessToken, ConversationID: conversationID,
		InstanceID: instanceID, Issuer: owner.Issuer, Subject: owner.Subject,
		Tenant: owner.TenantID, RuntimeExecutable: runtimeExecutable, Content: content,
		IdempotencyKey: "accepted-production-console-external-prompt-006",
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode client-instance Console convergence input: %v", err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "client-instance-session-convergence-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write client-instance Console convergence input: %v", err)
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
		"test/forge_client_instance_session_gate_live_convergence_e2e_test.dart",
	)
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_CLIENT_INSTANCE_SESSION_GATE_LIVE_CONVERGENCE_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter client-instance external Prompt convergence failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("client-instance external Prompt convergence Flutter output exceeded the size limit")
	}
}

func runForgeConsoleSchedulerSelectionPreviewE2EWithToken(
	t *testing.T, apiURL, token string, owner model.Owner, requirements deviceplacement.Requirements,
	conversationID, runID string, expectation schedulerSelectionPreviewExpectation,
) {
	t.Helper()
	consoleRoot := os.Getenv("SNAPLINK_CONSOLE_ROOT")
	if consoleRoot == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			t.Fatalf("resolve Console repository: %v", err)
		}
		repoRoot := filepath.Clean(filepath.Join(workingDirectory, "..", "..", ".."))
		consoleRoot = filepath.Join(filepath.Dir(repoRoot), "workspace", "demo", "snaplink-console")
	}
	if _, err := os.Stat(filepath.Join(consoleRoot, "pubspec.yaml")); err != nil {
		t.Fatalf("SNAPLINK_CONSOLE_ROOT must name the Flutter Console repository: %v", err)
	}
	flutterBinary := os.Getenv("FLUTTER_BIN")
	if flutterBinary == "" {
		flutterBinary = "flutter"
	}
	flutterExecutable, err := exec.LookPath(flutterBinary)
	if err != nil {
		t.Fatalf("Flutter is required for the scheduler selection preview E2E: %v", err)
	}
	input := struct {
		APIURL                 string                           `json:"api_url"`
		AccessToken            string                           `json:"access_token"`
		Owner                  deviceplacement.Owner            `json:"owner"`
		ClientKinds            []string                         `json:"client_kinds"`
		Request                schedulerSelectionPreviewRequest `json:"request"`
		ExpectedConversationID string                           `json:"expected_conversation_id"`
		ExpectedRunID          string                           `json:"expected_run_id"`
		ExpectedAttemptID      string                           `json:"expected_attempt_id"`
		ExpectedSelection      bool                             `json:"expected_selection_available"`
		ExpectedReason         string                           `json:"expected_selection_reason"`
		ExpectedDeviceID       string                           `json:"expected_device_id"`
		ExpectedInstanceID     string                           `json:"expected_instance_id"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner:       deviceplacement.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		ClientKinds: []string{"web", "app", "mobile"},
		Request: schedulerSelectionPreviewRequest{
			ConversationID: conversationID, RunID: runID, AttemptID: "attempt-1",
			Requirements: requirements,
		},
		ExpectedConversationID: conversationID, ExpectedRunID: runID, ExpectedAttemptID: "attempt-1",
		ExpectedSelection: expectation.SelectionAvailable, ExpectedReason: expectation.SelectionReason,
		ExpectedDeviceID: expectation.DeviceID, ExpectedInstanceID: expectation.InstanceID,
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode Flutter scheduler selection preview input: %v", err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "scheduler-selection-preview-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter scheduler selection preview input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub", "test/forge_scheduler_selection_preview_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_SCHEDULER_SELECTION_PREVIEW_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter scheduler selection preview E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("scheduler selection preview Flutter output exceeded the size limit")
	}
}

func runForgeConsoleSchedulerSelectionPreviewGateE2EWithToken(
	t *testing.T, apiURL, token string, owner model.Owner, requirements deviceplacement.Requirements,
	conversationID, runID string, expectation schedulerSelectionPreviewExpectation,
) {
	t.Helper()
	consoleRoot := os.Getenv("SNAPLINK_CONSOLE_ROOT")
	if consoleRoot == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			t.Fatalf("resolve Console repository: %v", err)
		}
		repoRoot := filepath.Clean(filepath.Join(workingDirectory, "..", "..", ".."))
		consoleRoot = filepath.Join(filepath.Dir(repoRoot), "workspace", "demo", "snaplink-console")
	}
	if _, err := os.Stat(filepath.Join(consoleRoot, "pubspec.yaml")); err != nil {
		t.Fatalf("SNAPLINK_CONSOLE_ROOT must name the Flutter Console repository: %v", err)
	}
	flutterBinary := os.Getenv("FLUTTER_BIN")
	if flutterBinary == "" {
		flutterBinary = "flutter"
	}
	flutterExecutable, err := exec.LookPath(flutterBinary)
	if err != nil {
		t.Fatalf("Flutter is required for the scheduler selection Gate E2E: %v", err)
	}
	input := struct {
		APIURL                 string                           `json:"api_url"`
		AccessToken            string                           `json:"access_token"`
		Owner                  deviceplacement.Owner            `json:"owner"`
		Request                schedulerSelectionPreviewRequest `json:"request"`
		ExpectedConversationID string                           `json:"expected_conversation_id"`
		ExpectedRunID          string                           `json:"expected_run_id"`
		ExpectedAttemptID      string                           `json:"expected_attempt_id"`
		ExpectedSelection      bool                             `json:"expected_selection_available"`
		ExpectedReason         string                           `json:"expected_selection_reason"`
		ExpectedDeviceID       string                           `json:"expected_device_id"`
		ExpectedInstanceID     string                           `json:"expected_instance_id"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner: deviceplacement.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		Request: schedulerSelectionPreviewRequest{
			ConversationID: conversationID, RunID: runID, AttemptID: "attempt-1",
			Requirements: requirements,
		},
		ExpectedConversationID: conversationID, ExpectedRunID: runID, ExpectedAttemptID: "attempt-1",
		ExpectedSelection: expectation.SelectionAvailable, ExpectedReason: expectation.SelectionReason,
		ExpectedDeviceID: expectation.DeviceID, ExpectedInstanceID: expectation.InstanceID,
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode Flutter scheduler selection Gate input: %v", err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "scheduler-selection-preview-gate-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter scheduler selection Gate input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub", "--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_scheduler_selection_preview_gate_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_SCHEDULER_SELECTION_PREVIEW_GATE_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter scheduler selection Gate E2E failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("scheduler selection Gate Flutter output exceeded the size limit")
	}
}
