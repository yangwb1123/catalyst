package appserver

// This opt-in acceptance test proves that the composed client-instance/
// resource-view candidate can be the only instance observation consumed by
// Runtime TUI and Snaplink Console. It uses real owner-scoped Conversations
// and Prompt writes, while keeping the candidate route mounted only on a
// test mux and asserting production 404 closure.

import (
	"bytes"
	"context"
	"encoding/json"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"forgeos/forge-core/internal/runtimebridge"
	"forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedClientInstanceResourceProjectionE2EWhenConfigured(t *testing.T) {
	if os.Getenv("FORGE_CLIENT_INSTANCE_RESOURCE_PROJECTION_E2E") != "1" {
		t.Skip("set FORGE_CLIENT_INSTANCE_RESOURCE_PROJECTION_E2E=1 for client-instance resource projection E2E")
	}
	executable, bridge := newResourceProjectionRuntime(t)
	identity, authenticator := newMultiPrincipalConversationTestIdentity(t)
	owner := placementowner.Owner{
		Issuer: identity.issuer, Subject: "account-42", TenantID: "tenant-slate",
	}
	resourceSource := &fixtureClientInstanceResourceViewSource{}
	server, inventorySource, recorder, promptBodies := newResourceProjectionServer(t, bridge, authenticator.Handler, owner, resourceSource)
	instances := resourceProjectionSessionInstances(t, owner)
	const scopes = "forge:conversations:read forge:conversations:write forge:devices:read"
	ownerToken := tokenForIndependentClient(identity, scopes, "resource-projection-http-owner")
	httpClient := &http.Client{Timeout: 20 * time.Second}
	first, second := bindResourceProjectionConversations(t, httpClient, server.URL, ownerToken, owner, resourceSource, instances)
	assertServedResourceProjection(t, httpClient, server.URL, ownerToken)
	assertResourceProjectionTUI(t, executable, server.URL, identity, scopes, second.ID, recorder)
	runResourceProjectionConsoleClients(t, server.URL, owner, identity, scopes, first, second, recorder)

	assertResourceProjectionPrompt(t, executable, server.URL, identity, scopes,
		first.ID, "Prompt submitted from authenticated resource-view Web Console instance")
	assertResourceProjectionPrompt(t, executable, server.URL, identity, scopes,
		first.ID, "Prompt submitted from authenticated resource-view desktop App instance")
	assertResourceProjectionPrompt(t, executable, server.URL, identity, scopes,
		second.ID, "Prompt submitted from authenticated resource-view Mobile instance")
	assertResourceProjectionPrompt(t, executable, server.URL, identity, scopes,
		second.ID, "Prompt submitted from resource-view TUI")

	assertResourceProjectionRequestsHaveNoSessionOrExecutionEffects(t, recorder.snapshot())
	t.Logf("resource projection prompt bodies=%v", *promptBodies)
	if inventorySource.calls == 0 || inventorySource.owner != (sessionOwner{
		Issuer: identity.issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}) {
		t.Fatalf("inventory/resource convergence source=%#v; expected an owner-bound inventory read", inventorySource)
	}
	assertResourceProjectionProductionClosed(t, authenticator.Handler(newConversationRoutes(bridge)), ownerToken)
}

func newResourceProjectionRuntime(t *testing.T) (string, *runtimebridge.Client) {
	t.Helper()
	configuredExecutable := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredExecutable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for client-instance resource projection E2E")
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

func newResourceProjectionServer(
	t *testing.T, bridge *runtimebridge.Client, authenticate func(http.Handler) http.Handler,
	owner placementowner.Owner, resourceSource *fixtureClientInstanceResourceViewSource,
) (*httptest.Server, *fixtureDeviceInventoryReadV2Source, *conversationHTTPRecorder, *[]string) {
	t.Helper()
	// Keep the inventory/resource write boundary honest: the resource-only
	// projection below also has to converge with the owner-bound lossless v2
	// inventory before the Console Prompt append. This remains a test-mux
	// candidate and carries no inventory authority.
	inventorySource := &fixtureDeviceInventoryReadV2Source{
		value: fixtureDeviceInventoryReadV2Value(owner),
	}
	inventorySource.value.Devices[0].Device.ReservationState = "none"
	inventorySource.value.Devices[0].Device.GPUs = []placementinventory.GPUDeclarationV2{}
	sessions := newAuthenticatedSessionRoutesWithObservationCandidates(bridge, nil)
	var promptBodies []string
	testRoutes := http.NewServeMux()
	testRoutes.Handle(deviceInventoryReadCandidateV2Path,
		newDeviceInventoryReadCandidateV2Routes(&deviceInventoryReadCandidateV2Config{
			Enabled: true,
			Source:  inventorySource,
		}))
	testRoutes.Handle(clientInstanceResourceViewCandidatePath,
		newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
			Enabled: true,
			Source:  resourceSource,
		}))
	testRoutes.Handle("/", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method == http.MethodPost && strings.Contains(request.URL.Path, "/prompts") {
			body, readErr := io.ReadAll(request.Body)
			if readErr == nil {
				promptBodies = append(promptBodies, string(body))
				request.Body = io.NopCloser(bytes.NewReader(body))
			}
		}
		sessions.ServeHTTP(writer, request)
	}))
	recorder := &conversationHTTPRecorder{}
	server := httptest.NewServer(authenticate(recorder.wrap(testRoutes)))
	t.Cleanup(server.Close)
	return server, inventorySource, recorder, &promptBodies
}

