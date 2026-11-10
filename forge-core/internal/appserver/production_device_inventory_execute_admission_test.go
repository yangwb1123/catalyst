package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	"forgeos/forge-core/internal/runtimebridge/model"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunAcceptedExecuteActivationMountsAdmissionRoutes(t *testing.T) {
	if os.Getenv("FORGE_RUNTIME_BIN") == "" {
		t.Skip("accepted execute scheduler preview E2E requires a configured Forge Runtime binary for durable Run binding")
	}
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	config, configuredRuntime, conversationID, runID := acceptedExecuteAdmissionConfig(t, issuer, ssoClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := startActivatedDeviceRouteServer(t, ctx, cancel, config, "accepted execute admission")
	request := activatedDeviceRouteRequester(t, ready.Listen, token)
	status, body := request(http.MethodGet, lifecycleRegistryCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted execute lifecycle status=%d body=%q", status, body)
	}
	placementRequest, schedulerRequest := assertAcceptedExecuteSchedulerSelection(t, request, conversationID, runID)
	policyPreviewExpectation := schedulerSelectionPreviewExpectation{
		SelectionAvailable: true,
		SelectionReason:    "first_sorted_eligible_candidate",
		DeviceID:           "device-a",
		InstanceID:         "runner-a",
	}
	assertAcceptedExecuteAdmissionRoutes(t, request)
	runAcceptedExecuteSchedulerClients(t, ready.Listen, token, issuer, configuredRuntime,
		placementRequest, schedulerRequest, policyPreviewExpectation)
}

func acceptedExecuteAdmissionConfig(t *testing.T, issuer string, ssoClient *http.Client) (Config, string, string, string) {
	t.Helper()
	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-execute-admission")
	runtimeStateDir := filepath.Join(root, "runtime-state-execute-admission")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := filepath.Join(root, "forge-runtime-execute-admission")
	configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	conversationID, runID, clientInstancePath, registryPath, policyPath := acceptedExecuteAdmissionSources(
		t, root, runtimeExecutable, runtimeStateDir, configuredRuntime, owner)
	activation := acceptedExecuteAdmissionActivation()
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
		DeviceFabricActivation:               ptrDeviceFabricRequest(activation),
		DeviceInventoryLifecycleRegistryFile: registryPath,
		DeviceClientInstanceSessionViewFile:  clientInstancePath,
		DeviceExecutionPolicyRegistryFile:    policyPath,
	}
	return config, configuredRuntime, conversationID, runID
}

