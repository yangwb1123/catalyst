package appserver

import (
	"encoding/json"
	"forgeos/forge-core/internal/auditprojection"
	"forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/runtimebridge"
	runtimebridgemodel "forgeos/forge-core/internal/runtimebridge/model"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedRunObservationToRustHubWhenConfigured(t *testing.T) {
	executable := os.Getenv("FORGE_RUNTIME_BIN")
	if executable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for Snaplink-authenticated Run observation integration")
	}
	fixture := newSnaplinkRunObservationFixture(t, executable)
	placementBody := multiInstanceDevicePlacementPreviewBody(t, fixture.issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
	firstCLIRequest := len(fixture.recorder.snapshot())
	summary := fixture.readRunPage(t)
	runObservedJSON := fixture.assertRunObserved(t, summary)
	sessionBody, inputPath, sessionOutput := fixture.assertSessionObservation(t, summary.RunID)
	placementInput := fixture.assertPlacementObservation(t, placementBody)
	placement := snaplinkRunPlacementObservation(t, placementInput, sessionBody, fixture.conversationID, summary.RunID)
	runIntentJSON := snaplinkRunIntentObservationJSON(t, placementInput.Owner, fixture.conversationID, fixture.promptID, summary, placement)
	runner := snaplinkRunnerExecutionObservation(t, placementInput.Owner, fixture.conversationID, fixture.promptID, summary)
	receiptJSON := runner.marshalReceipt(t, placementInput.Owner, fixture.conversationID, fixture.promptID, summary.RunID,
		placementrunner.RunnerTerminalDisposition{Kind: "completed", ReceiptSHA256: strings.Repeat("a", 64)},
		"encode session Runner receipt observation for Flutter: %v")
	fixture.assertRunTimeline(t, summary.RunID)
	fixture.assertCLIRequests(t, fixture.recorder.snapshot()[firstCLIRequest:], summary.RunID)
	uncertainReceiptJSON := fixture.assertReceiptPreviews(t, placementInput.Owner, summary.RunID, runner, receiptJSON)
	evidence := snaplinkRunObservationEvidence{
		runID: summary.RunID, runObservedJSON: runObservedJSON, sessionBody: sessionBody,
		sessionOutput: json.RawMessage(sessionOutput), runIntentJSON: runIntentJSON,
		runnerExecutionJSON: runner.json, receiptJSON: receiptJSON, uncertainReceiptJSON: uncertainReceiptJSON,
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		fixture.runConsoleObservationAPIs(t, evidence)
		fixture.runConsoleObservationWidgets(t, evidence)
	}
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		fixture.runBrowserObservationClients(t, evidence)
	}
	firstTUIRequest := len(fixture.recorder.snapshot())
	runObservationTUI(t, executable, fixture.server.URL, fixture.token, fixture.conversationID, summary.RunID, inputPath)
	fixture.assertTUIRequests(t, fixture.recorder.snapshot()[firstTUIRequest:], summary.RunID)
	firstTUIResumeRequest := len(fixture.recorder.snapshot())
	runRunTimelineResumeTUI(t, executable, fixture.server.URL, fixture.issuer, snaplinkForgeTestUser,
		snaplinkForgeTestTenant, fixture.token, fixture.conversationID, summary.RunID)
	assertRunTimelineResumeTUIRequests(t, fixture.recorder.snapshot()[firstTUIResumeRequest:], fixture.conversationID, summary.RunID)
}

type snaplinkRunObservationFixture struct {
	executable, issuer, token, conversationID, promptID string
	server                                              *httptest.Server
	recorder                                            *conversationHTTPRecorder
}

type snaplinkRunObservationEvidence struct {
	runID, sessionBody                                                 string
	runObservedJSON, sessionOutput, runIntentJSON, runnerExecutionJSON json.RawMessage
	receiptJSON, uncertainReceiptJSON                                  []byte
}

