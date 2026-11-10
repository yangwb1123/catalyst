package appserver

import (
	"context"
	"forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"forgeos/forge-core/internal/runtimebridge/model"
	"os/exec"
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
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "client-instance external Prompt convergence")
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
	inputPath, flutterHome := forgeConsoleE2EInputFiles(t, input, "client-instance-session-convergence-input.json",
		"encode client-instance Console convergence input", "write client-instance Console convergence input")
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
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "the scheduler selection preview E2E")
	input := struct {
		APIURL                 string                           `json:"api_url"`
		AccessToken            string                           `json:"access_token"`
		Owner                  placementowner.Owner             `json:"owner"`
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
		Owner:       placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		ClientKinds: []string{"web", "app", "mobile"},
		Request: schedulerSelectionPreviewRequest{
			ConversationID: conversationID, RunID: runID, AttemptID: "attempt-1",
			Requirements: requirements,
		},
		ExpectedConversationID: conversationID, ExpectedRunID: runID, ExpectedAttemptID: "attempt-1",
		ExpectedSelection: expectation.SelectionAvailable, ExpectedReason: expectation.SelectionReason,
		ExpectedDeviceID: expectation.DeviceID, ExpectedInstanceID: expectation.InstanceID,
	}
	inputPath, flutterHome := forgeConsoleE2EInputFiles(t, input, "scheduler-selection-preview-e2e-input.json",
		"encode Flutter scheduler selection preview input", "write private Flutter scheduler selection preview input")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub", "test/forge_scheduler_selection_preview_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_SCHEDULER_SELECTION_PREVIEW_E2E_INPUT="+inputPath,
	)
	runForgeConsoleSchedulerSelectionCommand(t, command,
		"Flutter scheduler selection preview E2E failed", "scheduler selection preview Flutter output exceeded the size limit")
}

func runForgeConsoleSchedulerSelectionCommand(t *testing.T, command *exec.Cmd, failure, overflow string) {
	t.Helper()
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("%s: stdout=%q stderr=%q err=%v", failure, stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal(overflow)
	}
}

func runForgeConsoleSchedulerSelectionPreviewGateE2EWithToken(
	t *testing.T, apiURL, token string, owner model.Owner, requirements deviceplacement.Requirements,
	conversationID, runID string, expectation schedulerSelectionPreviewExpectation,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "the scheduler selection Gate E2E")
	input := struct {
		APIURL                 string                           `json:"api_url"`
		AccessToken            string                           `json:"access_token"`
		Owner                  placementowner.Owner             `json:"owner"`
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
		Owner: placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		Request: schedulerSelectionPreviewRequest{
			ConversationID: conversationID, RunID: runID, AttemptID: "attempt-1",
			Requirements: requirements,
		},
		ExpectedConversationID: conversationID, ExpectedRunID: runID, ExpectedAttemptID: "attempt-1",
		ExpectedSelection: expectation.SelectionAvailable, ExpectedReason: expectation.SelectionReason,
		ExpectedDeviceID: expectation.DeviceID, ExpectedInstanceID: expectation.InstanceID,
	}
	inputPath, flutterHome := forgeConsoleE2EInputFiles(t, input, "scheduler-selection-preview-gate-e2e-input.json",
		"encode Flutter scheduler selection Gate input", "write private Flutter scheduler selection Gate input")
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
	runForgeConsoleSchedulerSelectionCommand(t, command,
		"Flutter scheduler selection Gate E2E failed", "scheduler selection Gate Flutter output exceeded the size limit")
}
