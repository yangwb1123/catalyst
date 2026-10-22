package appserver

import (
	"context"
	"net/http"
	"os/exec"
	"testing"
	"time"
)

func assertForgeConsoleBrowserRunObservationRequests(
	t *testing.T, requests []recordedConversationRequest, conversationID, runID string,
	expectSessionObservation, expectReceiptPreview bool,
) {
	t.Helper()
	want := map[recordedConversationRequest]bool{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"}:                                         true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/prompts", query: "limit=100"}:    true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs", query: "limit=25"}:        true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/observation"}: true,
	}
	timelinePath := conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/timeline"
	receiptPreviewRequest := recordedConversationRequest{
		method: http.MethodPost,
		path:   conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/runner-receipt-observation/preview",
	}
	sessionObservationRequest := recordedConversationRequest{
		method: http.MethodPost,
		path:   conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/device-observation/preview",
	}
	seen := make(map[recordedConversationRequest]bool, len(want))
	sessionObservationCount := 0
	receiptPreviewCount := 0
	var timelineAfter []uint64
	for _, request := range requests {
		if request.path == conversationChangesPath {
			if request.method != http.MethodGet || request.query != "after_cursor=0&limit=128" {
				t.Fatalf("unexpected Forge browser change-feed request %#v", request)
			}
			continue
		}
		if request.path == timelinePath {
			if request.method != http.MethodGet {
				t.Fatalf("unexpected Forge browser Run timeline request %#v", request)
			}
			sequence, ok := parseCursorQuery(request.query, "after_sequence")
			if !ok {
				t.Fatalf("unexpected Forge browser Run timeline cursor %#v", request)
			}
			timelineAfter = append(timelineAfter, sequence)
			continue
		}
		if expectSessionObservation && request == sessionObservationRequest {
			sessionObservationCount++
			continue
		}
		if expectReceiptPreview && request == receiptPreviewRequest {
			receiptPreviewCount++
			continue
		}
		if request.method != http.MethodGet || !want[request] {
			t.Fatalf("unexpected Forge browser Run observation request %#v", request)
		}
		seen[request] = true
	}
	if len(timelineAfter) < 2 || timelineAfter[0] != 0 || timelineAfter[1] == 0 {
		t.Fatalf("Forge browser Run timeline resume cursors=%#v; want [0, positive, ...]", timelineAfter)
	}
	for _, sequence := range timelineAfter[1:] {
		if sequence == 0 {
			t.Fatalf("Forge browser Run timeline replayed a zero cursor after resume: %#v", timelineAfter)
		}
	}
	for request := range want {
		if !seen[request] {
			t.Fatalf("Forge browser omitted Run observation request %#v; observed %#v", request, requests)
		}
	}
	if expectSessionObservation && sessionObservationCount != 1 {
		t.Fatalf("Forge browser session device observation POST count=%d want=1; observed %#v", sessionObservationCount, requests)
	}
	if expectReceiptPreview && receiptPreviewCount != 1 {
		t.Fatalf("Forge browser receipt preview POST count=%d want=1; observed %#v", receiptPreviewCount, requests)
	}
}

func appendSnaplinkRunObservationPrompt(
	t *testing.T, client *http.Client, baseURL, token, conversationID string,
) string {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/prompts", "run-observation-prompt",
		`{"content":"observe this completed Run","expected_version":1}`)
	var result struct {
		Prompt struct {
			ID             string `json:"id"`
			ConversationID string `json:"conversation_id"`
			Role           string `json:"role"`
		} `json:"prompt"`
		AggregateVersion uint64 `json:"aggregate_version"`
		Replayed         bool   `json:"replayed"`
	}
	if response.StatusCode != http.StatusCreated || !decodeSnaplinkResponse(t, response, &result) ||
		result.Prompt.ID == "" || result.Prompt.ConversationID != conversationID ||
		result.Prompt.Role != "user" || result.AggregateVersion != 2 || result.Replayed {
		t.Fatalf("Run observation Prompt status=%d result=%#v", response.StatusCode, result)
	}
	return result.Prompt.ID
}

func seedSnaplinkDeterministicRun(
	t *testing.T, executable, runtimeState, projectPath, conversationID, promptID string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable,
		"--state-dir", runtimeState, "--json", "--idempotency-key", "snaplink-run-observation",
		"-C", projectPath, "run", "start", conversationID, promptID, "--read", "README.md")
	command.Env = []string{}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("seed deterministic Run: %v: %s", err, output)
	}
	if len(output) == 0 {
		t.Fatal("seed deterministic Run returned no runtime evidence")
	}
}
