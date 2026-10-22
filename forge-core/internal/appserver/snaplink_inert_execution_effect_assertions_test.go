package appserver

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	intentmodel "forgeos/forge-core/internal/runtimebridge/intentmodel"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func assertSnaplinkRustCLIRequestsHaveNoExecutionOrDeviceEffects(
	t *testing.T, requests []recordedConversationRequest, conversationID, intentID, freshIntentID string,
) {
	t.Helper()
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/prompts", query: "limit=128"},
		{method: http.MethodGet, path: conversationChangesPath, query: "after_cursor=0&limit=128"},
		{method: http.MethodPost, path: conversationCollectionPath + "/" + conversationID + "/run-intents"},
		{method: http.MethodPost, path: conversationCollectionPath + "/" + conversationID + "/run-intents"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs", query: "limit=25"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents", query: "limit=25"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents/" + intentID + "/timeline", query: "after_sequence=0&limit=25"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents/" + freshIntentID + "/timeline", query: "after_sequence=0&limit=25"},
		{method: http.MethodGet, path: deviceInventoryReadCandidatePath},
		{method: http.MethodPost, path: devicePlacementPreviewPath},
	}
	if len(requests) != len(want) {
		t.Fatalf("Snaplink JWT CLI issued %d HTTP requests; expected only read-only session/Prompt/Run calls: %#v", len(requests), requests)
	}
	for index, request := range requests {
		if request != want[index] {
			t.Fatalf("Snaplink JWT CLI request[%d]=%#v want=%#v (device and Run effect routes must remain untouched)", index, request, want[index])
		}
	}
}

func assertSnaplinkRustTUIRequestsHaveNoExecutionOrDeviceEffects(
	t *testing.T, requests []recordedConversationRequest, conversationID, intentID string,
) {
	t.Helper()
	promptPath := conversationCollectionPath + "/" + conversationID + "/prompts"
	changeQuery := "after_cursor=3&limit=128"
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		changeQuery = "after_cursor=6&limit=128"
	}
	want := []recordedConversationRequest{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: promptPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationChangesPath, query: "after_cursor=0&limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: promptPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents", query: "limit=25"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents/" + intentID + "/timeline", query: "after_sequence=0&limit=25"},
		{method: http.MethodPost, path: conversationCollectionPath + "/" + conversationID + "/run-intents"},
		{method: http.MethodGet, path: promptPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationChangesPath, query: changeQuery},
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: promptPath, query: "limit=128"},
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents", query: "limit=25"},
		// The post-submit sync refreshes the explicitly opened pending-intent
		// view, and the following run-intents command reads the same page again.
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/run-intents", query: "limit=25"},
		{method: http.MethodGet, path: deviceInventoryReadCandidatePath},
		{method: http.MethodPost, path: promptPath},
		{method: http.MethodGet, path: promptPath, query: "limit=128"},
		{method: http.MethodPost, path: devicePlacementPreviewPath},
	}
	if len(requests) != len(want) {
		t.Fatalf("Snaplink JWT TUI issued %d HTTP requests; expected only shared-session and change-feed calls: %#v", len(requests), requests)
	}
	for index, request := range requests {
		if request != want[index] {
			t.Fatalf("Snaplink JWT TUI request[%d]=%#v want=%#v (device and Run effect routes must remain untouched)", index, request, want[index])
		}
	}
}

func snaplinkCreateProjectConversation(
	t *testing.T, client *http.Client, baseURL, token, projectID string,
) model.Conversation {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodPost,
		conversationCollectionPath, "snaplink-execution-conversation",
		fmt.Sprintf(`{"scope":{"kind":"project","id":%q},"title":"Shared from client A"}`, projectID))
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("Snaplink project Conversation create status=%d body=%q", response.StatusCode, readConversationClientBody(t, response))
	}
	var conversation model.Conversation
	if !decodeSnaplinkResponse(t, response, &conversation) || conversation.ID == "" ||
		conversation.Scope != (model.ConversationScope{Kind: "project", ID: projectID}) {
		t.Fatalf("Snaplink project Conversation=%#v", conversation)
	}
	return conversation
}

