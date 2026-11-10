package appserver

import (
	"context"
	"encoding/json"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"forgeos/forge-core/internal/runtimebridge/model"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// runForgeMobileSharedSessionE2EWithToken drives the host-side Flutter
// lifecycle harness. The harness uses the same ForgeCredentialStore path as
// Android/iOS, with an injected secure-store backend because this environment
// does not provide a physical-device instrumentation runner.
func runForgeMobileSharedSessionE2EWithToken(
	t *testing.T,
	platform, prompt, idempotencyKey, apiURL, token, rotatedToken, conversationID string,
	clientInstanceID string, sessionViewJSON, resourceViewJSON, inventoryV2JSON json.RawMessage,
	expectedVersion, afterCursor uint64,
) {
	t.Helper()
	consoleRoot := forgeConsoleTestRoot(t)
	flutterExecutable := forgeConsoleTestFlutter(t, "Flutter is required for the host-side native lifecycle E2E")
	inputJSON := forgeMobileSharedSessionInputJSON(
		t, platform, prompt, idempotencyKey, apiURL, token, rotatedToken, conversationID,
		clientInstanceID, sessionViewJSON, resourceViewJSON, inventoryV2JSON, expectedVersion, afterCursor,
	)
	runForgeMobileSharedSessionFlutter(t, consoleRoot, flutterExecutable, inputJSON)
}

func forgeMobileSharedSessionInputJSON(
	t *testing.T,
	platform, prompt, idempotencyKey, apiURL, token, rotatedToken, conversationID string,
	clientInstanceID string, sessionViewJSON, resourceViewJSON, inventoryV2JSON json.RawMessage,
	expectedVersion, afterCursor uint64,
) []byte {
	t.Helper()
	inputJSON, err := json.Marshal(struct {
		Platform           string          `json:"platform"`
		APIURL             string          `json:"api_url"`
		AccessToken        string          `json:"access_token"`
		RotatedAccessToken string          `json:"rotated_access_token"`
		ConversationID     string          `json:"conversation_id"`
		ClientInstanceID   string          `json:"client_instance_id"`
		SessionView        json.RawMessage `json:"session_view"`
		ResourceView       json.RawMessage `json:"resource_view"`
		InventoryV2        json.RawMessage `json:"inventory_v2"`
		ExpectedVersion    uint64          `json:"expected_version"`
		AfterCursor        uint64          `json:"after_cursor"`
		Prompt             string          `json:"prompt"`
		IdempotencyKey     string          `json:"idempotency_key"`
	}{
		Platform: platform, APIURL: apiURL, AccessToken: token,
		RotatedAccessToken: rotatedToken,
		ConversationID:     conversationID, ClientInstanceID: clientInstanceID,
		SessionView: sessionViewJSON, ResourceView: resourceViewJSON,
		InventoryV2:     inventoryV2JSON,
		ExpectedVersion: expectedVersion,
		AfterCursor:     afterCursor, Prompt: prompt, IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		t.Fatalf("encode host-side native lifecycle input: %v", err)
	}
	return inputJSON
}

func runForgeMobileSharedSessionFlutter(t *testing.T, consoleRoot, flutterExecutable string, inputJSON []byte) {
	t.Helper()
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "mobile-shared-session-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private host-side native lifecycle input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub", "test/forge_mobile_shared_session_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_MOBILE_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter host-side native lifecycle E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Flutter host-side native lifecycle E2E output exceeded the size limit")
	}
}

// nativeMobileInventoryV2JSON returns the exact test-only observation passed
// to the host-side cold-start input. Validate the owner, device/instance
// tuple, and all-false authority here so the Flutter process cannot silently
// receive a fixture that differs from the authenticated candidate route.
func nativeMobileInventoryV2JSON(
	t *testing.T,
	issuer, subject, tenant string,
) json.RawMessage {
	t.Helper()
	owner := placementowner.Owner{Issuer: issuer, Subject: subject, TenantID: tenant}
	value := fixtureDeviceInventoryReadV2Value(owner)
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(value); err != nil {
		t.Fatalf("validate native inventory v2 fixture: %v", err)
	}
	if value.Owner != owner || len(value.Devices) != 1 ||
		value.Devices[0].InstanceID != "runner-a" ||
		value.Devices[0].Device.DeviceID != "device-a" ||
		value.Devices[0].Device.Owner != owner ||
		value.Devices[0].Device.ReservationState != "reserved" ||
		len(value.Devices[0].Device.GPUs) != 2 || value.ExecutionAuthorized ||
		value.ReservationCreated || value.DispatchPerformed {
		t.Fatalf("native inventory v2 fixture owner/tuple/authority mismatch: %#v", value)
	}
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode native inventory v2 fixture: %v", err)
	}
	return body
}

func readOwnedConversationAggregateVersion(
	t *testing.T,
	client *http.Client,
	baseURL, token, conversationID string,
) uint64 {
	t.Helper()
	response := doConversationClientRequest(
		t, client, baseURL, token, http.MethodGet,
		conversationCollectionPath+"/"+conversationID, "", "", "",
	)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read Conversation detail status=%d body=%q",
			response.StatusCode, readConversationClientBody(t, response))
	}
	var entry model.OwnedConversationEntry
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		_ = response.Body.Close()
		t.Fatalf("decode Conversation detail: %v", err)
	}
	_ = response.Body.Close()
	if entry.Conversation.ID != conversationID || entry.AggregateVersion == 0 {
		t.Fatalf("invalid Conversation detail=%#v", entry)
	}
	return entry.AggregateVersion
}

