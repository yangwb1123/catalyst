package appserver

import (
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/deviceplacement"
	"forgeos/forge-core/internal/runtimebridge"
	intentmodel "forgeos/forge-core/internal/runtimebridge/intentmodel"
	model "forgeos/forge-core/internal/runtimebridge/model"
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

	profiles, profile := snaplinkExecutionProfile(t, projectID)
	issuer, ssoClient, tokenA, tokenB, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	authenticator, err := authn.New(authn.Config{
		Issuer: issuer, Audience: snaplinkForgeTestAudience,
		JWKSURL:          issuer + "/.well-known/jwks.json",
		ExpectedTenantID: snaplinkForgeTestTenant, ExpectedSubjectID: snaplinkForgeTestUser,
		JWKSHTTPClient: ssoClient, JWKSRefreshInterval: 24 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(authenticator.Close)

	recorder := &conversationHTTPRecorder{}
	inertRoutes := newConversationRoutesWithInertExecutionAPI(bridge, profiles)
	// The inventory route is mounted only in this test process. The production
	// route constructor remains unchanged and therefore still returns 404.
	deviceInventorySource := &fixtureDeviceInventoryReadSource{
		value: fixtureDeviceInventoryReadValueMultiple(deviceplacement.Owner{
			Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
		}),
	}
	testRoutes := http.NewServeMux()
	testRoutes.Handle(deviceInventoryReadCandidatePath, newDeviceInventoryReadCandidateRoutes(&deviceInventoryReadCandidateConfig{
		Enabled: true, Source: deviceInventorySource,
	}))
	testRoutes.Handle("/", inertRoutes)
	apiHandler := recorder.wrap(authenticator.Handler(testRoutes))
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
	client := inert.Client()

	conversation := snaplinkCreateProjectConversation(t, client, inert.URL, tokenA, projectID)
	preview := snaplinkPreviewExecutionConsent(t, client, inert.URL, tokenA, conversation.ID, projectID, profile)
	grant := snaplinkGrantExecutionConsent(t, client, inert.URL, tokenA, conversation.ID, preview)
	first := snaplinkSubmitPendingIntent(t, client, inert.URL, tokenB, conversation.ID, "snaplink-execution-submit", 1,
		"prompt sent from client B", projectID, profile)
	snaplinkAssertPendingIntentViews(t, client, inert.URL, tokenB, conversation.ID, first)
	firstCLIRequest := len(recorder.snapshot())
	freshCLIIntent := assertSnaplinkRustCLISharedSession(t, executable, inert.URL, issuer, tokenA, tokenB, conversation.ID)
	assertSnaplinkRustCLIRequestsHaveNoExecutionOrDeviceEffects(t, recorder.snapshot()[firstCLIRequest:], conversation.ID, first.Intent.IntentID, freshCLIIntent.Intent.IntentID)
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		firstConsoleRequest := len(recorder.snapshot())
		runForgeConsoleLiveAPITestWithToken(
			t, recorder, inert.URL, tokenB, conversation.ID, 4,
			"Prompt submitted by Snaplink Flutter API client",
			"Prompt submitted from Snaplink Flutter screen",
			"prompt sent from client B", 4, "snaplink-flutter-client-prompt",
			devicePlacementPreviewBody(issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant),
			first.Intent.IntentID, true,
		)
		assertForgeConsoleAPIAndWidgetRequestsHaveNoExecutionOrDeviceEffects(
			t, recorder.snapshot()[firstConsoleRequest:], conversation.ID, first.Intent.IntentID, true,
		)
		firstPendingWidgetRequest := len(recorder.snapshot())
		runForgeConsolePendingIntentWidgetE2EWithToken(
			t, inert.URL, tokenB, conversation.ID, first.Intent.IntentID,
		)
		pendingWidgetRequests := recorder.snapshot()[firstPendingWidgetRequest:]
		var pendingMetadataReads []recordedConversationRequest
		var pendingTimelineReads []recordedConversationRequest
		for _, request := range pendingWidgetRequests {
			if request.method == http.MethodGet &&
				request.path == conversationCollectionPath+"/"+conversation.ID+"/run-intents" {
				pendingMetadataReads = append(pendingMetadataReads, request)
			}
			if request.method == http.MethodGet &&
				request.path == conversationCollectionPath+"/"+conversation.ID+"/run-intents/"+first.Intent.IntentID+"/timeline" {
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
			if request.method == http.MethodPost &&
				strings.Contains(request.path, "/run-intents") {
				t.Fatalf("pending metadata widget performed a Run-intent write: %#v", request)
			}
		}
		firstInventoryRequest := len(recorder.snapshot())
		runForgeConsoleDeviceInventoryCandidateE2EWithToken(
			t, inert.URL, tokenB, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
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
		if deviceInventorySource.calls != 2 || deviceInventorySource.owner != (model.Owner{
			Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
		}) {
			t.Fatalf("Flutter inventory candidate source=%#v; expected one CLI and one Flutter verified-owner read", deviceInventorySource)
		}
	}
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
	assertSnaplinkRustTUISharedSession(
		t, executable, inert.URL, issuer, tokenB, conversation.ID, first.Intent.IntentID,
		tuiAggregateVersion, tuiChangeCursor,
	)
	assertSnaplinkRustTUIRequestsHaveNoExecutionOrDeviceEffects(t, recorder.snapshot()[firstTUIRequest:], conversation.ID, first.Intent.IntentID)
	liveTUIRequest := len(recorder.snapshot())
	liveTUIIntent := assertSnaplinkRustTUILiveExternalPendingIntent(
		t, executable, inert.URL, tokenB, conversation.ID, tuiAggregateVersion+2,
		"pending intent observed by live Rust TUI", "snaplink-cli-live-tui",
	)
	liveTUIRequests := recorder.snapshot()[liveTUIRequest:]
	var liveTUIWrites []recordedConversationRequest
	for _, request := range liveTUIRequests {
		if request.method == http.MethodPost &&
			request.path == conversationCollectionPath+"/"+conversation.ID+"/run-intents" {
			liveTUIWrites = append(liveTUIWrites, request)
		}
	}
	if len(liveTUIWrites) != 1 {
		t.Fatalf("live TUI convergence issued %d pending Run-intent writes; expected only the external CLI write: %#v", len(liveTUIWrites), liveTUIRequests)
	}
	snaplinkAssertFreshPendingIntentReadback(
		t, client, inert.URL, tokenB, conversation.ID, first,
		map[string]uint64{"pending intent observed by live Rust TUI": liveTUIIntent.Intent.AggregateVersion},
	)
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		runForgeConsoleBrowserE2EWithToken(
			t, inert.URL, tokenB, conversation.ID,
			"Prompt submitted from Snaplink Flutter Web",
			false,
		)
	}

	revocation := snaplinkConversationRequest(t, client, inert.URL, tokenA, http.MethodDelete,
		executionConsentCollectionPath+"/"+grant.Grant.GrantID, "snaplink-execution-revoke", "")
	if revocation.StatusCode != http.StatusOK {
		t.Fatalf("Snaplink consent revoke status=%d body=%q", revocation.StatusCode, readConversationClientBody(t, revocation))
	}

	afterRevoke := snaplinkConversationRequest(t, client, inert.URL, tokenB, http.MethodPost,
		conversationCollectionPath+"/"+conversation.ID+"/run-intents", "snaplink-execution-after-revoke",
		`{"content":"new task after revoke","expected_version":2}`)
	if afterRevoke.StatusCode != http.StatusConflict {
		t.Fatalf("pending intent after consent revocation status=%d body=%q", afterRevoke.StatusCode, readConversationClientBody(t, afterRevoke))
	}

	replay := snaplinkConversationRequest(t, client, inert.URL, tokenB, http.MethodPost,
		conversationCollectionPath+"/"+conversation.ID+"/run-intents", "snaplink-execution-submit",
		`{"content":"prompt sent from client B","expected_version":1}`)
	var replayResult intentmodel.PendingRunIntentSubmissionResult
	if replay.StatusCode != http.StatusOK || !decodeSnaplinkResponse(t, replay, &replayResult) ||
		!replayResult.Replayed || replayResult.Intent.IntentID != first.Intent.IntentID ||
		replayResult.Prompt.ID != first.Prompt.ID {
		t.Fatalf("original pending intent replay after revoke status=%d result=%#v", replay.StatusCode, replayResult)
	}

	production := authenticator.Handler(newConversationRoutes(bridge))
	for _, path := range []string{
		conversationCollectionPath + "/" + conversation.ID + "/execution-consents",
		conversationCollectionPath + "/" + conversation.ID + "/run-intents",
	} {
		request, err := http.NewRequest(http.MethodGet, "http://forge.test"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+tokenB)
		recorder := httptest.NewRecorder()
		production.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("production execution path %s status=%d body=%q", path, recorder.Code, recorder.Body.String())
		}
	}
}