func snaplinkPreviewExecutionConsent(
	t *testing.T, client *http.Client, baseURL, token, conversationID, projectID string,
	profile intentmodel.ServerExecutionProfile,
) executionConsentPreviewResponse {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		conversationCollectionPath+"/"+conversationID+"/execution-consents", "", "")
	var preview executionConsentPreviewResponse
	if response.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, response, &preview) ||
		preview.ConversationID != conversationID || preview.ProjectID != projectID ||
		preview.ProfileID != profile.ID || preview.ProfileSHA256 != hex.EncodeToString(profile.SHA256[:]) {
		t.Fatalf("Snaplink execution consent preview status=%d preview=%#v", response.StatusCode, preview)
	}
	return preview
}

func snaplinkGrantExecutionConsent(
	t *testing.T, client *http.Client, baseURL, token, conversationID string,
	preview executionConsentPreviewResponse,
) executionConsentGrantResponse {
	t.Helper()
	expires := uint64(time.Now().Add(time.Hour).UnixMilli())
	body := executionGrantBody(preview, expires)
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/execution-consents", "snaplink-execution-consent", body)
	var grant executionConsentGrantResponse
	if response.StatusCode != http.StatusCreated || !decodeSnaplinkResponse(t, response, &grant) ||
		grant.Replayed || grant.Grant.GrantID == "" || grant.Grant.ExpiresAtMS != expires {
		t.Fatalf("Snaplink execution consent grant status=%d grant=%#v", response.StatusCode, grant)
	}
	return grant
}

func snaplinkSubmitPendingIntent(
	t *testing.T, client *http.Client, baseURL, token, conversationID, key string,
	expectedVersion uint64, content, projectID string, profile intentmodel.ServerExecutionProfile,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/run-intents", key,
		fmt.Sprintf(`{"content":%q,"expected_version":%d}`, content, expectedVersion))
	var result intentmodel.PendingRunIntentSubmissionResult
	if response.StatusCode != http.StatusCreated || !decodeSnaplinkResponse(t, response, &result) || result.Replayed ||
		result.Intent.IntentID == "" || result.Intent.Status != "pending" || result.Intent.ProjectID != projectID ||
		result.Intent.ProfileID != profile.ID || result.Prompt.Content != content || result.InitialEvent.Type != "submitted" {
		t.Fatalf("Snaplink pending intent status=%d result=%#v", response.StatusCode, result)
	}
	return result
}

func snaplinkAssertPendingIntentViews(
	t *testing.T, client *http.Client, baseURL, token, conversationID string,
	first intentmodel.PendingRunIntentSubmissionResult,
) {
	t.Helper()
	path := conversationCollectionPath + "/" + conversationID + "/run-intents"
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet, path, "", "")
	var page intentmodel.OwnedPendingRunIntentPage
	if response.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, response, &page) || len(page.Intents) != 1 ||
		page.Intents[0].IntentID != first.Intent.IntentID {
		t.Fatalf("Snaplink pending intent page status=%d page=%#v", response.StatusCode, page)
	}
	timeline := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		path+"/"+first.Intent.IntentID+"/timeline", "", "")
	var timelinePage intentmodel.OwnedPendingRunIntentTimelinePage
	if timeline.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, timeline, &timelinePage) || len(timelinePage.Events) != 1 ||
		timelinePage.Events[0].Type != "submitted" {
		t.Fatalf("Snaplink pending intent timeline status=%d page=%#v", timeline.StatusCode, timelinePage)
	}
	runs := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		conversationCollectionPath+"/"+conversationID+"/runs?limit=25", "", "")
	var runPage struct {
		Runs []json.RawMessage `json:"runs"`
	}
	if runs.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, runs, &runPage) || len(runPage.Runs) != 0 {
		t.Fatalf("pending intent created a normal Run status=%d runs=%#v", runs.StatusCode, runPage.Runs)
	}
}

