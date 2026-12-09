package appserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const (
	consoleExecutionConsentGrantKey  = "forge-console-execution-consent-grant"
	consoleExecutionConsentRevokeKey = "forge-console-execution-consent-revoke"
)

type forgeConsoleExecutionConsentMutationInput struct {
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
	EnableMutations       bool   `json:"enable_mutations"`
	ExpiresAtMS           uint64 `json:"expires_at_ms"`
	GrantIdempotencyKey   string `json:"grant_idempotency_key"`
	RevokeIdempotencyKey  string `json:"revoke_idempotency_key"`
}

type executionConsentMutationFaultTestBackend struct {
	grantPath, grantID, revokePath string
	grantCalls, revokeCalls        int
}

type executionConsentMutationFaultTestRequest struct {
	method, path, key, body string
	wantStatus              int
}

func (fixture *snaplinkInertExecutionFixture) assertConsoleAPIConsentRetry(
	t *testing.T,
	conversationID string,
	preview executionConsentPreviewResponse,
) {
	t.Helper()
	expiresAtMS := uint64(time.Now().Add(time.Hour).UnixMilli())
	grantPath := conversationCollectionPath + "/" + conversationID + "/execution-consents"
	firstRequest := len(fixture.recorder.snapshot())
	fixture.consentFault.armAPISequence(grantPath)
	runForgeConsoleExecutionConsentMutationAPIE2EWithToken(
		t,
		fixture.server.URL,
		fixture.tokenA,
		fixture.issuer,
		snaplinkForgeTestUser,
		snaplinkForgeTestTenant,
		conversationID,
		preview,
		expiresAtMS,
		consoleExecutionConsentGrantKey,
		consoleExecutionConsentRevokeKey,
	)
	result := fixture.consentFault.finishAPISequence()
	assertConsoleExecutionConsentMutationSequence(t, result, grantPath, preview, expiresAtMS)
	requests := fixture.recorder.snapshot()[firstRequest:]
	assertConsoleExecutionConsentMutationRequestBoundary(t, requests, grantPath, result.grantID)
	assertSnaplinkRustCLIHasNoRuns(
		t, fixture.executable, fixture.server.URL, fixture.tokenA, conversationID,
	)
}

func assertConsoleExecutionConsentMutationSequence(
	t *testing.T,
	result executionConsentMutationAPISequenceResult,
	grantPath string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) {
	t.Helper()
	if !result.complete || result.failure != "" || result.grantID == "" {
		t.Fatalf("Console execution-consent API sequence incomplete: %#v", result)
	}
	if len(result.attempts) != 4 {
		t.Fatalf("Console execution-consent attempts=%#v; expected two grant and two revoke attempts", result.attempts)
	}
	grantAttempts := result.attempts[:2]
	for _, attempt := range grantAttempts {
		if attempt.method != http.MethodPost || attempt.path != grantPath ||
			attempt.key != consoleExecutionConsentGrantKey || attempt.body != grantAttempts[0].body {
			t.Fatalf("Console execution-consent grant retry drifted: %#v", grantAttempts)
		}
	}
	if grantAttempts[0].status != http.StatusCreated || grantAttempts[1].status != http.StatusOK {
		t.Fatalf("Console execution-consent grant downstream statuses drifted: %#v", grantAttempts)
	}
	assertExecutionConsentGrantBody(t, grantAttempts[0].body, preview, expiresAtMS)

	revokePath := executionConsentCollectionPath + "/" + result.grantID
	revokeAttempts := result.attempts[2:]
	for _, attempt := range revokeAttempts {
		if attempt.method != http.MethodDelete || attempt.path != revokePath ||
			attempt.key != consoleExecutionConsentRevokeKey || attempt.body != "" {
			t.Fatalf("Console execution-consent revoke retry drifted: %#v", revokeAttempts)
		}
	}
	if revokeAttempts[0].status != http.StatusOK || revokeAttempts[1].status != http.StatusOK {
		t.Fatalf("Console execution-consent revoke downstream statuses drifted: %#v", revokeAttempts)
	}
	assertConsoleExecutionConsentMutationPayloads(t, result, preview, expiresAtMS)
}

