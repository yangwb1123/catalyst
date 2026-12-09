package appserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type executionConsentMutationAttempt struct {
	method, path, key, body string
	status                  int
}

type executionConsentMutationAPISequenceResult struct {
	attempts        []executionConsentMutationAttempt
	successPayloads [][]byte
	grantID         string
	complete        bool
	failure         string
}

type executionConsentMutationFault struct {
	mu                   sync.Mutex
	activeMethod         string
	activePath           string
	remainingHidden      int
	attempts             []executionConsentMutationAttempt
	hiddenSuccessPayload []byte
	apiSequence          bool
	apiPhase             string
	apiGrantID           string
	apiSuccessPayloads   [][]byte
	apiSequenceComplete  bool
	apiSequenceFailure   string
}

func (fault *executionConsentMutationFault) arm(method, path string) {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	fault.activeMethod = method
	fault.activePath = path
	fault.remainingHidden = 1
	fault.attempts = nil
	fault.hiddenSuccessPayload = nil
	fault.resetAPISequenceLocked()
}

// armAPISequence hides the first committed grant response, permits the exact
// grant replay, then derives the fresh grant ID before doing the same for its
// revoke route. The existing single-operation arm/finish contract remains
// independent for the Runtime TUI harness.
func (fault *executionConsentMutationFault) armAPISequence(grantPath string) {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	fault.activeMethod = http.MethodPost
	fault.activePath = grantPath
	fault.remainingHidden = 1
	fault.attempts = nil
	fault.hiddenSuccessPayload = nil
	fault.resetAPISequenceLocked()
	fault.apiSequence = true
	fault.apiPhase = "grant"
}

func (fault *executionConsentMutationFault) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !fault.matches(request) {
			next.ServeHTTP(writer, request)
			return
		}
		var body []byte
		if request.Body != nil && request.Body != http.NoBody {
			var err error
			body, err = io.ReadAll(io.LimitReader(request.Body, 16*1024))
			if err != nil {
				writeConversationError(writer, request, http.StatusBadRequest, "test_body_read_failed", "test body read failed")
				return
			}
			request.Body = io.NopCloser(bytes.NewReader(body))
		}
		response := httptest.NewRecorder()
		next.ServeHTTP(response, request)
		hide := fault.record(request, body, response)
		if hide {
			writeConversationError(writer, request, http.StatusServiceUnavailable, "test_uncertain_consent", "test hid a committed consent response")
			return
		}
		copyRecordedConsentResponse(writer, response)
	})
}

func (fault *executionConsentMutationFault) matches(request *http.Request) bool {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	return request.Method == fault.activeMethod && request.URL.EscapedPath() == fault.activePath
}

func (fault *executionConsentMutationFault) record(
	request *http.Request, body []byte, response *httptest.ResponseRecorder,
) bool {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	fault.attempts = append(fault.attempts, executionConsentMutationAttempt{
		method: request.Method, path: request.URL.EscapedPath(),
		key: request.Header.Get("Idempotency-Key"), body: string(body), status: response.Code,
	})
	hide := fault.remainingHidden > 0 && response.Code >= 200 && response.Code < 300
	if hide {
		fault.remainingHidden--
		fault.hiddenSuccessPayload = append([]byte(nil), response.Body.Bytes()...)
	}
	if fault.apiSequence && response.Code >= 200 && response.Code < 300 {
		fault.recordAPISuccessLocked(response.Body.Bytes())
	}
	return hide
}

func (fault *executionConsentMutationFault) recordAPISuccessLocked(payload []byte) {
	fault.apiSuccessPayloads = append(fault.apiSuccessPayloads, append([]byte(nil), payload...))
	switch fault.apiPhase {
	case "grant":
		fault.recordAPIGrantSuccessLocked(payload)
	case "revoke":
		fault.recordAPIRevokeSuccessLocked(payload)
	}
}