func snaplinkAssertFreshPendingIntentReadback(
	t *testing.T, client *http.Client, baseURL, token, conversationID string,
	first intentmodel.PendingRunIntentSubmissionResult, additional ...map[string]uint64,
) {
	t.Helper()
	prompts, promptContents := snaplinkReadFreshPendingPrompts(t, client, baseURL, token, conversationID)
	expectedPendingContents := snaplinkExpectedPendingContents(promptContents, first, additional)
	assertSnaplinkFreshPendingPromptCount(t, prompts, promptContents, expectedPendingContents)
	assertSnaplinkFreshPendingReceipts(t, client, baseURL, token, conversationID, promptContents, expectedPendingContents)
	runs := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		conversationCollectionPath+"/"+conversationID+"/runs?limit=25", "", "")
	var runPage struct {
		Runs []json.RawMessage `json:"runs"`
	}
	if runs.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, runs, &runPage) || len(runPage.Runs) != 0 {
		t.Fatalf("fresh pending readback created a normal Run status=%d runs=%#v", runs.StatusCode, runPage.Runs)
	}
}

func snaplinkReadFreshPendingPrompts(t *testing.T, client *http.Client, baseURL, token, conversationID string) (model.ConversationPromptPage, map[string]string) {
	t.Helper()
	promptResponse := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		conversationCollectionPath+"/"+conversationID+"/prompts?limit=128", "", "")
	var prompts model.ConversationPromptPage
	if promptResponse.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, promptResponse, &prompts) ||
		prompts.ConversationID != conversationID || prompts.HasMore {
		t.Fatalf("fresh Snaplink Prompt readback status=%d page=%#v", promptResponse.StatusCode, prompts)
	}
	promptContents := make(map[string]string, len(prompts.Prompts))
	for _, prompt := range prompts.Prompts {
		if prompt.ConversationID != conversationID || prompt.Role != "user" || prompt.ID == "" {
			t.Fatalf("fresh Snaplink Prompt readback contained invalid prompt=%#v", prompt)
		}
		promptContents[prompt.ID] = prompt.Content
	}
	return prompts, promptContents
}

func snaplinkExpectedPendingContents(promptContents map[string]string, first intentmodel.PendingRunIntentSubmissionResult, additional []map[string]uint64) map[string]uint64 {
	expectedPendingContents := map[string]uint64{
		"prompt sent from client B":    first.Intent.AggregateVersion,
		"pending intent from Rust CLI": first.Intent.AggregateVersion + 1,
	}
	for _, extra := range additional {
		for content, version := range extra {
			expectedPendingContents[content] = version
		}
	}
	if _, ok := promptContentsByContent(promptContents)["pending intent from Flutter Console"]; ok {
		expectedPendingContents["pending intent from Flutter Console"] = first.Intent.AggregateVersion + 2
	}
	if _, ok := promptContentsByContent(promptContents)["pending intent from Rust TUI"]; ok {
		tuiVersion := first.Intent.AggregateVersion + 2
		if _, hasFlutter := expectedPendingContents["pending intent from Flutter Console"]; hasFlutter {
			tuiVersion = first.Intent.AggregateVersion + 5
		}
		expectedPendingContents["pending intent from Rust TUI"] = tuiVersion
	}
	return expectedPendingContents
}

