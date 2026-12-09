package appserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"testing"
	"time"
)

const consoleGateConsentMaxIdempotencyKeyBytes = 128

type forgeConsoleExecutionConsentGateInput struct {
	APIURL                string `json:"api_url"`
	AccessToken           string `json:"access_token"`
	Issuer                string `json:"issuer"`
	Subject               string `json:"subject"`
	TenantID              string `json:"tenant_id"`
	ConversationID        string `json:"conversation_id"`
	ExpectedProjectID     string `json:"expected_project_id"`
	ExpectedProfileID     string `json:"expected_profile_id"`
	ExpectedProfileSHA256 string `json:"expected_profile_sha256"`
	ExpectedMaximumTTLMS  uint64 `json:"expected_maximum_ttl_ms"`
	ExpiresAtMS           uint64 `json:"expires_at_ms"`
}

func (fixture *snaplinkInertExecutionFixture) assertConsoleGateConsentRetry(
	t *testing.T,
	conversationID string,
	preview executionConsentPreviewResponse,
) {
	t.Helper()
	expiresAtMS := uint64(time.Now().Add(time.Hour).UnixMilli())
	grantPath := conversationCollectionPath + "/" + conversationID + "/execution-consents"
	firstRequest := len(fixture.recorder.snapshot())
	deviceCalls := fixture.deviceInventorySource.calls
	fixture.consentFault.armAPISequence(grantPath)
	completed := false
	defer func() {
		if !completed {
			t.Logf("Console consent Gate fault attempts before failure: %#v", fixture.consentFault.snapshot())
			t.Logf("Console consent Gate requests before failure: %#v", fixture.recorder.snapshot()[firstRequest:])
		}
	}()
	runForgeConsoleExecutionConsentGateE2EWithToken(
		t, fixture.server.URL, fixture.tokenA, fixture.issuer,
		snaplinkForgeTestUser, snaplinkForgeTestTenant, conversationID,
		preview, expiresAtMS,
	)
	completed = true
	result := fixture.consentFault.finishAPISequence()
	assertConsoleGateConsentSequence(t, result, grantPath, preview, expiresAtMS)
	requests := fixture.recorder.snapshot()[firstRequest:]
	assertConsoleGateConsentRequestBoundary(t, requests, conversationID, grantPath, result.grantID)
	if fixture.deviceInventorySource.calls != deviceCalls {
		t.Fatalf("Console consent Gate touched device inventory: before=%d after=%d",
			deviceCalls, fixture.deviceInventorySource.calls)
	}
	assertSnaplinkRustCLIHasNoRuns(
		t, fixture.executable, fixture.server.URL, fixture.tokenA, conversationID,
	)
}

func assertConsoleGateConsentSequence(
	t *testing.T,
	result executionConsentMutationAPISequenceResult,
	grantPath string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) {
	t.Helper()
	if !result.complete || result.failure != "" || result.grantID == "" || len(result.attempts) != 4 {
		t.Fatalf("Console consent Gate sequence incomplete: %#v", result)
	}
	grantKey := assertConsoleGateConsentAttemptPair(
		t, result.attempts[:2], http.MethodPost, grantPath, http.StatusCreated,
	)
	assertExecutionConsentGrantBody(t, result.attempts[0].body, preview, expiresAtMS)
	revokePath := executionConsentCollectionPath + "/" + result.grantID
	revokeKey := assertConsoleGateConsentAttemptPair(
		t, result.attempts[2:], http.MethodDelete, revokePath, http.StatusOK,
	)
	if result.attempts[2].body != "" {
		t.Fatalf("Console consent Gate revoke sent a body: %q", result.attempts[2].body)
	}
	if grantKey == revokeKey {
		t.Fatalf("Console consent Gate reused one key across grant and revoke: %q", grantKey)
	}
	assertConsoleExecutionConsentMutationPayloads(t, result, preview, expiresAtMS)
}

