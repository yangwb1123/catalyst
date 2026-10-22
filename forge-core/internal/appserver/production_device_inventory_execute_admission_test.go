package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceinventory"
	"forgeos/forge-core/internal/deviceplacement"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunAcceptedExecuteActivationMountsAdmissionRoutes(t *testing.T) {
	if os.Getenv("FORGE_RUNTIME_BIN") == "" {
		t.Skip("accepted execute scheduler preview E2E requires a configured Forge Runtime binary for durable Run binding")
	}
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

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
	schedulerConversationID, schedulerRunID := "conversation-1", "run-1"
	if configuredRuntime != "" {
		schedulerConversationID, schedulerRunID = seedSchedulerSelectionPreviewSession(
			t, runtimeExecutable, runtimeStateDir, owner,
		)
	}
	clientInstancePath := filepath.Join(root, "client-instance-session-view-scheduler-preview.json")
	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		clientInstancePath,
		owner,
		[]deviceplacement.ClientInstanceSessionViewInstance{
			{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
			{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
			{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{schedulerConversationID}, ObservedAtMS: 200500, Status: "active"},
		},
	)
	now := time.Now().UnixMilli()
	state := schedulerLeaseFreshLifecycleState(t, owner, "device-a", "runner-a", 1, now)
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []deviceinventory.PersistedEnrollmentHeartbeatLifecycleState{state})
	policyPath := writePlacementPolicySourceFile(t, owner, []deviceplacement.PlacementPolicy{
		schedulerLeasePolicy(state),
	})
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
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyChannel := make(chan Ready, 1)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, config, func(ready Ready) error {
			readyChannel <- ready
			return nil
		})
	}()
	var ready Ready
	select {
	case ready = <-readyChannel:
	case err := <-result:
		t.Fatalf("accepted execute admission server failed before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("accepted execute admission server did not announce readiness")
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})
	client := &http.Client{Timeout: 5 * time.Second}
	request := func(method, path, body string, idempotencyKey string) (int, []byte) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ready.Listen+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, payload
	}
	status, body := request(http.MethodGet, lifecycleRegistryCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted execute lifecycle status=%d body=%q", status, body)
	}
	var placementRequest devicePlacementRegistryCandidateRequest
	if err := json.Unmarshal([]byte(registryPlacementRequirementsBody(t)), &placementRequest); err != nil {
		t.Fatalf("decode execute scheduler requirements: %v", err)
	}
	schedulerPreviewRequest := schedulerSelectionPreviewRequest{
		ConversationID: schedulerConversationID, RunID: schedulerRunID, AttemptID: "attempt-1",
		Requirements: placementRequest.Requirements,
	}
	schedulerRequest, err := json.Marshal(schedulerPreviewRequest)
	if err != nil {
		t.Fatalf("encode execute scheduler request: %v", err)
	}
	status, body = request(http.MethodPost, schedulerSelectionPreviewPath, string(schedulerRequest), "")
	if status != http.StatusOK {
		t.Fatalf("accepted execute scheduler selection status=%d body=%q", status, body)
	}
	var selection deviceplacement.SchedulerSelectionPreviewObservation
	if err := json.Unmarshal(body, &selection); err != nil {
		t.Fatalf("decode accepted execute scheduler selection: %v", err)
	}
	if err := selection.Validate(); err != nil || !selection.SelectionAvailable ||
		selection.SelectedDeviceID == nil || *selection.SelectedDeviceID != "device-a" ||
		selection.SelectedInstanceID == nil || *selection.SelectedInstanceID != "runner-a" ||
		selection.SelectionReason != "first_sorted_eligible_candidate" ||
		selection.Authority != (deviceplacement.SchedulerSelectionPreviewAuthority{}) {
		t.Fatalf("accepted execute scheduler selection=%#v err=%v", selection, err)
	}
	policyPreviewExpectation := schedulerSelectionPreviewExpectation{
		SelectionAvailable: true,
		SelectionReason:    "first_sorted_eligible_candidate",
		DeviceID:           "device-a",
		InstanceID:         "runner-a",
	}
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
		status, body = request(route.method, route.path, route.body, route.key)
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
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		runForgeRuntimeSchedulerSelectionRemoteCLIWithRequest(
			t,
			executable,
			ready.Listen,
			token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			schedulerPreviewRequest,
			policyPreviewExpectation,
		)
		runForgeRuntimeSchedulerSelectionRemoteTUIWithRequest(
			t,
			executable,
			ready.Listen,
			token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			schedulerPreviewRequest,
			policyPreviewExpectation,
		)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleSchedulerSelectionPreviewE2EWithToken(
			t,
			ready.Listen,
			token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			placementRequest.Requirements,
			schedulerConversationID,
			schedulerRunID,
			policyPreviewExpectation,
		)
		if configuredRuntime != "" {
			runForgeConsoleSchedulerSelectionPreviewGateE2EWithToken(
				t,
				ready.Listen,
				token,
				model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
				placementRequest.Requirements,
				schedulerConversationID,
				schedulerRunID,
				policyPreviewExpectation,
			)
		}
	}
}
