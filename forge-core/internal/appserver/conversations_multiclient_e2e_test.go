package appserver

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"forgeos/forge-core/internal/runtimebridge"
	model "forgeos/forge-core/internal/runtimebridge/model"
	runmodel "forgeos/forge-core/internal/runtimebridge/runmodel"
)

func TestIndependentClientsShareOwnedConversationAndPrompts(t *testing.T) {
	executable, bridge := newIndependentClientsRuntimeBridge(t)
	identity, authenticator := newMultiPrincipalConversationTestIdentity(t)
	nativeConversationID := ""
	nativeObservationSource := &nativeMobileClientInstanceObservationSource{
		conversationID: &nativeConversationID,
	}
	nativeSchedulerBackend := &fakeConversationBackend{}
	baseSessions := newAuthenticatedSessionRoutesWithObservationCandidates(bridge, nil)
	sessions := authenticator.Handler(newNativeMobileClientInstanceObservationRoutes(
		baseSessions, nativeObservationSource, nativeSchedulerBackend,
	))
	recorder := &conversationHTTPRecorder{}
	server := newIndependentClientsTestServer(t, sessions, recorder)
	assertIndependentConversationClients(
		t, executable, bridge, identity, server.URL, recorder, &nativeConversationID, nativeSchedulerBackend,
	)
}

func newIndependentClientsRuntimeBridge(t *testing.T) (string, *runtimebridge.Client) {
	t.Helper()
	configuredExecutable := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredExecutable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for two-client HTTP to Rust Hub integration")
	}
	executable, err := exec.LookPath(configuredExecutable)
	if err != nil {
		t.Fatalf("FORGE_RUNTIME_BIN must name a built forge-runtime executable available to the test: %v", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatalf("resolve forge-runtime executable path: %v", err)
	}
	runtimeState := filepath.Join(t.TempDir(), "runtime-state")
	if err := os.Mkdir(runtimeState, 0o700); err != nil {
		t.Fatal(err)
	}
	initializeRuntimeHubForIntegration(t, executable, runtimeState)
	appState := filepath.Join(t.TempDir(), "app-server-state")
	if err := os.Mkdir(appState, 0o700); err != nil {
		t.Fatal(err)
	}
	bridge, err := runtimebridge.New(runtimebridge.Config{
		Executable: executable, AppServerStateDir: appState, RuntimeStateDir: runtimeState,
	})
	if err != nil {
		t.Fatal(err)
	}
	return executable, bridge
}

func newIndependentClientsTestServer(
	t *testing.T, sessions http.Handler, recorder *conversationHTTPRecorder,
) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	routes, err := newRoutesWithSessions(
		BuildInfo{Version: "test", Commit: "test"},
		server.Listener.Addr().String(), maxInFlightRequests, sessions,
	)
	if err != nil {
		server.Close()
		t.Fatal(err)
	}
	server.Config.Handler = recorder.wrap(routes)
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		webBuildDir := os.Getenv("FORGE_WEB_BUILD_DIR")
		if webBuildDir == "" {
			server.Close()
			t.Fatal("FORGE_WEB_BUILD_DIR is required when FORGE_BROWSER_E2E=1")
		}
		server.Config.Handler = serveForgeConsoleWebAssets(webBuildDir, recorder.wrap(routes))
	}
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func assertIndependentConversationClients(
	t *testing.T, executable string, bridge *runtimebridge.Client, identity *conversationTestIdentity,
	apiURL string, recorder *conversationHTTPRecorder,
	nativeConversationID *string, nativeSchedulerBackend *fakeConversationBackend,
) {
	t.Helper()
	created, clientA, tokenA := createConversationForIndependentClients(
		t, apiURL, identity, nativeConversationID, nativeSchedulerBackend,
	)
	promptPath := conversationCollectionPath + "/" + created.ID + "/prompts"
	cliChangesAfter := assertOptionalConsolePromptReplay(
		t, executable, apiURL, identity, recorder, clientA, tokenA, promptPath, created.ID,
	)
	firstCLIRequest := len(recorder.snapshot())
	cliConversation := assertForgeRuntimeCLIClientsShareOwnedConversationAndPrompts(t, executable, apiURL, identity, cliChangesAfter)
	assertForgeRuntimeCLIRequestsHaveNoExecutionOrDeviceEffects(
		t, recorder.snapshot()[firstCLIRequest:], cliChangesAfter,
	)
	assertOptionalSharedSessionInteractiveClients(
		t, executable, apiURL, identity, recorder, clientA, tokenA, promptPath, created.ID,
	)
	assertNoPendingRunIntentAfterPrompt(t, bridge, identity, cliConversation.ID)
	assertNoPendingRunIntentAfterPrompt(t, bridge, identity, created.ID)
	assertOptionalNativeSharedSessionClients(t, apiURL, bridge, identity, recorder, created.ID)
	assertForgeRuntimeCLIListsOwnedConversationsAcrossPages(
		t, executable, apiURL, identity, bridge, recorder,
	)
}

