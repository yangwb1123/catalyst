package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type acceptedInventoryClients struct {
	apiURL, token, registryPath, clientInstancePath string
	owner                                           deviceidentity.Owner
}

func TestRunAcceptedInventoryActivationMountsOwnerScopedDeviceRoute(t *testing.T) {
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	config, owner := acceptedInventoryRouteConfig(t, issuer, ssoClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := startActivatedDeviceRouteServer(t, ctx, cancel, config, "activated")
	clients := acceptedInventoryClients{
		apiURL: ready.Listen, token: token, owner: owner,
		registryPath:       config.DeviceInventoryLifecycleRegistryFile,
		clientInstancePath: config.DeviceClientInstanceSessionViewFile,
	}
	response := clients.request(t, http.MethodGet, deviceInventoryReadCandidatePath, nil, "")
	defer response.Body.Close()
	clients.assertInventory(t, response)
	clients.assertLifecycle(t)
	inventoryV2 := clients.assertInventoryV2(t)
	clients.assertPlacement(t)
	clients.assertClientViews(t)
	clients.runRuntimeViews(t, inventoryV2)
	firstID, secondID := clients.runConsoleViews(t)
	clients.runRuntimeRefresh(t, firstID, secondID)
}

func acceptedInventoryRouteConfig(t *testing.T, issuer string, ssoClient *http.Client) (Config, deviceidentity.Owner) {
	t.Helper()
	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-activated")
	runtimeStateDir := filepath.Join(root, "runtime-state-activated")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := filepath.Join(root, "forge-runtime-activated")
	if configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN"); configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	first := lifecycleRegistrySourceState(t, owner, "device-a", "runner-a", 1)
	second := lifecycleRegistrySourceState(t, owner, "device-b", "runner-b", 1)
	second.Inventory.Runner.Liveness = "offline"
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{second, first})
	clientInstancePath := writeClientInstanceSessionViewSourceFile(t, owner)
	config := Config{
		ListenAddress:                        "127.0.0.1:0",
		StateDir:                             stateDir,
		Build:                                BuildInfo{Version: "test"},
		RuntimeExecutable:                    runtimeExecutable,
		RuntimeStateDir:                      runtimeStateDir,
		SnaplinkIssuer:                       issuer,
		SnaplinkAudience:                     snaplinkForgeTestAudience,
		SnaplinkJWKSURL:                      issuer + "/.well-known/jwks.json",
		ExpectedTenantID:                     snaplinkForgeTestTenant,
		ExpectedSubjectID:                    snaplinkForgeTestUser,
		JWKSHTTPClient:                       ssoClient,
		JWKSRefreshInterval:                  24 * time.Hour,
		DeviceFabricActivation:               ptrDeviceFabricRequest(acceptedInventoryActivation()),
		DeviceInventoryLifecycleRegistryFile: registryPath,
		DeviceClientInstanceSessionViewFile:  clientInstancePath,
	}
	return config, owner
}

func (clients acceptedInventoryClients) request(t *testing.T, method, path string, reader io.Reader, contentType string) *http.Response {
	t.Helper()
	request, err := http.NewRequest(method, clients.apiURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+clients.token)
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func (clients acceptedInventoryClients) read(t *testing.T, method, path string, reader io.Reader, contentType string) (int, []byte) {
	t.Helper()
	response := clients.request(t, method, path, reader, contentType)
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, body
}

func (clients acceptedInventoryClients) assertInventory(t *testing.T, response *http.Response) {
	t.Helper()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("activated production inventory status=%d body=%q", response.StatusCode, body)
	}
	var inventory placementsession.SessionDeviceObservationInventory
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("decode activated production inventory: %v body=%q", err, body)
	}
	if err := placementsession.ValidateSessionDeviceObservationInventory(inventory); err != nil {
		t.Fatalf("validate activated production inventory: %v", err)
	}
	if inventory.Owner != (placementowner.Owner{Issuer: clients.owner.Issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}) ||
		len(inventory.Devices) != 2 || inventory.ExecutionAuthorized || inventory.ReservationCreated || inventory.DispatchPerformed {
		t.Fatalf("activated production inventory=%#v", inventory)
	}
}

