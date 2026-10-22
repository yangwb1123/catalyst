package appserver

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func assertForgeConsoleNativeRunObservationRequests(
	t *testing.T, requests []recordedConversationRequest, conversationID, runID string,
) {
	t.Helper()
	timelinePath := conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/timeline"
	deviceObservationPath := conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/device-observation/preview"
	receiptObservationPath := conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/runner-receipt-observation/preview"
	want := map[recordedConversationRequest]bool{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"}:                                      true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/prompts", query: "limit=100"}: true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs", query: "limit=25"}:     true,
	}
	seen, timelineAfter, deviceObservationCount, receiptObservationCount := scanForgeConsoleNativeRunObservationRequests(
		t, requests, want, timelinePath, deviceObservationPath, receiptObservationPath)
	for request := range want {
		if !seen[request] {
			t.Fatalf("Forge native screen omitted Run observation request %#v; observed %#v", request, requests)
		}
	}
	if len(timelineAfter) != 2 || timelineAfter[0] != 0 || timelineAfter[1] == 0 {
		t.Fatalf("Forge native Run timeline resume cursors=%#v; want [0, positive]", timelineAfter)
	}
	if deviceObservationCount != 1 {
		t.Fatalf("Forge native device observation POST count=%d want=1; observed %#v", deviceObservationCount, requests)
	}
	if receiptObservationCount != 1 {
		t.Fatalf("Forge native Runner receipt observation POST count=%d want=1; observed %#v", receiptObservationCount, requests)
	}
}

func scanForgeConsoleNativeRunObservationRequests(t *testing.T, requests []recordedConversationRequest, want map[recordedConversationRequest]bool, timelinePath, deviceObservationPath, receiptObservationPath string) (map[recordedConversationRequest]bool, []uint64, int, int) {
	t.Helper()
	seen := make(map[recordedConversationRequest]bool, len(want))
	var timelineAfter []uint64
	deviceObservationCount := 0
	receiptObservationCount := 0
	for _, request := range requests {
		if request.path == conversationChangesPath {
			if request.method != http.MethodGet || !validCursorQuery(request.query, "after_cursor") {
				t.Fatalf("unexpected Forge native Run observation change-feed request %#v", request)
			}
			continue
		}
		if request.path == timelinePath {
			if request.method != http.MethodGet {
				t.Fatalf("unexpected Forge native Run timeline request %#v", request)
			}
			sequence, ok := parseCursorQuery(request.query, "after_sequence")
			if !ok {
				t.Fatalf("unexpected Forge native Run timeline cursor %#v", request)
			}
			timelineAfter = append(timelineAfter, sequence)
			continue
		}
		if request.path == deviceObservationPath {
			if request.method != http.MethodPost || request.query != "" {
				t.Fatalf("unexpected Forge native device observation request %#v", request)
			}
			deviceObservationCount++
			continue
		}
		if request.path == receiptObservationPath {
			if request.method != http.MethodPost || request.query != "" {
				t.Fatalf("unexpected Forge native Runner receipt observation request %#v", request)
			}
			receiptObservationCount++
			continue
		}
		if !want[request] {
			t.Fatalf("unexpected Forge native Run observation request %#v", request)
		}
		seen[request] = true
	}
	return seen, timelineAfter, deviceObservationCount, receiptObservationCount
}

func validCursorQuery(query, key string) bool {
	_, ok := parseCursorQuery(query, key)
	return ok
}

func parseCursorQuery(query, key string) (uint64, bool) {
	prefix := key + "="
	if !strings.HasPrefix(query, prefix) || !strings.HasSuffix(query, "&limit=128") {
		return 0, false
	}
	value := strings.TrimSuffix(strings.TrimPrefix(query, prefix), "&limit=128")
	if value == "" {
		return 0, false
	}
	cursor, err := strconv.ParseUint(value, 10, 64)
	return cursor, err == nil
}