func createConversationForIndependentClients(
	t *testing.T, apiURL string, identity *conversationTestIdentity,
	nativeConversationID *string, nativeSchedulerBackend *fakeConversationBackend,
) (model.Conversation, *http.Client, string) {
	t.Helper()
	clientA := &http.Client{Timeout: 20 * time.Second}
	clientB := &http.Client{Timeout: 20 * time.Second}
	tokenA := tokenForIndependentClient(identity, "forge:conversations:read forge:conversations:write", "client-a")
	tokenB := tokenForIndependentClient(identity, "forge:conversations:read forge:conversations:write", "client-b")
	if tokenA == tokenB {
		t.Fatal("independent clients must use distinct access tokens")
	}
	created := createSharedConversationAsClientA(t, clientA, apiURL, tokenA)
	*nativeConversationID = created.ID
	nativeSchedulerBackend.runPage = runmodel.OwnedRunPage{
		ConversationID: created.ID,
		Runs: []runmodel.OwnedRunSummary{{
			RunID: "native-scheduler-run", PromptID: "native-scheduler-prompt",
			CreatedAtMS: 1, LatestSequence: 1, Status: "completed",
		}},
	}
	assertConversationVisibleToClientB(t, clientB, apiURL, tokenB, created)
	promptPath := conversationCollectionPath + "/" + created.ID + "/prompts"
	appendPromptAsClientB(t, clientB, apiURL, tokenB, promptPath)
	assertPromptVisibleToClientA(t, clientA, apiURL, tokenA, promptPath, created.ID)
	return created, clientA, tokenA
}

func assertOptionalConsolePromptReplay(
	t *testing.T, executable, apiURL string, identity *conversationTestIdentity,
	recorder *conversationHTTPRecorder, clientA *http.Client, tokenA, promptPath, conversationID string,
) uint64 {
	t.Helper()
	cliChangesAfter := uint64(2)
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		firstConsoleRequest := len(recorder.snapshot())
		runForgeConsoleLiveAPITest(t, recorder, apiURL, identity, conversationID)
		consoleRequests := recorder.snapshot()[firstConsoleRequest:]
		assertForgeConsoleAPIAndWidgetRequestsHaveNoExecutionOrDeviceEffects(t, consoleRequests, conversationID, "", false)
		firstReplayRequest := len(recorder.snapshot())
		assertForgeRuntimeCLIReplaysConsolePrompt(t, executable, apiURL, identity, conversationID)
		replayRequests := recorder.snapshot()[firstReplayRequest:]
		assertForgeRuntimeCLIReplayRequestsArePromptOnly(t, replayRequests, conversationID)
		assertForgeConsolePromptVisibleToGoClient(t, clientA, apiURL, tokenA, promptPath, conversationID)
		cliChangesAfter = 4
	}
	return cliChangesAfter
}

func assertOptionalSharedSessionInteractiveClients(
	t *testing.T, executable, apiURL string, identity *conversationTestIdentity,
	recorder *conversationHTTPRecorder, clientA *http.Client, tokenA, promptPath, conversationID string,
) {
	t.Helper()
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		firstTUIRequest := len(recorder.snapshot())
		runForgeRuntimeTUI(t, executable, apiURL, tokenForIndependentClient(
			identity, "forge:conversations:read forge:conversations:write", "tui-client",
		), conversationID)
		tuiRequests := recorder.snapshot()[firstTUIRequest:]
		assertForgeRuntimeTUIRequestsHaveNoExecutionOrDeviceEffects(t, tuiRequests, conversationID)
		assertForgeTUIWriteVisibleToGoClient(t, clientA, apiURL, tokenA, promptPath, conversationID)
	}
	if os.Getenv("FORGE_BROWSER_E2E") == "1" {
		firstBrowserRequest := len(recorder.snapshot())
		runForgeConsoleBrowserE2E(t, apiURL, identity, conversationID)
		browserRequests := recorder.snapshot()[firstBrowserRequest:]
		assertForgeConsoleBrowserRequestsHaveNoExecutionOrDeviceEffects(t, browserRequests, conversationID)
		assertForgeConsoleBrowserChangeCursorResumes(t, browserRequests)
		assertForgeBrowserWriteVisibleToGoClient(t, clientA, apiURL, tokenA, promptPath, conversationID)
	}
}