func assertConsoleExecutionConsentMutationPayloads(
	t *testing.T,
	result executionConsentMutationAPISequenceResult,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) {
	t.Helper()
	if len(result.successPayloads) != 4 {
		t.Fatalf("Console execution-consent downstream payloads=%d want=4", len(result.successPayloads))
	}
	var freshGrant, replayedGrant executionConsentGrantResponse
	if err := json.Unmarshal(result.successPayloads[0], &freshGrant); err != nil {
		t.Fatalf("decode fresh Console consent grant: %v body=%q", err, result.successPayloads[0])
	}
	if err := json.Unmarshal(result.successPayloads[1], &replayedGrant); err != nil {
		t.Fatalf("decode replayed Console consent grant: %v body=%q", err, result.successPayloads[1])
	}
	if freshGrant.Replayed || !replayedGrant.Replayed || freshGrant.Grant != replayedGrant.Grant ||
		freshGrant.Grant.GrantID != result.grantID || freshGrant.Grant.ProjectID != preview.ProjectID ||
		freshGrant.Grant.ProfileID != preview.ProfileID || freshGrant.Grant.ProfileSHA256 != preview.ProfileSHA256 ||
		freshGrant.Grant.ExpiresAtMS != expiresAtMS || freshGrant.Grant.GrantedAtMS >= expiresAtMS {
		t.Fatalf("Console execution-consent grant receipts drifted: fresh=%#v replay=%#v", freshGrant, replayedGrant)
	}

	var freshRevoke, replayedRevoke revokeExecutionConsentResponse
	if err := json.Unmarshal(result.successPayloads[2], &freshRevoke); err != nil {
		t.Fatalf("decode fresh Console consent revoke: %v body=%q", err, result.successPayloads[2])
	}
	if err := json.Unmarshal(result.successPayloads[3], &replayedRevoke); err != nil {
		t.Fatalf("decode replayed Console consent revoke: %v body=%q", err, result.successPayloads[3])
	}
	if freshRevoke.Replayed || !replayedRevoke.Replayed ||
		freshRevoke.Revocation != replayedRevoke.Revocation ||
		freshRevoke.Revocation.GrantID != result.grantID || freshRevoke.Revocation.EventID == "" {
		t.Fatalf("Console execution-consent revoke receipts drifted: fresh=%#v replay=%#v", freshRevoke, replayedRevoke)
	}
}

func assertConsoleExecutionConsentMutationRequestBoundary(
	t *testing.T,
	requests []recordedConversationRequest,
	grantPath string,
	grantID string,
) {
	t.Helper()
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: grantPath},
		{method: http.MethodPost, path: grantPath},
		{method: http.MethodPost, path: grantPath},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
	}
	if len(requests) != len(want) {
		t.Fatalf("Console execution-consent requests=%#v; want exact API boundary=%#v", requests, want)
	}
	for index := range want {
		if requests[index] != want[index] {
			t.Fatalf("Console execution-consent request[%d]=%#v want=%#v", index, requests[index], want[index])
		}
	}
}

func runForgeConsoleExecutionConsentMutationAPIE2EWithToken(
	t *testing.T,
	apiURL, token, issuer, subject, tenant, conversationID string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
	grantKey, revokeKey string,
) {
	t.Helper()
	inputJSON := forgeConsoleExecutionConsentMutationInputJSON(
		t, apiURL, token, issuer, subject, tenant, conversationID, preview,
		expiresAtMS, grantKey, revokeKey,
	)
	consoleRoot, flutterExecutable := clientInstanceProjectionConsole(
		t, "Flutter is required for execution-consent mutation API E2E: %v",
	)
	runForgeConsoleExecutionConsentMutationFlutter(t, consoleRoot, flutterExecutable, inputJSON)
}

func forgeConsoleExecutionConsentMutationInputJSON(
	t *testing.T,
	apiURL, token, issuer, subject, tenant, conversationID string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
	grantKey, revokeKey string,
) []byte {
	t.Helper()
	inputJSON, err := json.Marshal(forgeConsoleExecutionConsentMutationInput{
		APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, TenantID: tenant,
		ConversationID: conversationID, ExpectedProjectID: preview.ProjectID,
		ExpectedProfileID: preview.ProfileID, ExpectedProfileSHA256: preview.ProfileSHA256,
		ExpectedMaximumTTLMS: preview.MaximumTTLMS, EnableMutations: true, ExpiresAtMS: expiresAtMS,
		GrantIdempotencyKey: grantKey, RevokeIdempotencyKey: revokeKey,
	})
	if err != nil {
		t.Fatalf("encode Console execution-consent mutation input: %v", err)
	}
	return inputJSON
}

func runForgeConsoleExecutionConsentMutationFlutter(
	t *testing.T, consoleRoot, flutterExecutable string, inputJSON []byte,
) {
	t.Helper()
	inputPath, flutterHome := writeClientInstanceProjectionConsoleInput(
		t,
		"execution-consent-mutation-api-e2e-input.json",
		inputJSON,
		"write private execution-consent mutation input: %v",
	)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(
		ctx,
		flutterExecutable,
		"test", "--no-pub", "test/forge_execution_consent_api_e2e_test.dart",
	)
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_EXECUTION_CONSENT_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout, command.Stderr = &stdoutBuffer, &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf(
			"Flutter execution-consent mutation API E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err,
		)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("Flutter execution-consent mutation API E2E output exceeded the size limit")
	}
}