func (fixture *snaplinkRunObservationFixture) assertCLIRequests(t *testing.T, cliRequests []recordedConversationRequest, runID string) {
	t.Helper()
	base := conversationCollectionPath + "/" + fixture.conversationID + "/runs"
	runObservedPath := base + "/" + runID + "/observation"
	sessionObservationPath := base + "/" + runID + "/device-observation/preview"
	wantCLI := []recordedConversationRequest{
		{method: http.MethodGet, path: base, query: "limit=25"},
		{method: http.MethodGet, path: runObservedPath},
		{method: http.MethodGet, path: runObservedPath},
		{method: http.MethodPost, path: sessionObservationPath},
		{method: http.MethodPost, path: devicePlacementPreviewPath},
		{method: http.MethodGet, path: base + "/" + runID + "/timeline", query: "after_sequence=0&limit=128"},
	}
	if len(cliRequests) != len(wantCLI) {
		t.Fatalf("Run observation CLI issued %d requests; want %#v got %#v", len(cliRequests), wantCLI, cliRequests)
	}
	for index, request := range cliRequests {
		if request != wantCLI[index] {
			t.Fatalf("Run observation CLI request[%d]=%#v want=%#v", index, request, wantCLI[index])
		}
	}
}

func (fixture *snaplinkRunObservationFixture) assertTUIRequests(t *testing.T, tuiRequests []recordedConversationRequest, runID string) {
	t.Helper()
	base := conversationCollectionPath + "/" + fixture.conversationID
	wantTUI := []recordedConversationRequest{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=128"},
		{method: http.MethodGet, path: base + "/prompts", query: "limit=128"},
		{method: http.MethodGet, path: base + "/runs", query: "limit=25"},
		{method: http.MethodGet, path: base + "/runs/" + runID + "/observation"},
		{method: http.MethodPost, path: base + "/runs/" + runID + "/device-observation/preview"},
		{method: http.MethodGet, path: base + "/runs/" + runID + "/timeline", query: "after_sequence=0&limit=128"},
	}
	if len(tuiRequests) != len(wantTUI) {
		t.Fatalf("Run observation TUI issued %d requests; want %#v got %#v", len(tuiRequests), wantTUI, tuiRequests)
	}
	for index, request := range tuiRequests {
		if request != wantTUI[index] {
			t.Fatalf("Run observation TUI request[%d]=%#v want=%#v", index, request, wantTUI[index])
		}
	}
}

func (fixture *snaplinkRunObservationFixture) runConsoleObservationAPIs(t *testing.T, evidence snaplinkRunObservationEvidence) {
	t.Helper()
	conversationID, runID := fixture.conversationID, evidence.runID
	base := conversationCollectionPath + "/" + conversationID + "/runs"
	firstFlutterRequest := len(fixture.recorder.snapshot())
	runForgeConsoleRunObservationAPITest(
		t, fixture.server.URL, fixture.token, fixture.issuer, conversationID, runID, evidence.sessionBody,
		evidence.sessionOutput, evidence.runObservedJSON, evidence.receiptJSON,
	)
	flutterRequests := fixture.recorder.snapshot()[firstFlutterRequest:]
	wantFlutter := []recordedConversationRequest{
		{method: http.MethodGet, path: base, query: "limit=25"},
		{method: http.MethodGet, path: base + "/" + runID + "/observation"},
		{method: http.MethodGet, path: base + "/" + runID + "/timeline", query: "after_sequence=0&limit=128"},
		{method: http.MethodPost, path: base + "/" + runID + "/device-observation/preview"},
		{method: http.MethodPost, path: base + "/" + runID + "/runner-receipt-observation/preview"},
	}
	if len(flutterRequests) != len(wantFlutter) {
		t.Fatalf("Run observation Flutter API issued %d requests; want %#v got %#v", len(flutterRequests), wantFlutter, flutterRequests)
	}
	for index, request := range flutterRequests {
		if request != wantFlutter[index] {
			t.Fatalf("Run observation Flutter request[%d]=%#v want=%#v", index, request, wantFlutter[index])
		}
	}
	assertNoDeviceOrDispatchRequests(t, flutterRequests)
	firstUncertainFlutterRequest := len(fixture.recorder.snapshot())
	runForgeConsoleRunObservationAPITest(
		t, fixture.server.URL, fixture.token, fixture.issuer, conversationID, runID, evidence.sessionBody,
		evidence.sessionOutput, evidence.runObservedJSON, evidence.uncertainReceiptJSON,
	)
	uncertainFlutterRequests := fixture.recorder.snapshot()[firstUncertainFlutterRequest:]
	if len(uncertainFlutterRequests) != len(wantFlutter) {
		t.Fatalf("uncertain Run observation Flutter API issued %d requests; want %#v got %#v", len(uncertainFlutterRequests), wantFlutter, uncertainFlutterRequests)
	}
	for index, request := range uncertainFlutterRequests {
		if request != wantFlutter[index] {
			t.Fatalf("uncertain Run observation Flutter request[%d]=%#v want=%#v", index, request, wantFlutter[index])
		}
	}
	assertNoDeviceOrDispatchRequests(t, uncertainFlutterRequests)
}

