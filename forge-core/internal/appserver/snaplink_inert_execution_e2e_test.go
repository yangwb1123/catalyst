package appserver

import (
	"forgeos/forge-core/internal/authn"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"forgeos/forge-core/internal/runtimebridge"
	"forgeos/forge-core/internal/runtimebridge/intentmodel"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedInertExecutionToRustHubWhenConfigured(t *testing.T) {
	executable := os.Getenv("FORGE_RUNTIME_BIN")
	if executable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for Snaplink-authenticated Go HTTP to Rust Hub execution integration")
	}
	fixture := newSnaplinkInertExecutionFixture(t, executable)
	client, inert := fixture.server.Client(), fixture.server
	conversation := snaplinkCreateProjectConversation(t, client, inert.URL, fixture.tokenA, fixture.projectID)
	preview := snaplinkPreviewExecutionConsent(t, client, inert.URL, fixture.tokenA, conversation.ID, fixture.projectID, fixture.profile)
	fixture.assertTUIConsentRetry(t, conversation.ID, preview)
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		fixture.assertConsoleAPIConsentRetry(t, conversation.ID, preview)
		fixture.assertConsoleGateConsentRetry(t, conversation.ID, preview)
	}
	grant := fixture.grantConsentWithCLI(t, conversation.ID, preview)
	first := snaplinkSubmitPendingIntent(t, client, inert.URL, fixture.tokenB, conversation.ID, "snaplink-execution-submit", 1,
		"prompt sent from client B", fixture.projectID, fixture.profile)
	snaplinkAssertPendingIntentViews(t, client, inert.URL, fixture.tokenB, conversation.ID, first)
	firstCLIRequest := len(fixture.recorder.snapshot())
	freshCLIIntent := assertSnaplinkRustCLISharedSession(t, executable, inert.URL, fixture.issuer, fixture.tokenA, fixture.tokenB, conversation.ID)
	assertSnaplinkRustCLIRequestsHaveNoExecutionOrDeviceEffects(t, fixture.recorder.snapshot()[firstCLIRequest:], conversation.ID, first.Intent.IntentID, freshCLIIntent.Intent.IntentID)
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		fixture.runConsoleClients(t, conversation.ID, first.Intent.IntentID)
	}
	fixture.runTUIClients(t, conversation.ID, first)
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		runForgeConsoleBrowserE2EWithToken(
			t, inert.URL, fixture.tokenB, conversation.ID,
			"Prompt submitted from Snaplink Flutter Web", false,
		)
	}
	fixture.assertConsentRevocation(t, conversation.ID, grant.Grant.GrantID, first)
	assertSnaplinkInertProductionRoutesClosed(
		t, fixture.authenticator, fixture.bridge, fixture.tokenB, conversation.ID, grant.Grant.GrantID,
	)
}

type snaplinkInertExecutionFixture struct {
	executable, projectID, issuer, tokenA, tokenB string
	profile                                       intentmodel.ServerExecutionProfile
	authenticator                                 *authn.Authenticator
	bridge                                        *runtimebridge.Client
	recorder                                      *conversationHTTPRecorder
	consentFault                                  *executionConsentMutationFault
	deviceInventorySource                         *fixtureDeviceInventoryReadSource
	server                                        *httptest.Server
}

func snaplinkInertExecutionRuntime(t *testing.T, executable string) (*runtimebridge.Client, string) {
	t.Helper()
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	if err := os.Mkdir(runtimeState, 0o700); err != nil {
		t.Fatal(err)
	}
	initializeRuntimeHubForIntegration(t, executable, runtimeState)
	_, projectID, _ := seedRuntimeConversationScopes(t, executable, runtimeState)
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
	return bridge, projectID
}

func newSnaplinkInertExecutionFixture(t *testing.T, executable string) *snaplinkInertExecutionFixture {
	t.Helper()
	bridge, projectID := snaplinkInertExecutionRuntime(t, executable)
	profiles, profile := snaplinkExecutionProfile(t, projectID)
	issuer, ssoClient, tokenA, tokenB, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	authenticator := newSnaplinkE2EAuthenticator(t, issuer, ssoClient)
	recorder := &conversationHTTPRecorder{}
	consentFault := &executionConsentMutationFault{}
	inertRoutes := newConversationRoutesWithInertExecutionAPI(bridge, profiles)
	// The inventory route is mounted only in this test process. The production
	// route constructor remains unchanged and therefore still returns 404.
	deviceInventorySource := &fixtureDeviceInventoryReadSource{
		value: fixtureDeviceInventoryReadValueMultiple(placementowner.Owner{
			Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
		}),
	}
	testRoutes := http.NewServeMux()
	testRoutes.Handle(deviceInventoryReadCandidatePath, newDeviceInventoryReadCandidateRoutes(&deviceInventoryReadCandidateConfig{
		Enabled: true, Source: deviceInventorySource,
	}))
	testRoutes.Handle("/", inertRoutes)
	apiHandler := recorder.wrap(consentFault.wrap(authenticator.Handler(testRoutes)))
	inert := newSnaplinkInertExecutionServer(t, apiHandler)
	return &snaplinkInertExecutionFixture{
		executable: executable, projectID: projectID, issuer: issuer, tokenA: tokenA, tokenB: tokenB,
		profile: profile, authenticator: authenticator, bridge: bridge, recorder: recorder,
		consentFault:          consentFault,
		deviceInventorySource: deviceInventorySource, server: inert,
	}
}