func readOwnedConversationCursor(
	t *testing.T,
	client *http.Client,
	baseURL, token string,
) uint64 {
	t.Helper()
	var after uint64
	for page := 0; page < 32; page++ {
		response := doConversationClientRequest(
			t, client, baseURL, token, http.MethodGet,
			conversationChangesPath+"?after_cursor="+strconv.FormatUint(after, 10)+"&limit=128",
			"", "", "",
		)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("read owner Conversation cursor status=%d body=%q",
				response.StatusCode, readConversationClientBody(t, response))
		}
		var changes model.OwnedConversationChangePage
		if err := json.NewDecoder(response.Body).Decode(&changes); err != nil {
			_ = response.Body.Close()
			t.Fatalf("decode owner Conversation cursor: %v", err)
		}
		_ = response.Body.Close()
		if changes.AfterCursor != after || changes.ScannedThroughCursor < after {
			t.Fatalf("owner cursor did not make valid progress: %#v", changes)
		}
		if !changes.HasMore {
			return changes.ScannedThroughCursor
		}
		if changes.ScannedThroughCursor == after {
			t.Fatalf("owner cursor made no progress with more pages: %#v", changes)
		}
		after = changes.ScannedThroughCursor
	}
	t.Fatal("owner Conversation cursor exceeded bounded pages")
	return 0
}

func readNativeClientInstanceViewJSON(
	t *testing.T, client *http.Client, baseURL, token, path string,
) json.RawMessage {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet, path, "", "")
	body := []byte(readConversationClientBody(t, response))
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read client-instance view path=%s status=%d body=%q", path, response.StatusCode, body)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(body, &object); err != nil || object == nil {
		t.Fatalf("decode client-instance view path=%s: %v body=%q", path, err, body)
	}
	return json.RawMessage(body)
}

func assertForgeMobileSharedSessionRequestsArePromptOnly(
	t *testing.T,
	requests []recordedConversationRequest,
	conversationID string,
	afterCursor uint64,
) {
	t.Helper()
	promptPath := conversationCollectionPath + "/" + conversationID + "/prompts"
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: "/api/v1/client-instances/session-view"},
		{method: http.MethodGet, path: "/api/v1/client-instances/resource-view"},
		{method: http.MethodGet, path: deviceInventoryReadCandidateV2Path},
		{method: http.MethodPost, path: schedulerSelectionPreviewPath},
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"},
		{method: http.MethodGet, path: conversationChangesPath, query: "after_cursor=" + strconv.FormatUint(afterCursor, 10) + "&limit=128"},
		{method: http.MethodGet, path: promptPath, query: "limit=100"},
		{method: http.MethodPost, path: promptPath},
		{method: http.MethodGet, path: "/api/v1/client-instances/session-view"},
		{method: http.MethodGet, path: "/api/v1/client-instances/resource-view"},
		{method: http.MethodGet, path: deviceInventoryReadCandidateV2Path},
		{method: http.MethodPost, path: schedulerSelectionPreviewPath},
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"},
		{method: http.MethodPost, path: promptPath},
		{method: http.MethodGet, path: promptPath, query: "limit=100"},
		{method: http.MethodGet, path: conversationChangesStreamPath, query: "after_cursor=" + strconv.FormatUint(afterCursor, 10) + "&limit=128&wait_ms=0"},
	}
	if len(requests) != len(want) {
		t.Fatalf("host-side native lifecycle issued %d requests; want exactly %d prompt/session calls: %#v",
			len(requests), len(want), requests)
	}
	for index, request := range requests {
		if request != want[index] {
			t.Fatalf("host-side native lifecycle request[%d]=%#v want=%#v (devices, Run-intents, placement, and dispatch must remain untouched)",
				index, request, want[index])
		}
		if (strings.Contains(request.path, "/devices") && request.path != deviceInventoryReadCandidateV2Path) ||
			(strings.Contains(request.path, "placement") && request.path != schedulerSelectionPreviewPath) ||
			strings.Contains(request.path, "/run-intents") ||
			strings.Contains(request.path, "dispatch") {
			t.Fatalf("host-side native lifecycle touched a forbidden route (only scheduler preview is allowed under placement): %#v", request)
		}
	}
}

func assertForgeMobileSharedSessionVisibleToGoClient(
	t *testing.T,
	client *http.Client,
	baseURL, token, conversationID, expectedPrompt string,
	expectedVersion uint64,
) {
	t.Helper()
	entryVersion := readOwnedConversationAggregateVersion(
		t, client, baseURL, token, conversationID,
	)
	if entryVersion != expectedVersion+1 {
		t.Fatalf("host-side native lifecycle aggregate version=%d want=%d",
			entryVersion, expectedVersion+1)
	}
	promptPath := conversationCollectionPath + "/" + conversationID + "/prompts"
	response := doConversationClientRequest(
		t, client, baseURL, token, http.MethodGet, promptPath+"?limit=100", "", "", "",
	)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read host-side native Prompt history status=%d body=%q",
			response.StatusCode, readConversationClientBody(t, response))
	}
	var history model.ConversationPromptPage
	if err := json.NewDecoder(response.Body).Decode(&history); err != nil {
		_ = response.Body.Close()
		t.Fatalf("decode host-side native Prompt history: %v", err)
	}
	_ = response.Body.Close()
	matching := 0
	for _, prompt := range history.Prompts {
		if prompt.Content == expectedPrompt {
			matching++
		}
	}
	if matching != 1 {
		t.Fatalf("host-side native lifecycle Prompt count=%d history=%#v", matching, history)
	}
}