func (fixture *snaplinkRunObservationFixture) runConsoleObservationWidgets(t *testing.T, evidence snaplinkRunObservationEvidence) {
	t.Helper()
	firstFlutterWidgetRequest := len(fixture.recorder.snapshot())
	runForgeConsoleRunObservationWidgetE2ETest(
		t, fixture.server.URL, fixture.token, fixture.conversationID, evidence.runID, evidence.runObservedJSON, evidence.sessionBody,
		evidence.runIntentJSON, evidence.runnerExecutionJSON, evidence.receiptJSON,
	)
	widgetRequests := fixture.recorder.snapshot()[firstFlutterWidgetRequest:]
	assertForgeConsoleNativeRunObservationRequests(t, widgetRequests, fixture.conversationID, evidence.runID)
	assertNoDeviceOrDispatchRequests(t, widgetRequests)
	firstUncertainFlutterWidgetRequest := len(fixture.recorder.snapshot())
	runForgeConsoleRunObservationWidgetE2ETest(
		t, fixture.server.URL, fixture.token, fixture.conversationID, evidence.runID, evidence.runObservedJSON, evidence.sessionBody,
		evidence.runIntentJSON, evidence.runnerExecutionJSON, evidence.uncertainReceiptJSON,
	)
	uncertainWidgetRequests := fixture.recorder.snapshot()[firstUncertainFlutterWidgetRequest:]
	assertForgeConsoleNativeRunObservationRequests(t, uncertainWidgetRequests, fixture.conversationID, evidence.runID)
	assertNoDeviceOrDispatchRequests(t, uncertainWidgetRequests)
}

func (fixture *snaplinkRunObservationFixture) runBrowserObservationClients(t *testing.T, evidence snaplinkRunObservationEvidence) {
	t.Helper()
	firstBrowserRequest := len(fixture.recorder.snapshot())
	runForgeConsoleBrowserRunObservationE2EWithToken(
		t, fixture.server.URL, fixture.token, fixture.conversationID, evidence.runID,
		evidence.runObservedJSON, []byte(evidence.sessionBody), nil, evidence.receiptJSON,
	)
	browserRequests := fixture.recorder.snapshot()[firstBrowserRequest:]
	assertForgeConsoleBrowserRunObservationRequests(t, browserRequests, fixture.conversationID, evidence.runID,
		true, evidence.receiptJSON != nil)
	assertNoDeviceOrDispatchRequests(t, browserRequests)
	firstUncertainBrowserRequest := len(fixture.recorder.snapshot())
	runForgeConsoleBrowserRunObservationE2EWithToken(
		t, fixture.server.URL, fixture.token, fixture.conversationID, evidence.runID,
		evidence.runObservedJSON, []byte(evidence.sessionBody), nil, evidence.uncertainReceiptJSON,
	)
	uncertainBrowserRequests := fixture.recorder.snapshot()[firstUncertainBrowserRequest:]
	assertForgeConsoleBrowserRunObservationRequests(t, uncertainBrowserRequests, fixture.conversationID, evidence.runID,
		true, evidence.uncertainReceiptJSON != nil)
	assertNoDeviceOrDispatchRequests(t, uncertainBrowserRequests)
}
