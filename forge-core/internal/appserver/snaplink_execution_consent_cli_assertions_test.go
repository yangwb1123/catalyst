package appserver

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func (fixture *snaplinkInertExecutionFixture) grantConsentWithCLI(
	t *testing.T,
	conversationID string,
	preview executionConsentPreviewResponse,
) executionConsentGrantResponse {
	t.Helper()
	expiresAtMS := uint64(time.Now().Add(time.Hour).UnixMilli())
	args := consentGrantCLIArgs(conversationID, preview, expiresAtMS)
	fixture.rejectDriftedConsentGrantWithCLI(t, args, conversationID)
	firstRequest := len(fixture.recorder.snapshot())
	fresh := fixture.runConsentGrantCLI(t, args, false)
	replay := fixture.runConsentGrantCLI(t, args, true)
	if !reflect.DeepEqual(replay.Grant, fresh.Grant) {
		t.Fatalf("execution-consent grant replay drifted: fresh=%#v replay=%#v", fresh, replay)
	}
	assertConsentCLIRequests(t, fixture.recorder.snapshot()[firstRequest:], "POST",
		conversationCollectionPath+"/"+conversationID+"/execution-consents")
	return fresh
}

func (fixture *snaplinkInertExecutionFixture) rejectDriftedConsentGrantWithCLI(
	t *testing.T,
	validArgs []string,
	conversationID string,
) {
	t.Helper()
	args := append([]string(nil), validArgs...)
	args[2] = "snaplink-cli-execution-consent-drift"
	for index, value := range args {
		if value == "--expected-profile-id" {
			args[index+1] = "stale-profile"
			break
		}
	}
	firstRequest := len(fixture.recorder.snapshot())
	output, stderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL,
		fixture.tokenA, t.TempDir(), args...)
	if err == nil || !strings.Contains(stderr, "HTTP 409 (execution_profile_changed)") ||
		!strings.Contains(stderr, "never automatically retried") {
		t.Fatalf("drifted execution-consent CLI stdout=%q stderr=%q err=%v", output, stderr, err)
	}
	assertSingleConsentCLIRequest(t, fixture.recorder.snapshot()[firstRequest:], "POST",
		conversationCollectionPath+"/"+conversationID+"/execution-consents")
}

func consentGrantCLIArgs(
	conversationID string,
	preview executionConsentPreviewResponse,
	expiresAtMS uint64,
) []string {
	return []string{
		"--json", "--idempotency-key", "snaplink-cli-execution-consent-grant",
		"remote", "execution-consent", "grant", conversationID,
		"--expected-project-id", preview.ProjectID,
		"--expected-profile-id", preview.ProfileID,
		"--expected-profile-sha256", preview.ProfileSHA256,
		"--expires-at-ms", fmt.Sprintf("%d", expiresAtMS),
		"--confirm-execution-profile",
	}
}

func (fixture *snaplinkInertExecutionFixture) runConsentGrantCLI(
	t *testing.T,
	args []string,
	wantReplay bool,
) executionConsentGrantResponse {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL,
		fixture.tokenA, t.TempDir(), args...)
	if err != nil {
		t.Fatalf("execution-consent grant CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var receipt executionConsentGrantResponse
	if err := json.Unmarshal([]byte(output), &receipt); err != nil ||
		receipt.Replayed != wantReplay || receipt.Grant.GrantID == "" {
		t.Fatalf("execution-consent grant CLI receipt=%#v stdout=%q decode=%v", receipt, output, err)
	}
	assertConsentCLIMessage(t, stderr, wantReplay)
	return receipt
}

func assertConsentCLIMessage(t *testing.T, stderr string, replayed bool) {
	t.Helper()
	if !strings.Contains(stderr, "No Run was created or started") {
		t.Fatalf("execution-consent CLI omitted no-Run boundary: %q", stderr)
	}
	if replayed && !strings.Contains(stderr, "does not assert") {
		t.Fatalf("execution-consent replay omitted historical-receipt warning: %q", stderr)
	}
}

func (fixture *snaplinkInertExecutionFixture) revokeConsentWithCLI(
	t *testing.T,
	grantID string,
) {
	t.Helper()
	args := []string{
		"--json", "--idempotency-key", "snaplink-cli-execution-consent-revoke",
		"remote", "execution-consent", "revoke", grantID,
	}
	firstRequest := len(fixture.recorder.snapshot())
	fresh := fixture.runConsentRevokeCLI(t, args, grantID, false)
	replay := fixture.runConsentRevokeCLI(t, args, grantID, true)
	if !reflect.DeepEqual(replay.Revocation, fresh.Revocation) {
		t.Fatalf("execution-consent revoke replay drifted: fresh=%#v replay=%#v", fresh, replay)
	}
	assertConsentCLIRequests(t, fixture.recorder.snapshot()[firstRequest:], "DELETE",
		executionConsentCollectionPath+"/"+grantID)
}

func (fixture *snaplinkInertExecutionFixture) runConsentRevokeCLI(
	t *testing.T,
	args []string,
	grantID string,
	wantReplay bool,
) revokeExecutionConsentResponse {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL,
		fixture.tokenA, t.TempDir(), args...)
	if err != nil {
		t.Fatalf("execution-consent revoke CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var receipt revokeExecutionConsentResponse
	if err := json.Unmarshal([]byte(output), &receipt); err != nil ||
		receipt.Replayed != wantReplay || receipt.Revocation.GrantID != grantID {
		t.Fatalf("execution-consent revoke CLI receipt=%#v stdout=%q decode=%v", receipt, output, err)
	}
	assertConsentCLIMessage(t, stderr, wantReplay)
	return receipt
}

func assertConsentCLIRequests(
	t *testing.T,
	requests []recordedConversationRequest,
	method string,
	path string,
) {
	t.Helper()
	if len(requests) != 2 {
		t.Fatalf("execution-consent CLI requests=%#v; expected exact retry pair", requests)
	}
	want := recordedConversationRequest{method: method, path: path}
	for _, request := range requests {
		if request != want {
			t.Fatalf("execution-consent CLI widened authority: got=%#v want=%#v", request, want)
		}
	}
}

func assertSingleConsentCLIRequest(
	t *testing.T,
	requests []recordedConversationRequest,
	method string,
	path string,
) {
	t.Helper()
	want := recordedConversationRequest{method: method, path: path}
	if len(requests) != 1 || requests[0] != want {
		t.Fatalf("execution-consent CLI requests=%#v; expected %#v", requests, want)
	}
}