func resourceProjectionSessionInstances(t *testing.T, owner placementowner.Owner) placementclient.ClientInstanceSessionViewObservation {
	t.Helper()
	// The resource candidate carries the same five client declarations as the
	// session candidate, plus one bounded display-only device row. No row is
	// inferred from the bearer or from the Conversation list.
	instances, err := placementclient.ObserveClientInstanceSessionView(
		placementclient.ClientInstanceSessionViewRequest{
			Owner: owner,
			Instances: []placementclient.ClientInstanceSessionViewInstance{
				{InstanceID: "client-mobile-001", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{"conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-app-001", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "idle"},
				{InstanceID: "client-web-001", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-tui-001", ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{"conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-cli-001", ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{"conversation-a", "conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
			},
		},
	)
	if err != nil {
		t.Fatalf("build resource projection instances: %v", err)
	}
	return instances
}

func bindResourceProjectionConversations(
	t *testing.T, httpClient *http.Client, apiURL, ownerToken string, owner placementowner.Owner,
	resourceSource *fixtureClientInstanceResourceViewSource, instances placementclient.ClientInstanceSessionViewObservation,
) (model.Conversation, model.Conversation) {
	t.Helper()
	first := createSharedConversationAsClientA(t, httpClient, apiURL, ownerToken)
	second := createProjectionConversation(t, httpClient, apiURL, ownerToken)
	for index := range instances.Instances {
		switch instances.Instances[index].InstanceID {
		case "client-mobile-001", "client-tui-001":
			instances.Instances[index].SessionIDs = []string{second.ID}
		case "client-app-001", "client-web-001":
			instances.Instances[index].SessionIDs = []string{first.ID}
		case "client-cli-001":
			instances.Instances[index].SessionIDs = []string{first.ID, second.ID}
		}
		sort.Strings(instances.Instances[index].SessionIDs)
	}
	resourceView := fixtureClientInstanceResourceView(owner)
	resourceView.Instances = append([]placementclient.ClientInstanceSessionViewInstance(nil), instances.Instances...)
	if err := resourceView.Validate(); err != nil {
		t.Fatalf("validate resource projection source: %v", err)
	}
	resourceSource.value = resourceView
	return first, second
}

func assertServedResourceProjection(t *testing.T, httpClient *http.Client, apiURL, ownerToken string) {
	t.Helper()
	response := doConversationClientRequest(
		t, httpClient, apiURL, ownerToken, http.MethodGet,
		clientInstanceResourceViewCandidatePath, "", "", "",
	)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("resource view candidate status=%d body=%q", response.StatusCode, readConversationClientBody(t, response))
	}
	var served placementclient.ClientInstanceResourceViewObservation
	if err := json.NewDecoder(response.Body).Decode(&served); err != nil {
		_ = response.Body.Close()
		t.Fatalf("decode resource view candidate: %v", err)
	}
	_ = response.Body.Close()
	if err := served.Validate(); err != nil || len(served.Instances) != 5 || len(served.Devices) != 1 ||
		served.Instances[0].InstanceID != "client-app-001" || served.Instances[4].InstanceID != "client-web-001" ||
		served.Devices[0].DeviceID != "device-a" || served.Authority != (placementclient.ClientInstanceResourceViewAuthority{}) {
		t.Fatalf("served resource projection=%#v err=%v", served, err)
	}

}

func assertResourceProjectionTUI(
	t *testing.T, executable, apiURL string, identity *conversationTestIdentity,
	scopes, conversationID string, recorder *conversationHTTPRecorder,
) {
	t.Helper()
	resourceTUIStart := len(recorder.snapshot())
	tuiToken := tokenForIndependentClient(identity, scopes, "resource-projection-tui")
	tuiOutput := runForgeRuntimeClientInstanceResourceProjectionTUI(
		t, executable, apiURL, tuiToken, conversationID,
	)
	for _, want := range []string{
		"remote client-instance/resource-view [forge.client-instance-resource-view/v1]",
		`Client-instance filter set to "client-tui-001"`,
		"Prompt stored. No Run was started.",
		"Prompt submitted from resource-view TUI",
	} {
		if !strings.Contains(tuiOutput, want) {
			t.Fatalf("resource-view-only TUI output omitted %q: %q", want, tuiOutput)
		}
	}
	resourceTUIRequests := recorder.snapshot()[resourceTUIStart:]
	assertResourceProjectionRequestsHaveNoSessionOrExecutionEffects(t, resourceTUIRequests)
	assertResourceProjectionTUIRefreshesInventoryResourceBeforePrompt(t, resourceTUIRequests, conversationID)
}

type resourceProjectionConsoleClient struct {
	name       string
	instanceID string
	token      string
	visible    model.Conversation
	hidden     model.Conversation
	prompt     string
}

func resourceProjectionConsoleClients(identity *conversationTestIdentity, scopes string, first, second model.Conversation) []resourceProjectionConsoleClient {
	return []resourceProjectionConsoleClient{
		{
			name:       "web",
			instanceID: "client-web-001",
			token:      tokenForIndependentClient(identity, scopes, "resource-projection-console-web"),
			visible:    first,
			hidden:     second,
			prompt:     "Prompt submitted from authenticated resource-view Web Console instance",
		},
		{
			name:       "app",
			instanceID: "client-app-001",
			token:      tokenForIndependentClient(identity, scopes, "resource-projection-console-app"),
			visible:    first,
			hidden:     second,
			prompt:     "Prompt submitted from authenticated resource-view desktop App instance",
		},
		{
			name:       "mobile",
			instanceID: "client-mobile-001",
			token:      tokenForIndependentClient(identity, scopes, "resource-projection-console-mobile"),
			visible:    second,
			hidden:     first,
			prompt:     "Prompt submitted from authenticated resource-view Mobile instance",
		},
	}
}

func runResourceProjectionConsoleClients(
	t *testing.T, apiURL string, owner placementowner.Owner, identity *conversationTestIdentity,
	scopes string, first, second model.Conversation, recorder *conversationHTTPRecorder,
) {
	t.Helper()
	for _, projection := range resourceProjectionConsoleClients(identity, scopes, first, second) {
		projection := projection
		t.Run("console_"+projection.name, func(t *testing.T) {
			resourceConsoleStart := len(recorder.snapshot())
			runForgeConsoleClientInstanceResourceProjectionE2EWithToken(
				t, apiURL, projection.token, owner, projection.instanceID,
				projection.visible, projection.hidden, projection.prompt, recorder,
			)
			resourceConsoleRequests := recorder.snapshot()[resourceConsoleStart:]
			assertResourceProjectionRequestsHaveNoSessionOrExecutionEffects(t, resourceConsoleRequests)
		})
	}
}

func assertResourceProjectionProductionClosed(t *testing.T, production http.Handler, ownerToken string) {
	t.Helper()
	for _, path := range []string{
		clientInstanceSessionViewCandidatePath,
		deviceInventoryReadCandidateV2Path,
		clientInstanceResourceViewCandidatePath,
	} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer "+ownerToken)
		productionResponse := httptest.NewRecorder()
		production.ServeHTTP(productionResponse, request)
		if productionResponse.Code != http.StatusNotFound {
			t.Fatalf("production client-instance route %s status=%d body=%q", path, productionResponse.Code, productionResponse.Body.String())
		}
	}
}

