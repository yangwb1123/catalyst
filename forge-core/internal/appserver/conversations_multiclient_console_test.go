package appserver

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func runForgeConsoleLiveAPITest(
	t *testing.T,
	recorder *conversationHTTPRecorder,
	apiURL string,
	identity *conversationTestIdentity,
	conversationID string,
) {
	t.Helper()
	const scopes = "forge:conversations:read forge:conversations:write"
	token := tokenForPrincipalWithTTL(identity, "account-42", scopes, "console-client", 15*time.Minute)
	runForgeConsoleLiveAPITestWithToken(
		t, recorder, apiURL, token, conversationID, 2,
		"Prompt submitted by Flutter Console API client", forgeConsoleWidgetPromptContent,
		"prompt sent from client B", 2, "console-client-prompt",
		devicePlacementPreviewBody(identity.issuer, "account-42", "tenant-slate"), "", false,
	)
}

type forgeConsoleLiveAPIInput struct {
	APIURL                       string          `json:"api_url"`
	AccessToken                  string          `json:"access_token"`
	ConversationID               string          `json:"conversation_id"`
	ExpectedVersion              int             `json:"expected_version"`
	IdempotencyKey               string          `json:"idempotency_key"`
	Prompt                       string          `json:"prompt"`
	WidgetPrompt                 string          `json:"widget_prompt"`
	ExistingPrompt               string          `json:"existing_prompt"`
	AfterCursor                  int             `json:"after_cursor"`
	PlacementRequest             json.RawMessage `json:"placement_request"`
	PendingIntentID              string          `json:"pending_intent_id,omitempty"`
	PendingIntentPrompt          string          `json:"pending_intent_prompt,omitempty"`
	PendingIntentExpectedVersion int             `json:"pending_intent_expected_version,omitempty"`
	PendingIntentKey             string          `json:"pending_intent_key,omitempty"`
	PendingIntentFresh           bool            `json:"pending_intent_fresh,omitempty"`
}

func runForgeConsoleLiveAPITestWithToken(
	t *testing.T,
	recorder *conversationHTTPRecorder,
	apiURL, token, conversationID string,
	expectedVersion int,
	prompt, widgetPrompt, existingPrompt string,
	afterCursor int, idempotencyKey string, placementRequest string,
	pendingIntentID string, pendingIntentFresh bool,
) {
	t.Helper()
	consoleRoot := forgeConsoleTestRoot(t)
	flutterExecutable := forgeConsoleTestFlutter(t, "Flutter is required when FORGE_CONSOLE_E2E=1")
	pendingPrompt, pendingVersion, pendingKey := forgeConsolePendingIntentFixture(pendingIntentID, pendingIntentFresh, expectedVersion)
	input := forgeConsoleLiveAPIInput{
		APIURL: apiURL, AccessToken: token, ConversationID: conversationID,
		ExpectedVersion: expectedVersion, IdempotencyKey: idempotencyKey,
		Prompt: prompt, WidgetPrompt: widgetPrompt,
		ExistingPrompt: existingPrompt, AfterCursor: afterCursor,
		PlacementRequest: json.RawMessage(placementRequest), PendingIntentID: pendingIntentID,
		PendingIntentFresh:  pendingIntentFresh,
		PendingIntentPrompt: pendingPrompt, PendingIntentExpectedVersion: pendingVersion,
		PendingIntentKey: pendingKey,
	}
	inputPath, flutterHome := writeForgeConsoleLiveAPIInput(t, input)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_coordinator_live_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = forgeConsoleTestEnvironment(inputPath, flutterHome)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	err := command.Run()
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Flutter Console integration test output exceeded the size limit")
	}
	if err != nil {
		t.Fatalf("Flutter Console gate/widget/API integration failed: stdout=%q stderr=%q requests=%#v err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), recorder.snapshot(), err)
	}
}

func forgeConsoleTestRoot(t *testing.T) string {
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
	return consoleRoot
}

func forgeConsoleTestFlutter(t *testing.T, requiredMessage string) string {
	t.Helper()
	flutterBinary := os.Getenv("FLUTTER_BIN")
	if flutterBinary == "" {
		flutterBinary = "flutter"
	}
	flutterExecutable, err := exec.LookPath(flutterBinary)
	if err != nil {
		t.Fatalf("%s: %v", requiredMessage, err)
	}
	return flutterExecutable
}

func forgeConsolePendingIntentFixture(pendingIntentID string, pendingIntentFresh bool, expectedVersion int) (string, int, string) {
	if pendingIntentID == "" {
		return "", 0, ""
	}
	if pendingIntentFresh {
		return "pending intent from Flutter Console", expectedVersion - 1, "snaplink-flutter-pending-fresh"
	}
	return "prompt sent from client B", 1, "snaplink-execution-submit"
}

func writeForgeConsoleLiveAPIInput(t *testing.T, input forgeConsoleLiveAPIInput) (string, string) {
	t.Helper()
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode Flutter integration input: %v", err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "console-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter integration input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	return inputPath, flutterHome
}

// runForgeConsoleDeviceInventoryCandidateE2EWithToken exercises the private
// candidate mount used by the inert integration test. It runs a separate
// Flutter Sessions test with an explicit owner/reader injection; the caller
// filters the resulting recorder snapshot so the candidate contributes one
// inventory GET without changing the default shared-session flow.
func runForgeConsoleDeviceInventoryCandidateE2EWithToken(
	t *testing.T,
	apiURL, token, issuer, subject, tenant string,
) {
	t.Helper()
	consoleRoot := forgeConsoleTestRoot(t)
	flutterExecutable := forgeConsoleTestFlutter(t, "Flutter is required for the device inventory candidate E2E")
	input := struct {
		APIURL      string `json:"api_url"`
		AccessToken string `json:"access_token"`
		Issuer      string `json:"issuer"`
		Subject     string `json:"subject"`
		Tenant      string `json:"tenant_id"`
	}{APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode Flutter device inventory input: %v", err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "device-inventory-e2e-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter device inventory input: %v", err)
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
		"test/forge_device_inventory_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_DEVICE_INVENTORY_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter device inventory candidate E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Flutter device inventory candidate E2E output exceeded the size limit")
	}
}

// runForgeConsolePendingIntentWidgetE2EWithToken exercises the private,
// explicitly injected Sessions metadata reader. The default Gate leaves this
// reader unset, so this test-only mount is the only path that issues the
// pending-intent list GET from the product widget.