func assertConsoleGateConsentAttemptPair(
	t *testing.T,
	attempts []executionConsentMutationAttempt,
	method, path string,
	freshStatus int,
) string {
	t.Helper()
	if len(attempts) != 2 {
		t.Fatalf("Console consent Gate %s attempts=%#v; want exact retry pair", method, attempts)
	}
	key := attempts[0].key
	if key == "" || len(key) > consoleGateConsentMaxIdempotencyKeyBytes ||
		attempts[1].key != key || attempts[0].method != method || attempts[1].method != method ||
		attempts[0].path != path || attempts[1].path != path || attempts[0].body != attempts[1].body {
		t.Fatalf("Console consent Gate %s retry drifted: %#v", method, attempts)
	}
	if attempts[0].status != freshStatus || attempts[1].status != http.StatusOK {
		t.Fatalf("Console consent Gate %s downstream statuses drifted: %#v", method, attempts)
	}
	return key
}

func assertConsoleGateConsentRequestBoundary(
	t *testing.T,
	requests []recordedConversationRequest,
	conversationID, grantPath, grantID string,
) {
	t.Helper()
	conversationPath := conversationCollectionPath + "/" + conversationID
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"},
		{method: http.MethodGet, path: conversationPath + "/prompts", query: "limit=100"},
		{method: http.MethodGet, path: conversationPath + "/runs", query: "limit=25"},
		{method: http.MethodGet, path: grantPath},
		{method: http.MethodPost, path: grantPath},
		{method: http.MethodPost, path: grantPath},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
	}
	if len(requests) != len(want) {
		t.Fatalf("Console consent Gate requests=%#v; want exact boundary=%#v", requests, want)
	}
	for index := range want {
		if requests[index] != want[index] {
			t.Fatalf("Console consent Gate request[%d]=%#v want=%#v", index, requests[index], want[index])
		}
	}
}

func runForgeConsoleExecutionConsentGateE2EWithToken(
	t *testing.T,
	apiURL, token, issuer, subject, tenant, conversationID string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) {
	t.Helper()
	inputJSON := forgeConsoleExecutionConsentGateInputJSON(
		t, apiURL, token, issuer, subject, tenant, conversationID, preview, expiresAtMS,
	)
	consoleRoot, flutterExecutable := clientInstanceProjectionConsole(
		t, "Flutter is required for execution-consent Gate E2E: %v",
	)
	runForgeConsoleExecutionConsentGateFlutter(
		t, consoleRoot, flutterExecutable, apiURL, inputJSON,
	)
}

func forgeConsoleExecutionConsentGateInputJSON(
	t *testing.T,
	apiURL, token, issuer, subject, tenant, conversationID string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) []byte {
	t.Helper()
	inputJSON, err := json.Marshal(forgeConsoleExecutionConsentGateInput{
		APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject,
		TenantID: tenant, ConversationID: conversationID,
		ExpectedProjectID: preview.ProjectID, ExpectedProfileID: preview.ProfileID,
		ExpectedProfileSHA256: preview.ProfileSHA256,
		ExpectedMaximumTTLMS:  preview.MaximumTTLMS, ExpiresAtMS: expiresAtMS,
	})
	if err != nil {
		t.Fatalf("encode Console execution-consent Gate input: %v", err)
	}
	return inputJSON
}

func runForgeConsoleExecutionConsentGateFlutter(
	t *testing.T,
	consoleRoot, flutterExecutable, apiURL string,
	inputJSON []byte,
) {
	t.Helper()
	inputPath, flutterHome := writeClientInstanceProjectionConsoleInput(
		t,
		"execution-consent-gate-e2e-input.json",
		inputJSON,
		"write private execution-consent Gate input: %v",
	)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	command := exec.CommandContext(
		ctx,
		flutterExecutable,
		"test", "--no-pub", "--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_execution_consent_gate_e2e_test.dart",
	)
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_EXECUTION_CONSENT_GATE_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout, command.Stderr = &stdoutBuffer, &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf(
			"Flutter execution-consent Gate E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err,
		)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("Flutter execution-consent Gate E2E output exceeded the size limit")
	}
}