func TestExecutionConsentMutationFaultAPISequence(t *testing.T) {
	fault := &executionConsentMutationFault{}
	grantPath := conversationCollectionPath + "/conversation-1/execution-consents"
	grantID := "grant-console-1"
	revokePath := executionConsentCollectionPath + "/" + grantID
	backend := &executionConsentMutationFaultTestBackend{
		grantPath: grantPath, grantID: grantID, revokePath: revokePath,
	}
	handler := fault.wrap(backend)
	fault.armAPISequence(grantPath)
	exerciseExecutionConsentMutationFaultTest(t, handler, []executionConsentMutationFaultTestRequest{
		{http.MethodPost, grantPath, "grant-key", `{"grant":true}`, http.StatusServiceUnavailable},
		{http.MethodPost, grantPath, "grant-key", `{"grant":true}`, http.StatusOK},
		{http.MethodDelete, revokePath, "revoke-key", "", http.StatusServiceUnavailable},
		{http.MethodDelete, revokePath, "revoke-key", "", http.StatusOK},
	})
	assertExecutionConsentMutationFaultTestResult(t, fault.finishAPISequence(), backend)
	assertExecutionConsentMutationFaultSingleMode(t, fault)
}

func exerciseExecutionConsentMutationFaultTest(
	t *testing.T, handler http.Handler, requests []executionConsentMutationFaultTestRequest,
) {
	t.Helper()
	for _, requestCase := range requests {
		request := httptest.NewRequest(requestCase.method, requestCase.path, strings.NewReader(requestCase.body))
		request.Header.Set("Idempotency-Key", requestCase.key)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != requestCase.wantStatus {
			t.Fatalf("fault response for %s %s status=%d want=%d body=%q",
				requestCase.method, requestCase.path, response.Code, requestCase.wantStatus, response.Body.String())
		}
	}
}

func assertExecutionConsentMutationFaultTestResult(
	t *testing.T,
	result executionConsentMutationAPISequenceResult,
	backend *executionConsentMutationFaultTestBackend,
) {
	t.Helper()
	if !result.complete || result.failure != "" || result.grantID != backend.grantID ||
		len(result.attempts) != 4 || len(result.successPayloads) != 4 ||
		backend.grantCalls != 2 || backend.revokeCalls != 2 {
		t.Fatalf("chained API consent fault result=%#v backend=%#v", result, backend)
	}
}

func assertExecutionConsentMutationFaultSingleMode(t *testing.T, fault *executionConsentMutationFault) {
	t.Helper()
	// The original arm/finish mode remains a separate one-operation contract.
	fault.arm(http.MethodPost, "/single-consent")
	single := fault.wrap(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusCreated)
		_, _ = writer.Write([]byte(`{"single":true}`))
	}))
	for index, want := range []int{http.StatusServiceUnavailable, http.StatusCreated} {
		response := httptest.NewRecorder()
		single.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/single-consent", nil))
		if response.Code != want {
			t.Fatalf("single consent fault response[%d]=%d want=%d", index, response.Code, want)
		}
	}
	attempts, hidden := fault.finish()
	if len(attempts) != 2 || string(hidden) != `{"single":true}` {
		t.Fatalf("single consent fault mode changed: attempts=%#v hidden=%q", attempts, hidden)
	}
}

func (backend *executionConsentMutationFaultTestBackend) ServeHTTP(
	writer http.ResponseWriter, request *http.Request,
) {
	writer.Header().Set("Content-Type", "application/json")
	switch {
	case request.Method == http.MethodPost && request.URL.EscapedPath() == backend.grantPath:
		backend.writeGrant(writer)
	case request.Method == http.MethodDelete && request.URL.EscapedPath() == backend.revokePath:
		backend.writeRevoke(writer)
	default:
		http.NotFound(writer, request)
	}
}

func (backend *executionConsentMutationFaultTestBackend) writeGrant(writer http.ResponseWriter) {
	backend.grantCalls++
	status, replayed := http.StatusCreated, false
	if backend.grantCalls > 1 {
		status, replayed = http.StatusOK, true
	}
	writer.WriteHeader(status)
	_ = json.NewEncoder(writer).Encode(map[string]any{
		"grant": map[string]any{
			"grant_id": backend.grantID, "project_id": "project-1", "profile_id": "profile-1",
			"profile_sha256": strings.Repeat("0", 64), "granted_at_ms": 10, "expires_at_ms": 20,
		},
		"replayed": replayed,
	})
}

func (backend *executionConsentMutationFaultTestBackend) writeRevoke(writer http.ResponseWriter) {
	backend.revokeCalls++
	writer.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(writer).Encode(map[string]any{
		"revocation": map[string]any{
			"event_id": "event-1", "grant_id": backend.grantID, "revoked_at_ms": 15,
		},
		"replayed": backend.revokeCalls > 1,
	})
}