func snaplinkRunObservationRuntime(t *testing.T, executable string) (*runtimebridge.Client, string, string, string) {
	t.Helper()
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	if err := os.Mkdir(runtimeState, 0o700); err != nil {
		t.Fatal(err)
	}
	initializeRuntimeHubForIntegration(t, executable, runtimeState)
	projectPath, projectID, _ := seedRuntimeConversationScopes(t, executable, runtimeState)
	if err := os.WriteFile(filepath.Join(projectPath, "README.md"), []byte("deterministic Run observation fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	appState := filepath.Join(t.TempDir(), "app-server-state")
	if err := os.Mkdir(appState, 0o700); err != nil {
		t.Fatal(err)
	}
	bridge, err := runtimebridge.New(runtimebridge.Config{
		Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	return bridge, runtimeState, projectPath, projectID
}

func newSnaplinkRunObservationFixture(t *testing.T, executable string) *snaplinkRunObservationFixture {
	t.Helper()
	bridge, runtimeState, projectPath, projectID := snaplinkRunObservationRuntime(t, executable)
	issuer, ssoClient, tokenA, _, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	authenticator := newSnaplinkE2EAuthenticator(t, issuer, ssoClient)
	recorder := &conversationHTTPRecorder{}
	api := recorder.wrap(authenticator.Handler(newAuthenticatedSessionRoutesWithObservationCandidates(bridge, nil)))
	serverHandler := http.Handler(api)
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		webBuildDir := os.Getenv("FORGE_WEB_BUILD_DIR")
		if webBuildDir == "" {
			t.Fatal("FORGE_WEB_BUILD_DIR is required when FORGE_BROWSER_E2E=1")
		}
		serverHandler = serveForgeConsoleWebAssets(webBuildDir, api)
	}
	server := httptest.NewServer(serverHandler)
	t.Cleanup(server.Close)
	client := server.Client()
	conversation := snaplinkCreateProjectConversation(t, client, server.URL, tokenA, projectID)
	promptID := appendSnaplinkRunObservationPrompt(t, client, server.URL, tokenA, conversation.ID)
	seedSnaplinkDeterministicRun(t, executable, runtimeState, projectPath, conversation.ID, promptID)
	return &snaplinkRunObservationFixture{
		executable: executable, issuer: issuer, token: tokenA, conversationID: conversation.ID,
		promptID: promptID, server: server, recorder: recorder,
	}
}

func (fixture *snaplinkRunObservationFixture) readRunPage(t *testing.T) runmodel.OwnedRunSummary {
	t.Helper()
	conversationID := fixture.conversationID
	output, stderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL, fixture.token, t.TempDir(),
		"--json", "remote", "runs", "list", conversationID, "--limit", "25")
	if err != nil {
		t.Fatalf("authenticated CLI Run list failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var page runmodel.OwnedRunPage
	if err := json.Unmarshal([]byte(output), &page); err != nil || page.ConversationID != conversationID ||
		len(page.Runs) != 1 || page.HasMore || page.Runs[0].PromptID != fixture.promptID ||
		page.Runs[0].RunID == "" || page.Runs[0].LatestSequence == 0 || page.Runs[0].Status != "completed" {
		t.Fatalf("authenticated CLI Run page=%#v stdout=%q decode=%v", page, output, err)
	}
	return page.Runs[0]
}

func (fixture *snaplinkRunObservationFixture) assertRunObserved(t *testing.T, summary runmodel.OwnedRunSummary) json.RawMessage {
	t.Helper()
	runObserved, err := auditprojection.ProjectRunObserved(
		runtimebridgemodel.Owner{Issuer: fixture.issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		fixture.conversationID, summary,
	)
	if err != nil {
		t.Fatalf("project populated Run metadata for Flutter: %v", err)
	}
	runObservedPath := conversationCollectionPath + "/" + fixture.conversationID + "/runs/" + summary.RunID + "/observation"
	runObservedResponse := snaplinkConversationRequest(t, fixture.server.Client(), fixture.server.URL, fixture.token,
		http.MethodGet, runObservedPath, "", "")
	if runObservedResponse.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(runObservedResponse.Body)
		_ = runObservedResponse.Body.Close()
		t.Fatalf("authenticated Run observation status=%d body=%q", runObservedResponse.StatusCode, body)
	}
	var transportedRunObserved auditprojection.RunObserved
	if !decodeSnaplinkResponse(t, runObservedResponse, &transportedRunObserved) || transportedRunObserved != runObserved {
		t.Fatalf("transported Run observation=%#v want=%#v", transportedRunObserved, runObserved)
	}
	cliObservedOutput, cliObservedStderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL, fixture.token, t.TempDir(),
		"--json", "remote", "runs", "observed", fixture.conversationID, summary.RunID)
	if err != nil {
		t.Fatalf("authenticated CLI Run observation failed: stderr=%q stdout=%q err=%v", cliObservedStderr, cliObservedOutput, err)
	}
	var cliObserved auditprojection.RunObserved
	if err := json.Unmarshal([]byte(cliObservedOutput), &cliObserved); err != nil || cliObserved != runObserved {
		t.Fatalf("authenticated CLI Run observation=%#v want=%#v stdout=%q decode=%v", cliObserved, runObserved, cliObservedOutput, err)
	}
	runObservedJSON, err := json.Marshal(runObserved)
	if err != nil {
		t.Fatalf("encode populated Run metadata for Flutter: %v", err)
	}
	return runObservedJSON
}

func (fixture *snaplinkRunObservationFixture) assertSessionObservation(t *testing.T, runID string) (string, string, string) {
	t.Helper()
	sessionObservationBody := multiInstanceSessionDeviceObservationPreviewBody(
		t, fixture.issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant, fixture.conversationID, runID,
	)
	sessionObservationInputPath := filepath.Join(t.TempDir(), "session-device-observation-request.json")
	if err := os.WriteFile(sessionObservationInputPath, []byte(sessionObservationBody), 0o600); err != nil {
		t.Fatal(err)
	}
	sessionObservationOutput, sessionObservationStderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL, fixture.token, t.TempDir(),
		"--json", "remote", "session-observation", "preview", "--input", sessionObservationInputPath)
	if err != nil {
		t.Fatalf("authenticated CLI session observation failed: stderr=%q stdout=%q err=%v", sessionObservationStderr, sessionObservationOutput, err)
	}
	sessionObservation, err := placementsession.DecodeSessionDeviceObservation(strings.NewReader(sessionObservationOutput))
	if err != nil || sessionObservation.Owner != (placementowner.Owner{Issuer: fixture.issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}) ||
		sessionObservation.ConversationID != fixture.conversationID || sessionObservation.RunID != runID ||
		sessionObservation.SelectedDeviceID != nil || sessionObservation.SelectedInstanceID != nil ||
		sessionObservation.Authority != (placementsession.SessionPlacementAuthority{}) ||
		len(sessionObservation.Inventory.Devices) != 9 || len(sessionObservation.PlacementObservation.Decisions) != 9 ||
		sessionObservation.ResourceSummary.DeviceCount != 9 || sessionObservation.ResourceSummary.RunnerInstanceCount != 9 ||
		sessionObservation.ResourceSummary.AvailableCPUCores != 66 || sessionObservation.ResourceSummary.AvailableMemoryBytes != 135168 ||
		sessionObservation.ResourceSummary.AvailableStorageBytes != 67584 || sessionObservation.ResourceSummary.EligibleDeviceCount != 2 ||
		sessionObservation.ResourceSummary.EligibleInstanceCount != 2 {
		t.Fatalf("authenticated CLI session observation=%#v stdout=%q decode=%v", sessionObservation, sessionObservationOutput, err)
	}
	return sessionObservationBody, sessionObservationInputPath, sessionObservationOutput
}

func (fixture *snaplinkRunObservationFixture) assertPlacementObservation(t *testing.T, placementBody string) deviceplacement.Request {
	t.Helper()
	// Bind the same authenticated owner, Conversation, and observed Run to a
	// caller-supplied P3a declaration without selecting or authorizing a device.
	firstPlacementRequest := len(fixture.recorder.snapshot())
	placementResponse := snaplinkConversationRequest(t, fixture.server.Client(), fixture.server.URL, fixture.token, http.MethodPost,
		devicePlacementPreviewPath, "", placementBody)
	var placementResult deviceplacement.Result
	if placementResponse.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, placementResponse, &placementResult) ||
		placementResult.SchemaVersion != deviceplacement.ResultSchemaVersion || placementResult.EvaluationMode != deviceplacement.EvaluationMode ||
		placementResult.Owner != (placementowner.Owner{Issuer: fixture.issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}) ||
		!placementResult.OwnerDeclarationUnverified || !placementResult.DeviceAttributesUnverified ||
		placementResult.ExecutionAuthorized || placementResult.ReservationCreated || placementResult.DispatchPerformed ||
		len(placementResult.DeviceResults) != 9 || placementResult.DeviceResults[0].DeviceID != "candidate-a" {
		t.Fatalf("authenticated placement observation status=%d result=%#v", placementResponse.StatusCode, placementResult)
	}
	placementRequests := fixture.recorder.snapshot()[firstPlacementRequest:]
	wantPlacement := []recordedConversationRequest{{method: http.MethodPost, path: devicePlacementPreviewPath}}
	if len(placementRequests) != len(wantPlacement) || placementRequests[0] != wantPlacement[0] {
		t.Fatalf("placement observation requests=%#v want=%#v", placementRequests, wantPlacement)
	}
	var placementInput deviceplacement.Request
	if err := json.Unmarshal([]byte(placementBody), &placementInput); err != nil {
		t.Fatalf("decode placement observation input: %v", err)
	}
	return placementInput
}

func (fixture *snaplinkRunObservationFixture) assertRunTimeline(t *testing.T, runID string) {
	t.Helper()
	timelineOutput, timelineStderr, err := runForgeRuntimeCLI(t, fixture.executable, fixture.server.URL, fixture.token, t.TempDir(),
		"--json", "remote", "runs", "timeline", fixture.conversationID, runID)
	if err != nil {
		t.Fatalf("authenticated CLI Run timeline failed: stderr=%q stdout=%q err=%v", timelineStderr, timelineOutput, err)
	}
	var timeline runmodel.OwnedRunTimelinePage
	if err := json.Unmarshal([]byte(timelineOutput), &timeline); err != nil ||
		timeline.ConversationID != fixture.conversationID || timeline.RunID != runID || timeline.AfterSequence != 0 ||
		len(timeline.Events) < 2 || timeline.Events[0].Sequence != 1 || timeline.Events[0].Type != "run_started" ||
		timeline.Events[len(timeline.Events)-1].Type != "run_finished" || timeline.HasMore {
		t.Fatalf("authenticated CLI Run timeline=%#v stdout=%q decode=%v", timeline, timelineOutput, err)
	}
	if strings.Contains(timelineOutput, "deterministic Run observation fixture") ||
		strings.Contains(timelineOutput, "content") || strings.Contains(timelineOutput, "output") {
		t.Fatalf("Run timeline leaked payload fields: %q", timelineOutput)
	}
}

func (fixture *snaplinkRunObservationFixture) assertReceiptPreviews(t *testing.T, owner placementowner.Owner, runID string, runner snaplinkRunnerObservationFixture, receiptJSON []byte) []byte {
	t.Helper()
	sessionRunnerReceiptPath := conversationCollectionPath + "/" + fixture.conversationID + "/runs/" + runID + "/runner-receipt-observation/preview"
	runSessionRunnerReceiptPreviewE2E(t, fixture.executable, fixture.server.URL, fixture.token, fixture.conversationID, fixture.promptID, runID,
		owner, runner.command.CommandID, runner.commandSHA256, receiptJSON,
		fixture.recorder, sessionRunnerReceiptPath, "completed", false)
	uncertainReceiptJSON := runner.marshalReceipt(t, owner, fixture.conversationID, fixture.promptID, runID,
		placementrunner.RunnerTerminalDisposition{Kind: "uncertain", Reason: "transport ended after effect boundary"},
		"encode uncertain session Runner receipt observation: %v")
	runSessionRunnerReceiptPreviewE2E(t, fixture.executable, fixture.server.URL, fixture.token, fixture.conversationID, fixture.promptID, runID,
		owner, runner.command.CommandID, runner.commandSHA256, uncertainReceiptJSON,
		fixture.recorder, sessionRunnerReceiptPath, "uncertain", true)
	return uncertainReceiptJSON
}