func (fault *executionConsentMutationFault) recordAPIGrantSuccessLocked(payload []byte) {
	var receipt executionConsentGrantResponse
	if err := json.Unmarshal(payload, &receipt); err != nil || receipt.Grant.GrantID == "" {
		fault.apiSequenceFailure = fmt.Sprintf("decode grant response: %v", err)
		return
	}
	if len(fault.apiSuccessPayloads) == 1 {
		if receipt.Replayed {
			fault.apiSequenceFailure = "fresh grant response was marked replayed"
			return
		}
		fault.apiGrantID = receipt.Grant.GrantID
		return
	}
	if len(fault.apiSuccessPayloads) != 2 || !receipt.Replayed || receipt.Grant.GrantID != fault.apiGrantID {
		fault.apiSequenceFailure = "grant replay response did not preserve the fresh grant"
		return
	}
	fault.apiPhase = "revoke"
	fault.activeMethod = http.MethodDelete
	fault.activePath = executionConsentCollectionPath + "/" + fault.apiGrantID
	fault.remainingHidden = 1
}

func (fault *executionConsentMutationFault) recordAPIRevokeSuccessLocked(payload []byte) {
	var receipt revokeExecutionConsentResponse
	if err := json.Unmarshal(payload, &receipt); err != nil || receipt.Revocation.GrantID != fault.apiGrantID {
		fault.apiSequenceFailure = fmt.Sprintf("decode revoke response: %v", err)
		return
	}
	if len(fault.apiSuccessPayloads) == 3 {
		if receipt.Replayed {
			fault.apiSequenceFailure = "fresh revoke response was marked replayed"
		}
		return
	}
	if len(fault.apiSuccessPayloads) != 4 || !receipt.Replayed {
		fault.apiSequenceFailure = "revoke replay response did not preserve the fresh revocation"
		return
	}
	fault.apiSequenceComplete = true
	fault.apiPhase = "complete"
	fault.activeMethod = ""
	fault.activePath = ""
	fault.remainingHidden = 0
}

func (fault *executionConsentMutationFault) snapshot() []executionConsentMutationAttempt {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	return append([]executionConsentMutationAttempt(nil), fault.attempts...)
}

func (fault *executionConsentMutationFault) finish() ([]executionConsentMutationAttempt, []byte) {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	attempts := append([]executionConsentMutationAttempt(nil), fault.attempts...)
	payload := append([]byte(nil), fault.hiddenSuccessPayload...)
	fault.activeMethod = ""
	fault.activePath = ""
	fault.resetAPISequenceLocked()
	return attempts, payload
}

func (fault *executionConsentMutationFault) finishAPISequence() executionConsentMutationAPISequenceResult {
	fault.mu.Lock()
	defer fault.mu.Unlock()
	payloads := make([][]byte, len(fault.apiSuccessPayloads))
	for index, payload := range fault.apiSuccessPayloads {
		payloads[index] = append([]byte(nil), payload...)
	}
	result := executionConsentMutationAPISequenceResult{
		attempts:        append([]executionConsentMutationAttempt(nil), fault.attempts...),
		successPayloads: payloads,
		grantID:         fault.apiGrantID,
		complete:        fault.apiSequenceComplete,
		failure:         fault.apiSequenceFailure,
	}
	fault.activeMethod = ""
	fault.activePath = ""
	fault.remainingHidden = 0
	fault.resetAPISequenceLocked()
	return result
}

func (fault *executionConsentMutationFault) resetAPISequenceLocked() {
	fault.apiSequence = false
	fault.apiPhase = ""
	fault.apiGrantID = ""
	fault.apiSuccessPayloads = nil
	fault.apiSequenceComplete = false
	fault.apiSequenceFailure = ""
}

func copyRecordedConsentResponse(writer http.ResponseWriter, response *httptest.ResponseRecorder) {
	for name, values := range response.Header() {
		for _, value := range values {
			writer.Header().Add(name, value)
		}
	}
	writer.WriteHeader(response.Code)
	_, _ = writer.Write(response.Body.Bytes())
}

type executionConsentTUIProcess struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  *synchronizedCLIOutput
	stderr  *synchronizedCLIOutput
}