func assertSnaplinkFreshPendingPromptCount(t *testing.T, prompts model.ConversationPromptPage, promptContents map[string]string, expectedPendingContents map[string]uint64) {
	t.Helper()
	expectedPromptCount := len(expectedPendingContents)
	if _, ok := promptContentsByContent(promptContents)["Prompt submitted by Snaplink Flutter API client"]; ok {
		expectedPromptCount++
	}
	if _, ok := promptContentsByContent(promptContents)["Prompt submitted from Snaplink Flutter screen"]; ok {
		expectedPromptCount++
	}
	if _, ok := promptContentsByContent(promptContents)["Prompt from Snaplink-authenticated Rust TUI"]; ok {
		expectedPromptCount++
	}
	if len(prompts.Prompts) != expectedPromptCount {
		t.Fatalf("fresh Snaplink Prompt readback omitted or duplicated cross-client writes: page=%#v expected=%d", prompts, expectedPromptCount)
	}

}

func assertSnaplinkFreshPendingReceipts(t *testing.T, client *http.Client, baseURL, token, conversationID string, promptContents map[string]string, expectedPendingContents map[string]uint64) {
	t.Helper()
	path := conversationCollectionPath + "/" + conversationID + "/run-intents"
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet, path+"?limit=25", "", "")
	var page intentmodel.OwnedPendingRunIntentPage
	if response.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, response, &page) ||
		page.ConversationID != conversationID || len(page.Intents) != len(expectedPendingContents) || page.HasMore {
		t.Fatalf("fresh Snaplink pending intent page status=%d page=%#v expected=%d", response.StatusCode, page, len(expectedPendingContents))
	}
	seenPendingContents := make(map[string]bool, len(page.Intents))
	for _, intent := range page.Intents {
		content, ok := promptContents[intent.PromptID]
		version, expected := expectedPendingContents[content]
		if !ok || !expected || seenPendingContents[content] || intent.ConversationID != conversationID ||
			intent.Status != "pending" || intent.IntentID == "" || intent.LatestSequence != 1 ||
			intent.AggregateVersion != version {
			t.Fatalf("fresh Snaplink pending intent binding/version drifted: intent=%#v content=%q page=%#v", intent, content, page)
		}
		seenPendingContents[content] = true
		assertSnaplinkFreshPendingTimeline(t, client, baseURL, token, conversationID, intent.IntentID, content)
	}
	if len(seenPendingContents) != len(expectedPendingContents) {
		t.Fatalf("fresh Snaplink pending readback omitted a receipt: page=%#v seen=%#v", page, seenPendingContents)
	}
}

func assertSnaplinkFreshPendingTimeline(t *testing.T, client *http.Client, baseURL, token, conversationID, intentID, content string) {
	t.Helper()
	path := conversationCollectionPath + "/" + conversationID + "/run-intents"
	timelineResponse := snaplinkConversationRequest(t, client, baseURL, token, http.MethodGet,
		path+"/"+intentID+"/timeline", "", "")
	rawTimeline := readConversationClientBody(t, timelineResponse)
	if timelineResponse.StatusCode != http.StatusOK || strings.Contains(rawTimeline, content) {
		t.Fatalf("fresh Snaplink pending timeline leaked Prompt content status=%d body=%q", timelineResponse.StatusCode, rawTimeline)
	}
	var timelinePage intentmodel.OwnedPendingRunIntentTimelinePage
	if err := json.Unmarshal([]byte(rawTimeline), &timelinePage); err != nil ||
		timelinePage.ConversationID != conversationID || timelinePage.IntentID != intentID ||
		timelinePage.AfterSequence != 0 || timelinePage.ScannedThroughSequence != 1 ||
		timelinePage.HasMore || len(timelinePage.Events) != 1 || timelinePage.Events[0].Sequence != 1 ||
		timelinePage.Events[0].Type != "submitted" {
		t.Fatalf("fresh Snaplink pending timeline=%#v body=%q decode=%v", timelinePage, rawTimeline, err)
	}
}

func promptContentsByContent(prompts map[string]string) map[string]struct{} {
	contents := make(map[string]struct{}, len(prompts))
	for _, content := range prompts {
		contents[content] = struct{}{}
	}
	return contents
}