type nativeSharedSessionClient struct {
	platform       string
	clientID       string
	prompt         string
	idempotencyKey string
}

func assertOptionalNativeSharedSessionClients(
	t *testing.T, apiURL string, bridge *runtimebridge.Client, identity *conversationTestIdentity,
	recorder *conversationHTTPRecorder, conversationID string,
) {
	t.Helper()
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" &&
		os.Getenv("FORGE_MOBILE_SHARED_SESSION_E2E") != "0" {
		// Run the host-side native lifecycle after the shared-client assertions
		// have completed. It uses the current owner aggregate as its CAS base,
		// then proves a cold-start replay without changing those earlier client
		// request-count contracts.
		for _, native := range []nativeSharedSessionClient{
			{
				platform:       "android-host",
				clientID:       "android-host-native-client",
				prompt:         "Prompt submitted by Android host-side native lifecycle",
				idempotencyKey: "host-native-android-lifecycle-prompt",
			},
			{
				platform:       "ios-host",
				clientID:       "ios-host-native-client",
				prompt:         "Prompt submitted by iOS host-side native lifecycle",
				idempotencyKey: "host-native-ios-lifecycle-prompt",
			},
		} {
			assertNativeSharedSessionClient(t, apiURL, bridge, identity, recorder, conversationID, native)
		}
	}
}

func nativeSharedSessionAccessTokens(identity *conversationTestIdentity, clientID string) (string, string) {
	nativeToken := tokenForPrincipalWithTTL(
		identity, "account-42",
		"forge:conversations:read forge:conversations:write forge:devices:read "+schedulerSelectionPreviewScope,
		clientID, 15*time.Minute,
	)
	rotatedNativeToken := tokenForPrincipalWithTTL(
		identity, "account-42",
		"forge:conversations:read forge:conversations:write forge:devices:read "+schedulerSelectionPreviewScope,
		clientID+"-rotated", 15*time.Minute,
	)
	return nativeToken, rotatedNativeToken
}

func assertNativeSharedSessionClient(
	t *testing.T, apiURL string, bridge *runtimebridge.Client, identity *conversationTestIdentity,
	recorder *conversationHTTPRecorder, conversationID string, native nativeSharedSessionClient,
) {
	t.Helper()
	nativeToken, rotatedNativeToken := nativeSharedSessionAccessTokens(identity, native.clientID)
	nativeClient := &http.Client{Timeout: 20 * time.Second}
	nativeVersion := readOwnedConversationAggregateVersion(
		t, nativeClient, apiURL, nativeToken, conversationID,
	)
	nativeAfterCursor := readOwnedConversationCursor(
		t, nativeClient, apiURL, nativeToken,
	)
	sessionViewJSON := readNativeClientInstanceViewJSON(
		t, nativeClient, apiURL, nativeToken,
		clientInstanceSessionViewCandidatePath,
	)
	resourceViewJSON := readNativeClientInstanceViewJSON(
		t, nativeClient, apiURL, nativeToken,
		clientInstanceResourceViewCandidatePath,
	)
	inventoryV2JSON := nativeMobileInventoryV2JSON(
		t, identity.issuer, "account-42", "tenant-slate",
	)
	firstNativeRequest := len(recorder.snapshot())
	runForgeMobileSharedSessionE2EWithToken(
		t, native.platform, native.prompt, native.idempotencyKey,
		apiURL, nativeToken, rotatedNativeToken, conversationID,
		"client-mobile", sessionViewJSON, resourceViewJSON, inventoryV2JSON,
		nativeVersion, nativeAfterCursor,
	)
	nativeRequests := recorder.snapshot()[firstNativeRequest:]
	assertForgeMobileSharedSessionRequestsArePromptOnly(
		t, nativeRequests, conversationID, nativeAfterCursor,
	)
	assertForgeMobileSharedSessionVisibleToGoClient(
		t, nativeClient, apiURL, nativeToken, conversationID,
		native.prompt, nativeVersion,
	)
	assertNoPendingRunIntentAfterPrompt(t, bridge, identity, conversationID)
}