func (fixture *snaplinkInertExecutionFixture) assertTUIConsentRetry(
	t *testing.T, conversationID string, preview executionConsentPreviewResponse,
) {
	t.Helper()
	firstRequest := len(fixture.recorder.snapshot())
	process := startExecutionConsentTUI(t, fixture, conversationID)
	grantID := exerciseExecutionConsentTUIGrant(t, fixture, process, conversationID, preview)
	exerciseExecutionConsentTUIRevoke(t, fixture, process, grantID)
	finishExecutionConsentTUI(t, process)
	requests := fixture.recorder.snapshot()[firstRequest:]
	assertExecutionConsentTUIRequestBoundary(t, requests, conversationID, grantID)
	assertSnaplinkRustCLIHasNoRuns(t, fixture.executable, fixture.server.URL, fixture.tokenA, conversationID)
}

func startExecutionConsentTUI(
	t *testing.T, fixture *snaplinkInertExecutionFixture, conversationID string,
) *executionConsentTUIProcess {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("execution-consent TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	t.Cleanup(cancel)
	command := exec.CommandContext(ctx, ptyScript, "-q", "-e", "-f", "/dev/null", "--", fixture.executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(fixture.server.URL, fixture.tokenA, home)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	process := &executionConsentTUIProcess{command: command, stdin: stdin, stdout: &synchronizedCLIOutput{}, stderr: &synchronizedCLIOutput{}}
	command.Stdout, command.Stderr = process.stdout, process.stderr
	if err := command.Start(); err != nil {
		t.Fatalf("execution-consent TUI start: %v", err)
	}
	t.Cleanup(func() {
		if command.ProcessState == nil {
			_ = stdin.Close()
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	})
	process.write(t, "open "+conversationID+"\nexecution-consent-preview\n")
	waitForTUIOutput(t, process.stdout, "No consent was granted")
	return process
}

func (process *executionConsentTUIProcess) write(t *testing.T, input string) {
	t.Helper()
	if _, err := process.stdin.Write([]byte(input)); err != nil {
		t.Fatalf("execution-consent TUI input %q: %v", input, err)
	}
}

func exerciseExecutionConsentTUIGrant(
	t *testing.T, fixture *snaplinkInertExecutionFixture, process *executionConsentTUIProcess,
	conversationID string, preview executionConsentPreviewResponse,
) string {
	t.Helper()
	path := conversationCollectionPath + "/" + conversationID + "/execution-consents"
	fixture.consentFault.arm(http.MethodPost, path)
	expiresAtMS := uint64(time.Now().Add(time.Hour).UnixMilli())
	process.write(t, fmt.Sprintf("execution-consent-grant --expires-at-ms %d --confirm-execution-profile\n", expiresAtMS))
	waitForTUIOutput(t, process.stdout, "grant outcome is unconfirmed")
	assertNoAutomaticConsentRetry(t, fixture.consentFault, http.MethodPost, path)
	process.write(t, "retry\n")
	waitForTUIOutput(t, process.stdout, "grant replayed historical receipt")
	attempts, payload := fixture.consentFault.finish()
	assertExecutionConsentAttemptPair(t, attempts, http.MethodPost, path)
	assertExecutionConsentGrantBody(t, attempts[0].body, preview, expiresAtMS)
	var result executionConsentGrantResponse
	if err := json.Unmarshal(payload, &result); err != nil || result.Replayed || result.Grant.GrantID == "" {
		t.Fatalf("hidden TUI grant receipt=%#v decode=%v body=%q", result, err, payload)
	}
	return result.Grant.GrantID
}

func exerciseExecutionConsentTUIRevoke(
	t *testing.T, fixture *snaplinkInertExecutionFixture, process *executionConsentTUIProcess, grantID string,
) {
	t.Helper()
	path := executionConsentCollectionPath + "/" + grantID
	fixture.consentFault.arm(http.MethodDelete, path)
	process.write(t, "execution-consent-revoke "+grantID+"\n")
	waitForTUIOutput(t, process.stdout, "revoke outcome is unconfirmed")
	assertNoAutomaticConsentRetry(t, fixture.consentFault, http.MethodDelete, path)
	process.write(t, "retry\n")
	waitForTUIOutput(t, process.stdout, "revoke replayed historical receipt")
	attempts, payload := fixture.consentFault.finish()
	assertExecutionConsentAttemptPair(t, attempts, http.MethodDelete, path)
	if attempts[0].body != "" {
		t.Fatalf("TUI revoke sent a body: %q", attempts[0].body)
	}
	var result revokeExecutionConsentResponse
	if err := json.Unmarshal(payload, &result); err != nil || result.Replayed || result.Revocation.GrantID != grantID {
		t.Fatalf("hidden TUI revoke receipt=%#v decode=%v body=%q", result, err, payload)
	}
}

func assertNoAutomaticConsentRetry(
	t *testing.T, fault *executionConsentMutationFault, method, path string,
) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	attempts := fault.snapshot()
	if len(attempts) != 1 || attempts[0].method != method || attempts[0].path != path {
		t.Fatalf("TUI consent mutation auto-retried or widened before explicit retry: %#v", attempts)
	}
}

func assertExecutionConsentAttemptPair(
	t *testing.T, attempts []executionConsentMutationAttempt, method, path string,
) {
	t.Helper()
	if len(attempts) != 2 {
		t.Fatalf("TUI consent attempts=%#v; expected exact same-key retry pair", attempts)
	}
	if attempts[0].method != method || attempts[0].path != path || attempts[1].method != method || attempts[1].path != path ||
		!strings.HasPrefix(attempts[0].key, "forge-tui-") || len(attempts[0].key) > 128 ||
		attempts[0].key != attempts[1].key || attempts[0].body != attempts[1].body {
		t.Fatalf("TUI consent retry drifted: %#v", attempts)
	}
	wantFirstStatus := http.StatusOK
	if method == http.MethodPost {
		wantFirstStatus = http.StatusCreated
	}
	if attempts[0].status != wantFirstStatus || attempts[1].status != http.StatusOK {
		t.Fatalf("TUI consent downstream statuses drifted: %#v", attempts)
	}
}

func assertExecutionConsentGrantBody(
	t *testing.T, body string, preview executionConsentPreviewResponse, expiresAtMS uint64,
) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &fields); err != nil || len(fields) != 5 {
		t.Fatalf("TUI grant body fields=%d decode=%v body=%q", len(fields), err, body)
	}
	want := fmt.Sprintf(`{"confirm_execution_profile":true,"expected_profile_id":%q,"expected_profile_sha256":%q,"expected_project_id":%q,"expires_at_ms":%d}`,
		preview.ProfileID, preview.ProfileSHA256, preview.ProjectID, expiresAtMS)
	var gotValue, wantValue any
	if json.Unmarshal([]byte(body), &gotValue) != nil || json.Unmarshal([]byte(want), &wantValue) != nil || !jsonEqual(gotValue, wantValue) {
		t.Fatalf("TUI grant body=%s want=%s", body, want)
	}
}

func jsonEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func finishExecutionConsentTUI(t *testing.T, process *executionConsentTUIProcess) {
	t.Helper()
	process.write(t, "quit\n")
	_ = process.stdin.Close()
	if err := process.command.Wait(); err != nil {
		t.Fatalf("execution-consent TUI failed: stdout=%q stderr=%q err=%v", process.stdout.String(), process.stderr.String(), err)
	}
	if process.stdout.Exceeded() || process.stderr.Exceeded() {
		t.Fatal("execution-consent TUI output exceeded the size limit")
	}
	output := process.stdout.String()
	for _, marker := range []string{"does not prove that consent is currently active", "does not assert any current consent state", "did not create or start a Run", "contact a Runner"} {
		if !strings.Contains(output, marker) {
			t.Fatalf("execution-consent TUI output omitted %q: %q", marker, output)
		}
	}
}

func assertExecutionConsentTUIRequestBoundary(
	t *testing.T, requests []recordedConversationRequest, conversationID, grantID string,
) {
	t.Helper()
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/prompts", query: "limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/execution-consents"},
		{method: http.MethodPost, path: conversationCollectionPath + "/" + conversationID + "/execution-consents"},
		{method: http.MethodPost, path: conversationCollectionPath + "/" + conversationID + "/execution-consents"},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
		{method: http.MethodDelete, path: executionConsentCollectionPath + "/" + grantID},
	}
	if len(requests) != len(want) {
		t.Fatalf("execution-consent TUI requests=%#v; want exact boundary=%#v", requests, want)
	}
	for index := range want {
		if requests[index] != want[index] {
			t.Fatalf("execution-consent TUI request[%d]=%#v want=%#v", index, requests[index], want[index])
		}
	}
}