func runForgeRuntimeClientInstanceResourceProjectionTUI(
	t *testing.T,
	executable, apiURL, accessToken, conversationID string,
) string {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("resource-view projection TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader(
		"client-instances resource-view\n" +
			"inventory read-v2\n" +
			"instance client-tui-001\n" +
			"open " + conversationID + "\n" +
			"prompt Prompt submitted from resource-view TUI\n" +
			"quit\n",
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("resource-view-only TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("resource-view-only TUI output exceeded the size limit")
	}
	return stdoutBuffer.String()
}

func assertResourceProjectionTUIRefreshesInventoryResourceBeforePrompt(
	t *testing.T,
	requests []recordedConversationRequest,
	conversationID string,
) {
	t.Helper()
	promptPath := conversationCollectionPath + "/" + conversationID + "/prompts"
	var inventoryReads, resourceReads []int
	promptPost := -1
	for index, request := range requests {
		switch {
		case request.method == http.MethodGet && request.path == deviceInventoryReadCandidateV2Path:
			inventoryReads = append(inventoryReads, index)
		case request.method == http.MethodGet && request.path == clientInstanceResourceViewCandidatePath:
			resourceReads = append(resourceReads, index)
		case request.method == http.MethodPost && request.path == promptPath:
			if promptPost >= 0 {
				t.Fatalf("resource projection TUI sent duplicate Prompt POSTs: %#v", requests)
			}
			promptPost = index
		}
	}
	if len(inventoryReads) < 2 || len(resourceReads) < 2 || promptPost < 0 {
		t.Fatalf(
			"resource projection TUI did not refresh inventory/resource before Prompt POST: %#v",
			requests,
		)
	}
	if inventoryReads[len(inventoryReads)-1] > promptPost || resourceReads[len(resourceReads)-1] > promptPost {
		t.Fatalf(
			"resource projection TUI Prompt POST preceded the latest inventory/resource refresh: %#v",
			requests,
		)
	}
}

func runForgeConsoleClientInstanceResourceProjectionE2EWithToken(
	t *testing.T,
	apiURL, token string,
	owner placementowner.Owner,
	instanceID string,
	visible, hidden model.Conversation,
	prompt string,
	recorder *conversationHTTPRecorder,
) {
	t.Helper()
	consoleRoot, flutterExecutable := clientInstanceProjectionConsole(t, "Flutter is required for resource-view projection E2E: %v")
	inputPath, flutterHome := marshalClientInstanceProjectionConsoleInput(t, "client-instance-resource-projection-input.json", struct {
		APIURL              string               `json:"api_url"`
		AccessToken         string               `json:"access_token"`
		Owner               placementowner.Owner `json:"owner"`
		InstanceID          string               `json:"instance_id"`
		VisibleConversation string               `json:"visible_conversation_id"`
		HiddenConversation  string               `json:"hidden_conversation_id"`
		VisibleTitle        string               `json:"visible_title"`
		HiddenTitle         string               `json:"hidden_title"`
		Prompt              string               `json:"prompt"`
	}{
		APIURL: apiURL, AccessToken: token, Owner: owner,
		InstanceID: instanceID, VisibleConversation: visible.ID,
		HiddenConversation: hidden.ID, VisibleTitle: visible.Title,
		HiddenTitle: hidden.Title,
		Prompt:      prompt,
	}, "encode Flutter resource projection input: %v", "write private Flutter resource projection input: %v")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_client_instance_resource_projection_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_CLIENT_INSTANCE_RESOURCE_PROJECTION_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter resource-view projection E2E failed: stdout=%q stderr=%q requests=%#v err=%v", stdoutBuffer.String(), stderrBuffer.String(), recorder.snapshot(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Flutter resource-view projection output exceeded the size limit")
	}
}