func (clients acceptedInventoryClients) assertLifecycle(t *testing.T) {
	t.Helper()
	status, body := clients.read(t, http.MethodGet, lifecycleRegistryCandidatePath, nil, "")
	if status != http.StatusOK {
		t.Fatalf("activated production lifecycle registry status=%d body=%q", status, body)
	}
	var lifecycle lifecycleRegistryCandidateEnvelope
	if err := json.Unmarshal(body, &lifecycle); err != nil {
		t.Fatalf("decode activated production lifecycle registry: %v", err)
	}
	if lifecycle.Owner.Issuer != clients.owner.Issuer || lifecycle.Owner.Subject != snaplinkForgeTestUser ||
		lifecycle.Owner.TenantID != snaplinkForgeTestTenant || len(lifecycle.States) != 2 {
		t.Fatalf("activated production lifecycle registry=%#v", lifecycle)
	}
}

func (clients acceptedInventoryClients) assertInventoryV2(t *testing.T) placementinventory.SessionDeviceObservationInventoryV2 {
	t.Helper()
	var inventoryV2 placementinventory.SessionDeviceObservationInventoryV2
	status, body := clients.read(t, http.MethodGet, deviceInventoryReadCandidateV2Path, nil, "")
	if status != http.StatusOK {
		t.Fatalf("activated production inventory v2 status=%d body=%q", status, body)
	}
	if err := json.Unmarshal(body, &inventoryV2); err != nil {
		t.Fatalf("decode activated production inventory v2: %v body=%q", err, body)
	}
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(inventoryV2); err != nil {
		t.Fatalf("validate activated production inventory v2: %v", err)
	}
	if inventoryV2.Owner.Subject != snaplinkForgeTestUser || len(inventoryV2.Devices) != 2 ||
		inventoryV2.ExecutionAuthorized || inventoryV2.ReservationCreated || inventoryV2.DispatchPerformed {
		t.Fatalf("activated production inventory v2=%#v", inventoryV2)
	}
	return inventoryV2
}

func (clients acceptedInventoryClients) assertPlacement(t *testing.T) {
	t.Helper()
	status, body := clients.read(t, http.MethodPost, devicePlacementRegistryCandidatePath,
		strings.NewReader(registryPlacementRequirementsBody(t)), "application/json")
	if status != http.StatusOK {
		t.Fatalf("activated production registry placement status=%d body=%q", status, body)
	}
	var placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	if err := json.Unmarshal(body, &placement); err != nil {
		t.Fatalf("decode activated production registry placement: %v body=%q", err, body)
	}
	if !validDevicePlacementRegistryCandidateResult(
		placement,
		sessionOwner{Issuer: clients.owner.Issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		placement.EvaluatedAtMS,
	) || len(placement.Decisions) != 2 || placement.SelectedDeviceID != nil || placement.SelectedInstanceID != nil ||
		placement.Authority != (placementinventory.PersistedInventoryPlacementBatchAuthority{}) {
		t.Fatalf("activated production registry placement=%#v", placement)
	}
}

func (clients acceptedInventoryClients) assertClientViews(t *testing.T) {
	t.Helper()
	for _, path := range []string{clientInstanceSessionViewCandidatePath, clientInstanceResourceViewCandidatePath} {
		status, body := clients.read(t, http.MethodGet, path, nil, "")
		if status != http.StatusOK {
			t.Fatalf("activated production client-instance path=%s status=%d body=%q", path, status, body)
		}
		if path == clientInstanceSessionViewCandidatePath {
			var view placementclient.ClientInstanceSessionViewObservation
			if err := json.Unmarshal(body, &view); err != nil {
				t.Fatalf("decode activated production session view: %v", err)
			}
			if err := view.Validate(); err != nil || len(view.Instances) != 5 || view.Owner.Subject != snaplinkForgeTestUser {
				t.Fatalf("activated production session view=%#v err=%v", view, err)
			}
			continue
		}
		var view placementclient.ClientInstanceResourceViewObservation
		if err := json.Unmarshal(body, &view); err != nil {
			t.Fatalf("decode activated production resource view: %v", err)
		}
		if err := view.Validate(); err != nil || len(view.Instances) != 5 || len(view.Devices) != 2 || view.Authority.ExecutionAuthorized || view.Authority.DispatchPerformed {
			t.Fatalf("activated production resource view=%#v err=%v", view, err)
		}
	}
}

func (clients acceptedInventoryClients) runRuntimeViews(t *testing.T, inventoryV2 placementinventory.SessionDeviceObservationInventoryV2) {
	t.Helper()
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		activatedInventoryV2 := inventoryV2
		activatedInventoryV2.EvaluatedAtMS = 0
		runForgeRuntimeDeviceInventoryV2CandidateE2EWithToken(t, clients.apiURL, clients.token, activatedInventoryV2)
		runForgeRuntimeLifecycleRegistryRemoteCLI(t, executable, clients.apiURL, clients.token, clients.owner.Issuer)
		runForgeRuntimeLifecycleRegistryRemoteTUI(t, executable, clients.apiURL, clients.token, clients.owner.Issuer)
		runForgeRuntimeRegistryPlacementRemoteCLI(t, executable, clients.apiURL, clients.token,
			model.Owner{Issuer: clients.owner.Issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant})
		runForgeRuntimeClientInstanceSessionViewRemoteCLI(t, executable, clients.apiURL, clients.token)
		runForgeRuntimeClientInstanceResourceViewRemoteCLI(t, executable, clients.apiURL, clients.token)
	}
}

