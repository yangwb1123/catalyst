package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunAcceptedObserveActivationMountsReadOnlyDeviceRoutes(t *testing.T) {
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	config := acceptedObserveRouteConfig(t, issuer, ssoClient)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := startActivatedDeviceRouteServer(t, ctx, cancel, config, "accepted observe")
	request := activatedDeviceRouteRequester(t, ready.Listen, token)
	assertAcceptedObserveLifecycle(t, request)
	assertAcceptedObserveInventories(t, request)
	assertAcceptedObservePlacement(t, request, issuer)
	assertAcceptedObserveClientViews(t, request)
	status, body := request(http.MethodPut, lifecycleRegistryCandidatePath, `{"states":[]}`, "")
	if status != http.StatusNotFound || string(body) != string(notFoundBody) {
		t.Fatalf("accepted observe lifecycle mutation status=%d body=%q", status, body)
	}
}

func acceptedObserveRouteConfig(t *testing.T, issuer string, ssoClient *http.Client) Config {
	t.Helper()
	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-observe-activated")
	runtimeStateDir := filepath.Join(root, "runtime-state-observe-activated")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := filepath.Join(root, "forge-runtime-observe-activated")
	if configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN"); configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{
		lifecycleRegistrySourceState(t, owner, "device-a", "runner-a", 1),
	})
	clientInstancePath := writeClientInstanceSessionViewSourceFile(t, owner)
	activation := acceptedInventoryActivation()
	activation.Mode = devicefabricgate.ModeObserve
	return Config{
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
	}
}

func startActivatedDeviceRouteServer(t *testing.T, ctx context.Context, cancel context.CancelFunc, config Config, label string) Ready {
	t.Helper()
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
		t.Fatalf("%s server failed before readiness: %v", label, err)
	case <-time.After(5 * time.Second):
		t.Fatalf("%s server did not announce readiness", label)
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})
	return ready
}

type activatedDeviceRouteRequest func(method, path, body, idempotencyKey string) (int, []byte)

func activatedDeviceRouteRequester(t *testing.T, apiURL, token string) activatedDeviceRouteRequest {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	return func(method, path, body, idempotencyKey string) (int, []byte) {
		t.Helper()
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, apiURL+path, reader)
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
}

func assertAcceptedObserveLifecycle(t *testing.T, request activatedDeviceRouteRequest) {
	t.Helper()
	status, body := request(http.MethodGet, lifecycleRegistryCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe lifecycle status=%d body=%q", status, body)
	}
	var lifecycle lifecycleRegistryCandidateEnvelope
	if err := json.Unmarshal(body, &lifecycle); err != nil {
		t.Fatalf("decode accepted observe lifecycle: %v", err)
	}
	if lifecycle.Owner.Subject != snaplinkForgeTestUser || len(lifecycle.States) != 1 {
		t.Fatalf("accepted observe lifecycle=%#v", lifecycle)
	}
}

func assertAcceptedObserveInventories(t *testing.T, request activatedDeviceRouteRequest) {
	t.Helper()
	status, body := request(http.MethodGet, deviceInventoryReadCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe v1 status=%d body=%q", status, body)
	}
	var inventory placementsession.SessionDeviceObservationInventory
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("decode accepted observe v1: %v", err)
	}
	if err := placementsession.ValidateSessionDeviceObservationInventory(inventory); err != nil {
		t.Fatalf("validate accepted observe v1: %v", err)
	}
	if len(inventory.Devices) != 1 || inventory.Owner.Subject != snaplinkForgeTestUser ||
		inventory.ExecutionAuthorized || inventory.ReservationCreated || inventory.DispatchPerformed {
		t.Fatalf("accepted observe v1=%#v", inventory)
	}

	status, body = request(http.MethodGet, deviceInventoryReadCandidateV2Path, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe v2 status=%d body=%q", status, body)
	}
	var inventoryV2 placementinventory.SessionDeviceObservationInventoryV2
	if err := json.Unmarshal(body, &inventoryV2); err != nil {
		t.Fatalf("decode accepted observe v2: %v", err)
	}
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(inventoryV2); err != nil {
		t.Fatalf("validate accepted observe v2: %v", err)
	}
	if len(inventoryV2.Devices) != 1 || inventoryV2.Owner.Subject != snaplinkForgeTestUser ||
		inventoryV2.ExecutionAuthorized || inventoryV2.ReservationCreated || inventoryV2.DispatchPerformed {
		t.Fatalf("accepted observe v2=%#v", inventoryV2)
	}
}

func assertAcceptedObservePlacement(t *testing.T, request activatedDeviceRouteRequest, issuer string) {
	t.Helper()
	status, body := request(http.MethodPost, devicePlacementRegistryCandidatePath, registryPlacementRequirementsBody(t), "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe placement status=%d body=%q", status, body)
	}
	var placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	if err := json.Unmarshal(body, &placement); err != nil {
		t.Fatalf("decode accepted observe placement: %v", err)
	}
	if !validDevicePlacementRegistryCandidateResult(
		placement,
		sessionOwner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		placement.EvaluatedAtMS,
	) || placement.SelectedDeviceID != nil || placement.SelectedInstanceID != nil ||
		placement.Authority != (placementinventory.PersistedInventoryPlacementBatchAuthority{}) {
		t.Fatalf("accepted observe placement=%#v", placement)
	}
}

func assertAcceptedObserveClientViews(t *testing.T, request activatedDeviceRouteRequest) {
	t.Helper()
	status, body := request(http.MethodGet, clientInstanceSessionViewCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe client-instance session status=%d body=%q", status, body)
	}
	var sessionView placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal(body, &sessionView); err != nil {
		t.Fatalf("decode accepted observe client-instance session: %v", err)
	}
	if err := sessionView.Validate(); err != nil || len(sessionView.Instances) != 5 || !sessionView.ReadOnly || sessionView.Owner.Subject != snaplinkForgeTestUser {
		t.Fatalf("accepted observe client-instance session=%#v err=%v", sessionView, err)
	}

	status, body = request(http.MethodGet, clientInstanceResourceViewCandidatePath, "", "")
	if status != http.StatusOK {
		t.Fatalf("accepted observe client-instance resource status=%d body=%q", status, body)
	}
	var resourceView placementclient.ClientInstanceResourceViewObservation
	if err := json.Unmarshal(body, &resourceView); err != nil {
		t.Fatalf("decode accepted observe client-instance resource: %v", err)
	}
	if err := resourceView.Validate(); err != nil || len(resourceView.Instances) != 5 || len(resourceView.Devices) != 1 || !resourceView.ReadOnly || resourceView.Authority != (placementclient.ClientInstanceResourceViewAuthority{}) {
		t.Fatalf("accepted observe client-instance resource=%#v err=%v", resourceView, err)
	}
}