func newSnaplinkInertExecutionServer(t *testing.T, apiHandler http.Handler) *httptest.Server {
	t.Helper()
	serverHandler := http.Handler(apiHandler)
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		webBuildDir := os.Getenv("FORGE_WEB_BUILD_DIR")
		if webBuildDir == "" {
			t.Fatal("FORGE_WEB_BUILD_DIR is required when FORGE_BROWSER_E2E=1")
		}
		serverHandler = serveForgeConsoleWebAssets(webBuildDir, apiHandler)
	}
	inert := httptest.NewServer(serverHandler)
	t.Cleanup(inert.Close)
	return inert
}

func (fixture *snaplinkInertExecutionFixture) runConsoleClients(t *testing.T, conversationID, intentID string) {
	t.Helper()
	inert, recorder, tokenB, issuer := fixture.server, fixture.recorder, fixture.tokenB, fixture.issuer
	firstConsoleRequest := len(recorder.snapshot())
	runForgeConsoleLiveAPITestWithToken(
		t, recorder, inert.URL, tokenB, conversationID, 4,
		"Prompt submitted by Snaplink Flutter API client",
		"Prompt submitted from Snaplink Flutter screen",
		"prompt sent from client B", 4, "snaplink-flutter-client-prompt",
		devicePlacementPreviewBody(issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant),
		intentID, true,
	)
	assertForgeConsoleAPIAndWidgetRequestsHaveNoExecutionOrDeviceEffects(
		t, recorder.snapshot()[firstConsoleRequest:], conversationID, intentID, true,
	)
	fixture.runPendingWidget(t, conversationID, intentID)
	fixture.runInventoryClient(t)
}

func (fixture *snaplinkInertExecutionFixture) runPendingWidget(t *testing.T, conversationID, intentID string) {
	t.Helper()
	inert, recorder, tokenB := fixture.server, fixture.recorder, fixture.tokenB
	firstPendingWidgetRequest := len(recorder.snapshot())
	runForgeConsolePendingIntentWidgetE2EWithToken(t, inert.URL, tokenB, conversationID, intentID)
	pendingWidgetRequests := recorder.snapshot()[firstPendingWidgetRequest:]
	var pendingMetadataReads []recordedConversationRequest
	var pendingTimelineReads []recordedConversationRequest
	for _, request := range pendingWidgetRequests {
		if request.method == http.MethodGet &&
			request.path == conversationCollectionPath+"/"+conversationID+"/run-intents" {
			pendingMetadataReads = append(pendingMetadataReads, request)
		}
		if request.method == http.MethodGet &&
			request.path == conversationCollectionPath+"/"+conversationID+"/run-intents/"+intentID+"/timeline" {
			pendingTimelineReads = append(pendingTimelineReads, request)
		}
	}
	if len(pendingMetadataReads) != 1 || pendingMetadataReads[0].query != "limit=25" {
		t.Fatalf("Flutter pending metadata widget requests=%#v; expected one bounded owner-scoped list GET", pendingWidgetRequests)
	}
	if len(pendingTimelineReads) != 1 || pendingTimelineReads[0].query != "after_sequence=0&limit=25" {
		t.Fatalf("Flutter pending metadata widget requests=%#v; expected one expanded payload-free timeline GET", pendingWidgetRequests)
	}
	for _, request := range pendingWidgetRequests {
		if request.method == http.MethodPost && strings.Contains(request.path, "/run-intents") {
			t.Fatalf("pending metadata widget performed a Run-intent write: %#v", request)
		}
	}
}

func (fixture *snaplinkInertExecutionFixture) runInventoryClient(t *testing.T) {
	t.Helper()
	inert, recorder, tokenB, issuer := fixture.server, fixture.recorder, fixture.tokenB, fixture.issuer
	deviceInventorySource := fixture.deviceInventorySource
	firstInventoryRequest := len(recorder.snapshot())
	runForgeConsoleDeviceInventoryCandidateE2EWithToken(t, inert.URL, tokenB, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
	inventoryRequests := recorder.snapshot()[firstInventoryRequest:]
	var deviceRequests []recordedConversationRequest
	for _, request := range inventoryRequests {
		if request.path == deviceInventoryReadCandidatePath {
			deviceRequests = append(deviceRequests, request)
		}
	}
	if len(deviceRequests) != 1 || deviceRequests[0] != (recordedConversationRequest{
		method: http.MethodGet, path: deviceInventoryReadCandidatePath,
	}) {
		t.Fatalf("Flutter inventory candidate requests=%#v; expected one owner-bound GET among Sessions reads", inventoryRequests)
	}
	// The Rust CLI has already exercised the same candidate before this
	// Flutter read. Keep the source count explicit so a hidden retry or
	// extra device request cannot pass unnoticed.
	if deviceInventorySource.calls != 2 || deviceInventorySource.owner != (sessionOwner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}) {
		t.Fatalf("Flutter inventory candidate source=%#v; expected one CLI and one Flutter verified-owner read", deviceInventorySource)
	}
}