func assertResourceProjectionPrompt(
	t *testing.T,
	executable, apiURL string,
	identity *conversationTestIdentity,
	scopes, conversationID, expected string,
) {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(
		t, executable, apiURL,
		tokenForIndependentClient(identity, scopes, "resource-projection-reader-"+conversationID),
		t.TempDir(), "--json", "remote", "prompts", "list", conversationID,
	)
	if err != nil {
		t.Fatalf("resource projection Prompt read failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var history model.ConversationPromptPage
	if err := json.Unmarshal([]byte(output), &history); err != nil || history.ConversationID != conversationID {
		t.Fatalf("resource projection Prompt history=%#v stdout=%q decode=%v", history, output, err)
	}
	for _, prompt := range history.Prompts {
		if prompt.Content == expected {
			return
		}
	}
	t.Fatalf("resource projection Prompt %q was not visible in conversation %q: %#v", expected, conversationID, history)
}

func assertResourceProjectionRequestsHaveNoSessionOrExecutionEffects(
	t *testing.T,
	requests []recordedConversationRequest,
) {
	t.Helper()
	for _, request := range requests {
		path := strings.ToLower(request.path)
		if request.path == clientInstanceSessionViewCandidatePath {
			t.Fatalf("resource-view-only consumer requested session-view: %#v", request)
		}
		for _, fragment := range []string{
			"/api/v1/device-placement",
			"/api/v1/reservation",
			"/api/v1/dispatch",
			"/api/v1/runner",
			"/api/v1/execution",
		} {
			if strings.Contains(path, fragment) {
				t.Fatalf("resource-view projection issued forbidden device/execution request: %#v", request)
			}
		}
		if strings.Contains(path, "/api/v1/devices") &&
			request.path != deviceInventoryReadCandidateV2Path {
			t.Fatalf("resource-view projection issued forbidden device request: %#v", request)
		}
		if request.path == conversationCollectionPath && strings.Contains(request.query, "instance") {
			t.Fatalf("resource-view projection leaked an instance query into the authenticated session list: %#v", request)
		}
	}
}