func (clients acceptedInventoryClients) runConsoleViews(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleClientInstanceSessionViewE2EWithToken(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		runForgeConsoleClientInstanceResourceViewE2EWithGenericResources(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		runForgeConsoleLifecycleRegistryE2EWithToken(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		runForgeConsoleRegistryPlacementE2EWithToken(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		runForgeConsoleAcceptedDeviceInventoryE2EWithToken(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		runForgeConsoleAcceptedDeviceInventoryGateE2EWithToken(t, clients.apiURL, clients.token, clients.owner.Issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
		if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
			return clients.runPromptProjections(t, executable)
		}
	}
	return "", ""
}

func (clients acceptedInventoryClients) runPromptProjections(t *testing.T, executable string) (string, string) {
	t.Helper()
	httpClient := &http.Client{Timeout: 20 * time.Second}
	first := createSharedConversationAsClientA(t, httpClient, clients.apiURL, clients.token)
	second := createProjectionConversation(t, httpClient, clients.apiURL, clients.token)
	clients.writePromptInstances(t, first.ID, second.ID, "active")
	clients.assertConsolePromptProjections(t, first, second)
	tuiOutput := runForgeRuntimeClientInstanceProjectionTUI(t, executable, clients.apiURL, clients.token, second.ID)
	if !strings.Contains(tuiOutput, `Client-instance filter set to "client-tui-001"`) ||
		!strings.Contains(tuiOutput, "Prompt stored. No Run was started.") ||
		!strings.Contains(tuiOutput, "Prompt submitted from client-instance TUI") {
		t.Fatalf("accepted production TUI omitted instance filter or Prompt receipt: %q", tuiOutput)
	}
	clients.assertCLIPromptProjection(t, executable, first.ID)
	clients.assertPromptHistories(t, executable, first.ID, second.ID)
	clients.assertLiveTUIPromptRefresh(t, executable, first.ID, second.ID)
	clients.assertExternalPromptConvergence(t, executable, first.ID, second.ID)
	return first.ID, second.ID
}

func (clients acceptedInventoryClients) writePromptInstances(t *testing.T, firstID, secondID, mobileStatus string) {
	t.Helper()
	writeClientInstanceSessionViewSourceFileAtPath(t, clients.clientInstancePath, clients.owner, []placementclient.ClientInstanceSessionViewInstance{
		{InstanceID: "client-cli-001", ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{firstID, secondID}, ObservedAtMS: 200500, Status: "active"},
		{InstanceID: "client-tui-001", ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{secondID}, ObservedAtMS: 200500, Status: "active"},
		{InstanceID: "client-web-001", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{firstID}, ObservedAtMS: 200500, Status: "active"},
		{InstanceID: "client-app-001", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{firstID}, ObservedAtMS: 200500, Status: "active"},
		{InstanceID: "client-mobile-001", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{secondID}, ObservedAtMS: 200500, Status: mobileStatus},
	})
}

func (clients acceptedInventoryClients) assertConsolePromptProjections(t *testing.T, first, second model.Conversation) {
	t.Helper()
	productionOwner := placementowner.Owner{Issuer: clients.owner.Issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	for _, projection := range []struct {
		name, instanceID string
		visible, hidden  model.Conversation
		prompt           string
	}{
		{name: "web", instanceID: "client-web-001", visible: first, hidden: second, prompt: "Prompt from accepted production Web instance"},
		{name: "app", instanceID: "client-app-001", visible: first, hidden: second, prompt: "Prompt from accepted production desktop App instance"},
		{name: "mobile", instanceID: "client-mobile-001", visible: second, hidden: first, prompt: "Prompt from accepted production Mobile instance"},
	} {
		t.Run("production_"+projection.name+"_prompt", func(t *testing.T) {
			runForgeConsoleClientInstanceSessionProjectionE2EWithToken(t, clients.apiURL, clients.token, productionOwner,
				projection.instanceID, projection.visible, projection.hidden, projection.prompt)
		})
	}
}

func (clients acceptedInventoryClients) assertCLIPromptProjection(t *testing.T, executable, conversationID string) {
	t.Helper()
	cliSessionsOutput, cliSessionsStderr, err := runForgeRuntimeCLI(t, executable, clients.apiURL, clients.token, t.TempDir(),
		"--json", "remote", "sessions", "list", "--instance", "client-cli-001")
	if err != nil {
		t.Fatalf("accepted production CLI instance session read failed: stderr=%q stdout=%q err=%v", cliSessionsStderr, cliSessionsOutput, err)
	}
	var cliSessions model.OwnedConversationPage
	if err := json.Unmarshal([]byte(cliSessionsOutput), &cliSessions); err != nil {
		t.Fatalf("decode accepted production CLI instance sessions: %v stdout=%q", err, cliSessionsOutput)
	}
	var cliExpectedVersion uint64
	for _, entry := range cliSessions.Conversations {
		if entry.Conversation.ID == conversationID {
			cliExpectedVersion = entry.AggregateVersion
			break
		}
	}
	if cliExpectedVersion == 0 {
		t.Fatalf("accepted production CLI instance session page omitted %q: %#v", conversationID, cliSessions)
	}
	cliOutput, cliStderr, err := runForgeRuntimeCLI(t, executable, clients.apiURL, clients.token, t.TempDir(),
		"--json", "--idempotency-key", "accepted-production-cli-prompt", "remote", "prompts", "add", conversationID,
		"--expected-version", strconv.FormatUint(cliExpectedVersion, 10), "--instance", "client-cli-001", "Prompt from accepted production CLI instance")
	if err != nil || !strings.Contains(cliOutput, "Prompt from accepted production CLI instance") {
		t.Fatalf("accepted production CLI Prompt failed: stderr=%q stdout=%q err=%v", cliStderr, cliOutput, err)
	}
}

func (clients acceptedInventoryClients) assertPromptHistories(t *testing.T, executable, firstID, secondID string) {
	t.Helper()
	for _, expected := range []struct {
		conversationID, prompt string
	}{
		{conversationID: firstID, prompt: "Prompt from accepted production Web instance"},
		{conversationID: firstID, prompt: "Prompt from accepted production desktop App instance"},
		{conversationID: firstID, prompt: "Prompt from accepted production CLI instance"},
		{conversationID: secondID, prompt: "Prompt from accepted production Mobile instance"},
		{conversationID: secondID, prompt: "Prompt submitted from client-instance TUI"},
	} {
		output, stderr, err := runForgeRuntimeCLI(t, executable, clients.apiURL, clients.token, t.TempDir(),
			"--json", "remote", "prompts", "list", expected.conversationID)
		if err != nil {
			t.Fatalf("accepted production Prompt read failed: stderr=%q stdout=%q err=%v", stderr, output, err)
		}
		var history model.ConversationPromptPage
		if err := json.Unmarshal([]byte(output), &history); err != nil ||
			history.ConversationID != expected.conversationID || !promptPageContains(history, expected.prompt) {
			t.Fatalf("accepted production Prompt history=%#v stdout=%q decode=%v", history, output, err)
		}
	}
}

func (clients acceptedInventoryClients) assertLiveTUIPromptRefresh(t *testing.T, executable, firstID, secondID string) {
	t.Helper()
	liveTUIOutput := runForgeRuntimeClientInstanceLiveRefreshPromptE2EWithToken(
		t, executable, clients.apiURL, clients.token, clients.clientInstancePath, clients.owner, secondID)
	// Restore the canonical five-instance image before the later Gate
	// refresh starts its own before/after assertion.
	clients.writePromptInstances(t, firstID, secondID, "idle")
	for _, want := range []string{
		"Selected client-instance/session-view refreshed.",
		`Client-instance filter set to "client-tui-live-002"`,
		"Opened session",
		"Prompt stored. No Run was started.",
		"Prompt submitted after client-instance refresh",
	} {
		if !strings.Contains(liveTUIOutput, want) {
			t.Fatalf("accepted production live client-instance TUI omitted %q: %q", want, liveTUIOutput)
		}
	}
	livePromptOutput, livePromptStderr, err := runForgeRuntimeCLI(t, executable, clients.apiURL, clients.token, t.TempDir(),
		"--json", "remote", "prompts", "list", secondID)
	if err != nil {
		t.Fatalf("accepted production live-refresh Prompt read failed: stderr=%q stdout=%q err=%v", livePromptStderr, livePromptOutput, err)
	}
	var livePromptHistory model.ConversationPromptPage
	if err := json.Unmarshal([]byte(livePromptOutput), &livePromptHistory); err != nil ||
		!promptPageContains(livePromptHistory, "Prompt submitted after client-instance refresh") {
		t.Fatalf("accepted production live-refresh Prompt history=%#v stdout=%q decode=%v", livePromptHistory, livePromptOutput, err)
	}
}

func (clients acceptedInventoryClients) assertExternalPromptConvergence(t *testing.T, executable, firstID, secondID string) {
	t.Helper()
	externalTUIOutput := runForgeRuntimeClientInstanceExternalPromptConvergenceE2EWithToken(
		t, executable, clients.apiURL, clients.token, clients.clientInstancePath, clients.owner, secondID)
	for _, want := range []string{
		`Client-instance filter set to "client-tui-live-005"`,
		"Opened session",
		"Prompt history refreshed for the selected session.",
		"Prompt from external Runtime CLI after client-instance refresh",
	} {
		if !strings.Contains(externalTUIOutput, want) {
			t.Fatalf("accepted production external Prompt convergence omitted %q: %q", want, externalTUIOutput)
		}
	}
	writeClientInstanceSessionViewSourceFileAtPath(t, clients.clientInstancePath, clients.owner,
		clientInstanceLiveRefreshRowsForConversations("006", firstID, secondID))
	runForgeConsoleClientInstanceExternalPromptConvergenceE2EWithToken(t, clients.apiURL, clients.token, executable,
		model.Owner{Issuer: clients.owner.Issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		firstID, "client-web-live-006", "Prompt from external Runtime CLI through the Console Gate")
	clients.writePromptInstances(t, firstID, secondID, "idle")
}

func (clients acceptedInventoryClients) runRuntimeRefresh(t *testing.T, firstID, secondID string) {
	t.Helper()
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		runForgeRuntimePersistedInventoryV2TUILiveRefreshE2EWithToken(t, executable, clients.apiURL, clients.token, clients.registryPath, clients.owner)
		if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
			runAcceptedInventoryConsoleGateRefresh(t, executable, clients.apiURL, clients.token, clients.owner.Issuer,
				clients.registryPath, clients.clientInstancePath, secondID, firstID, clients.owner)
		}
		runForgeRuntimeClientInstanceViewsTUILiveRefreshE2EWithToken(t, executable, clients.apiURL, clients.token, clients.clientInstancePath, clients.owner)
		runForgeRuntimeClientInstanceViewsCLIRefreshE2EWithToken(t, executable, clients.apiURL, clients.token, clients.clientInstancePath, clients.owner)
		if firstID != "" && secondID != "" {
			runForgeRuntimeClientInstanceCLIPromptAfterRefreshE2EWithToken(t, executable, clients.apiURL, clients.token,
				clients.clientInstancePath, clients.owner, firstID)
		}
	}
}