func (fixture *snaplinkInertExecutionFixture) runTUIClients(t *testing.T, conversationID string, first intentmodel.PendingRunIntentSubmissionResult) {
	t.Helper()
	inert, recorder, executable, issuer, tokenB := fixture.server, fixture.recorder, fixture.executable, fixture.issuer, fixture.tokenB
	firstTUIRequest := len(recorder.snapshot())
	tuiAggregateVersion := first.Intent.AggregateVersion + 1
	tuiChangeCursor := uint64(3)
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		// Flutter submits one fresh pending intent and two ordinary Prompts
		// before the TUI starts. Each write advances the aggregate and change
		// feed, while the first fresh receipt remains owner-visible.
		tuiAggregateVersion += 3
		tuiChangeCursor += 3
	}
	assertSnaplinkRustTUISharedSession(t, executable, inert.URL, issuer, tokenB, conversationID, first.Intent.IntentID,
		tuiAggregateVersion, tuiChangeCursor)
	assertSnaplinkRustTUIRequestsHaveNoExecutionOrDeviceEffects(t, recorder.snapshot()[firstTUIRequest:], conversationID, first.Intent.IntentID)
	liveTUIRequest := len(recorder.snapshot())
	liveTUIIntent := assertSnaplinkRustTUILiveExternalPendingIntent(
		t, executable, inert.URL, tokenB, conversationID, tuiAggregateVersion+2,
		"pending intent observed by live Rust TUI", "snaplink-cli-live-tui",
	)
	liveTUIRequests := recorder.snapshot()[liveTUIRequest:]
	var liveTUIWrites []recordedConversationRequest
	for _, request := range liveTUIRequests {
		if request.method == http.MethodPost && request.path == conversationCollectionPath+"/"+conversationID+"/run-intents" {
			liveTUIWrites = append(liveTUIWrites, request)
		}
	}
	if len(liveTUIWrites) != 1 {
		t.Fatalf("live TUI convergence issued %d pending Run-intent writes; expected only the external CLI write: %#v", len(liveTUIWrites), liveTUIRequests)
	}
	snaplinkAssertFreshPendingIntentReadback(t, inert.Client(), inert.URL, tokenB, conversationID, first,
		map[string]uint64{"pending intent observed by live Rust TUI": liveTUIIntent.Intent.AggregateVersion})
}

func (fixture *snaplinkInertExecutionFixture) assertConsentRevocation(t *testing.T, conversationID, grantID string, first intentmodel.PendingRunIntentSubmissionResult) {
	t.Helper()
	client, inert, tokenB := fixture.server.Client(), fixture.server, fixture.tokenB
	fixture.revokeConsentWithCLI(t, grantID)
	afterRevoke := snaplinkConversationRequest(t, client, inert.URL, tokenB, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/run-intents", "snaplink-execution-after-revoke",
		`{"content":"new task after revoke","expected_version":2}`)
	if afterRevoke.StatusCode != http.StatusConflict {
		t.Fatalf("pending intent after consent revocation status=%d body=%q", afterRevoke.StatusCode, readConversationClientBody(t, afterRevoke))
	}
	replay := snaplinkConversationRequest(t, client, inert.URL, tokenB, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/run-intents", "snaplink-execution-submit",
		`{"content":"prompt sent from client B","expected_version":1}`)
	var replayResult intentmodel.PendingRunIntentSubmissionResult
	if replay.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, replay, &replayResult) ||
		!replayResult.Replayed || replayResult.Intent.IntentID != first.Intent.IntentID || replayResult.Prompt.ID != first.Prompt.ID {
		t.Fatalf("original pending intent replay after revoke status=%d result=%#v", replay.StatusCode, replayResult)
	}
}

func assertSnaplinkInertProductionRoutesClosed(
	t *testing.T,
	authenticator *authn.Authenticator,
	bridge *runtimebridge.Client,
	tokenB string,
	conversationID string,
	grantID string,
) {
	t.Helper()
	production := authenticator.Handler(newConversationRoutes(bridge))
	for _, requestCase := range []struct{ method, path string }{
		{http.MethodGet, conversationCollectionPath + "/" + conversationID + "/execution-consents"},
		{http.MethodPost, conversationCollectionPath + "/" + conversationID + "/execution-consents"},
		{http.MethodDelete, executionConsentCollectionPath + "/" + grantID},
		{http.MethodGet, conversationCollectionPath + "/" + conversationID + "/run-intents"},
		{http.MethodPost, conversationCollectionPath + "/" + conversationID + "/run-intents"},
	} {
		request, err := http.NewRequest(requestCase.method, "http://forge.test"+requestCase.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+tokenB)
		recorder := httptest.NewRecorder()
		production.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("production execution path %s %s status=%d body=%q",
				requestCase.method, requestCase.path, recorder.Code, recorder.Body.String())
		}
	}
}