func acceptedExecuteAdmissionSources(
	t *testing.T, root, runtimeExecutable, runtimeStateDir, configuredRuntime string, owner deviceidentity.Owner,
) (string, string, string, string, string) {
	t.Helper()
	schedulerConversationID, schedulerRunID := "conversation-1", "run-1"
	if configuredRuntime != "" {
		schedulerConversationID, schedulerRunID = seedSchedulerSelectionPreviewSession(
			t, runtimeExecutable, runtimeStateDir, owner,
		)
	}
	clientInstancePath := filepath.Join(root, "client-instance-session-view-scheduler-preview.json")
	writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner,
		[]placementclient.ClientInstanceSessionViewInstance{
			{InstanceID: "client-web-001", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
			{InstanceID: "client-app-001", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
			{InstanceID: "client-mobile-001", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
		})
	now := time.Now().UnixMilli()
	state := schedulerLeaseFreshLifecycleState(t, owner, "device-a", "runner-a", 1, now)
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{state})
	policyPath := writePlacementPolicySourceFile(t, owner, []placementpolicy.PlacementPolicy{
		schedulerLeasePolicy(state),
	})
	return schedulerConversationID, schedulerRunID, clientInstancePath, registryPath, policyPath
}

func acceptedExecuteAdmissionActivation() devicefabricgate.Request {
	activation := acceptedInventoryActivation()
	activation.Mode = devicefabricgate.ModeExecute
	activation.P4 = devicefabricgate.Decision{
		Status: "accepted", AcceptanceID: "p4-execute-admission-001", AcceptedAtUnixMS: 1,
	}
	activation.Evidence.RunnerIsolation = true
	activation.Evidence.LeaseFencing = true
	activation.Evidence.CancellationAndUncertainWork = true
	activation.Evidence.VaultArtifactAuthorization = true
	activation.Evidence.AuditOutbox = true
	return activation
}

func assertAcceptedExecuteSchedulerSelection(
	t *testing.T, request activatedDeviceRouteRequest, conversationID, runID string,
) (devicePlacementRegistryCandidateRequest, schedulerSelectionPreviewRequest) {
	t.Helper()
	var placementRequest devicePlacementRegistryCandidateRequest
	if err := json.Unmarshal([]byte(registryPlacementRequirementsBody(t)), &placementRequest); err != nil {
		t.Fatalf("decode execute scheduler requirements: %v", err)
	}
	schedulerPreviewRequest := schedulerSelectionPreviewRequest{
		ConversationID: conversationID, RunID: runID, AttemptID: "attempt-1",
		Requirements: placementRequest.Requirements,
	}
	schedulerRequest, err := json.Marshal(schedulerPreviewRequest)
	if err != nil {
		t.Fatalf("encode execute scheduler request: %v", err)
	}
	status, body := request(http.MethodPost, schedulerSelectionPreviewPath, string(schedulerRequest), "")
	if status != http.StatusOK {
		t.Fatalf("accepted execute scheduler selection status=%d body=%q", status, body)
	}
	var selection placementinventorypolicy.SchedulerSelectionPreviewObservation
	if err := json.Unmarshal(body, &selection); err != nil {
		t.Fatalf("decode accepted execute scheduler selection: %v", err)
	}
	if err := selection.Validate(); err != nil || !selection.SelectionAvailable ||
		selection.SelectedDeviceID == nil || *selection.SelectedDeviceID != "device-a" ||
		selection.SelectedInstanceID == nil || *selection.SelectedInstanceID != "runner-a" ||
		selection.SelectionReason != "first_sorted_eligible_candidate" ||
		selection.Authority != (placementinventorypolicy.SchedulerSelectionPreviewAuthority{}) {
		t.Fatalf("accepted execute scheduler selection=%#v err=%v", selection, err)
	}
	return placementRequest, schedulerPreviewRequest
}

func assertAcceptedExecuteAdmissionRoutes(t *testing.T, request activatedDeviceRouteRequest) {
	t.Helper()
	for _, route := range []struct {
		method string
		path   string
		body   string
		key    string
	}{
		{method: http.MethodGet, path: conversationCollectionPath + "/conversation-1/execution-consents"},
		{method: http.MethodGet, path: conversationCollectionPath + "/conversation-1/run-intents"},
		{method: http.MethodDelete, path: "/api/v1/execution-consents/grant-1", key: "execute-admission-revoke"},
		{method: http.MethodPost, path: conversationCollectionPath + "/conversation-1/runs/run-1/runner-dispatch-plan-preview", body: `{}`},
	} {
		status, body := request(route.method, route.path, route.body, route.key)
		if route.method == http.MethodPost {
			if status != http.StatusBadRequest {
				t.Fatalf("accepted execute preflight route %s %s status=%d body=%q", route.method, route.path, status, body)
			}
			continue
		}
		if status == http.StatusNotFound && string(body) == string(notFoundBody) {
			t.Fatalf("accepted execute admission route %s %s remained closed: body=%q", route.method, route.path, body)
		}
	}
}

func runAcceptedExecuteSchedulerClients(
	t *testing.T, apiURL, token, issuer, configuredRuntime string,
	placementRequest devicePlacementRegistryCandidateRequest, schedulerRequest schedulerSelectionPreviewRequest,
	policyPreviewExpectation schedulerSelectionPreviewExpectation,
) {
	t.Helper()
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		runForgeRuntimeSchedulerSelectionRemoteCLIWithRequest(t, executable, apiURL, token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			schedulerRequest, policyPreviewExpectation)
		runForgeRuntimeSchedulerSelectionRemoteTUIWithRequest(t, executable, apiURL, token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			schedulerRequest, policyPreviewExpectation)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleSchedulerSelectionPreviewE2EWithToken(t, apiURL, token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			placementRequest.Requirements, schedulerRequest.ConversationID, schedulerRequest.RunID, policyPreviewExpectation)
		if configuredRuntime != "" {
			runForgeConsoleSchedulerSelectionPreviewGateE2EWithToken(t, apiURL, token,
				model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
				placementRequest.Requirements, schedulerRequest.ConversationID, schedulerRequest.RunID, policyPreviewExpectation)
		}
	}
}
