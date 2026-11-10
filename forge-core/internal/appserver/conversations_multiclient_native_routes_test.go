package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"net/http"
	"testing"
)

// nativeMobileClientInstanceObservationSource is a test-only owner-bound
// source for the host-side Android/iOS acceptance journey. It deliberately
// exposes only a display projection: the selected mobile row contains the
// one Conversation under test and the resource view carries the same rows.
// No registration, heartbeat, reservation, scheduling, or execution state is
// created by this source.
type nativeMobileClientInstanceObservationSource struct {
	conversationID *string
	inventoryCalls int
	inventoryOwner sessionOwner
	scheduler      *nativeMobileSchedulerPreviewSource
}

// nativeMobileSchedulerPreviewSource is a separate, test-only planning image
// for the scheduler handoff. The ordinary inventory observation above keeps
// the reserved declaration visible to the native resource screen; this image
// deliberately uses reservation_state=none and a fresh lease so the preview
// cannot accidentally treat a display reservation as scheduling authority.
// It never writes a registry, creates a reservation, issues a lease, or
// dispatches a Runner.
type nativeMobileSchedulerPreviewSource struct {
	inventoryCalls int
	inventoryOwner sessionOwner
	policyCalls    int
	policyOwner    sessionOwner
}

func (source *nativeMobileSchedulerPreviewSource) readOwnedDeviceInventoryV2(
	ctx context.Context,
	owner sessionOwner,
) (placementinventory.SessionDeviceObservationInventoryV2, error) {
	if ctx == nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, fmt.Errorf("native mobile scheduler inventory requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	source.inventoryCalls++
	source.inventoryOwner = owner
	declaredOwner := placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}
	value := fixtureDeviceInventoryReadV2Value(declaredOwner)
	value.Devices[0].Device.ReservationState = "none"
	value.Devices[0].Device.SnapshotObservedAtMS = 250_000
	value.Devices[0].Device.LeaseExpiresAtMS = 600_000
	if value.Devices[0].Device.ReservationState != "none" ||
		value.Devices[0].Device.SnapshotObservedAtMS <= 0 ||
		value.Devices[0].Device.LeaseExpiresAtMS <= 300_000 {
		return placementinventory.SessionDeviceObservationInventoryV2{}, fmt.Errorf("native mobile scheduler fixture is not fresh and unreserved")
	}
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(value); err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	return value, nil
}

func (source *nativeMobileSchedulerPreviewSource) readOwnedDevicePlacementPolicy(
	ctx context.Context,
	owner sessionOwner,
) (placementpolicy.PlacementPolicyRegistry, error) {
	if ctx == nil {
		return placementpolicy.PlacementPolicyRegistry{}, fmt.Errorf("native mobile scheduler policy requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementpolicy.PlacementPolicyRegistry{}, err
	}
	source.policyCalls++
	source.policyOwner = owner
	declaredOwner := placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}
	return placementpolicy.PlacementPolicyRegistry{
		SchemaVersion:  placementpolicy.PlacementPolicyRegistrySchemaVersion,
		EvaluationMode: placementpolicy.PlacementPolicyRegistryEvaluationMode,
		Owner:          declaredOwner,
		Policies: []placementpolicy.PlacementPolicy{{
			DeviceID: "device-a", InstanceID: "runner-a", Revision: 1,
			Generation: 1, HeartbeatSequence: 1,
			DataResidencyZones: []string{"us-west"}, TrustZone: "untrusted",
			SandboxLevels: []string{"process"}, ConcurrencyLimit: 1,
			ActiveConcurrency: 0,
		}},
	}, nil
}

func (source *nativeMobileClientInstanceObservationSource) schedulerPreviewSource() *nativeMobileSchedulerPreviewSource {
	if source.scheduler == nil {
		source.scheduler = &nativeMobileSchedulerPreviewSource{}
	}
	return source.scheduler
}

func (source *nativeMobileClientInstanceObservationSource) views(
	owner sessionOwner,
) (placementclient.ClientInstanceSessionViewObservation, placementclient.ClientInstanceResourceViewObservation, error) {
	if source == nil || source.conversationID == nil || *source.conversationID == "" {
		return placementclient.ClientInstanceSessionViewObservation{}, placementclient.ClientInstanceResourceViewObservation{}, fmt.Errorf("native mobile Conversation is not initialized")
	}
	instances, err := placementclient.ObserveClientInstanceSessionView(
		placementclient.ClientInstanceSessionViewRequest{
			Owner: placementowner.Owner{
				Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
			},
			Instances: []placementclient.ClientInstanceSessionViewInstance{
				{
					InstanceID:   "client-mobile",
					ClientKind:   placementclient.ClientKindMobile,
					SessionIDs:   []string{*source.conversationID},
					ObservedAtMS: 200_500,
					Status:       "active",
				},
				{
					InstanceID:   "client-web",
					ClientKind:   placementclient.ClientKindWeb,
					SessionIDs:   []string{"conversation-hidden"},
					ObservedAtMS: 200_500,
					Status:       "idle",
				},
			},
		},
	)
	if err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, placementclient.ClientInstanceResourceViewObservation{}, err
	}
	resource := fixtureClientInstanceResourceView(placementowner.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	})
	resource.Instances = append([]placementclient.ClientInstanceSessionViewInstance(nil), instances.Instances...)
	if err := resource.Validate(); err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, placementclient.ClientInstanceResourceViewObservation{}, err
	}
	return instances, resource, nil
}

func (source *nativeMobileClientInstanceObservationSource) readOwnedClientInstanceSessionView(
	ctx context.Context,
	owner sessionOwner,
) (placementclient.ClientInstanceSessionViewObservation, error) {
	if ctx == nil {
		return placementclient.ClientInstanceSessionViewObservation{}, fmt.Errorf("native mobile session view requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementclient.ClientInstanceSessionViewObservation{}, err
	}
	session, _, err := source.views(owner)
	return session, err
}

func (source *nativeMobileClientInstanceObservationSource) readOwnedClientInstanceResourceView(
	ctx context.Context,
	owner sessionOwner,
) (placementclient.ClientInstanceResourceViewObservation, error) {
	if ctx == nil {
		return placementclient.ClientInstanceResourceViewObservation{}, fmt.Errorf("native mobile resource view requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementclient.ClientInstanceResourceViewObservation{}, err
	}
	_, resource, err := source.views(owner)
	return resource, err
}

// ReadOwnedDeviceInventoryV2 supplies the same bounded, lossless observation
// consumed by the explicit native cold-start candidate. The fixture is
// owner-derived from the verified bearer and remains display-only: it does
// not enroll or heartbeat a device, select capacity, reserve a target, or
// authorize execution.
func (source *nativeMobileClientInstanceObservationSource) readOwnedDeviceInventoryV2(
	ctx context.Context,
	owner sessionOwner,
) (placementinventory.SessionDeviceObservationInventoryV2, error) {
	if ctx == nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, fmt.Errorf("native mobile inventory requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	source.inventoryCalls++
	source.inventoryOwner = owner
	value := fixtureDeviceInventoryReadV2Value(placementowner.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	})
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(value); err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	return value, nil
}

// nativeMobileClientInstanceObservationRoutes wraps the ordinary test
// session surface and intercepts only the two explicit display candidates.
// Keeping this wrapper in a *_test.go file ensures the production constructor
// and Run server remain default-off.
type nativeMobileClientInstanceObservationRoutes struct {
	fallback  http.Handler
	session   http.Handler
	resource  http.Handler
	inventory http.Handler
	scheduler http.Handler
}

func (routes nativeMobileClientInstanceObservationRoutes) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	switch r.URL.EscapedPath() {
	case clientInstanceSessionViewCandidatePath:
		routes.session.ServeHTTP(w, r)
	case clientInstanceResourceViewCandidatePath:
		routes.resource.ServeHTTP(w, r)
	case deviceInventoryReadCandidateV2Path:
		routes.inventory.ServeHTTP(w, r)
	case schedulerSelectionPreviewPath:
		routes.scheduler.ServeHTTP(w, r)
	default:
		routes.fallback.ServeHTTP(w, r)
	}
}

func newNativeMobileClientInstanceObservationRoutes(
	fallback http.Handler,
	source *nativeMobileClientInstanceObservationSource,
	schedulerBackend conversationBackend,
) http.Handler {
	return nativeMobileClientInstanceObservationRoutes{
		fallback: fallback,
		session: newClientInstanceSessionViewCandidateRoutes(&clientInstanceSessionViewCandidateConfig{
			Enabled: true,
			Source:  source,
		}),
		resource: newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
			Enabled: true,
			Source:  source,
		}),
		inventory: newDeviceInventoryReadCandidateV2Routes(&deviceInventoryReadCandidateV2Config{
			Enabled: true,
			Source:  source,
		}),
		scheduler: newSchedulerSelectionPreviewRoutes(&schedulerSelectionPreviewConfig{
			Enabled:      true,
			Source:       source.schedulerPreviewSource(),
			PolicySource: source.schedulerPreviewSource(),
			Backend:      schedulerBackend,
			Now:          func(context.Context) (int64, error) { return 300_000, nil },
		}),
	}
}

func TestNativeMobileClientInstanceObservationRoutesServeOwnerBoundPair(t *testing.T) {
	identity, authenticator := newConversationTestIdentity(t)
	conversationID := "conversation-native"
	source := &nativeMobileClientInstanceObservationSource{conversationID: &conversationID}
	schedulerBackend := &fakeConversationBackend{runPage: runmodel.OwnedRunPage{
		ConversationID: conversationID,
		Runs: []runmodel.OwnedRunSummary{{
			RunID: "native-scheduler-run", PromptID: "native-scheduler-prompt",
			CreatedAtMS: 1, LatestSequence: 1, Status: "completed",
		}},
	}}
	routes := authenticator.Handler(newNativeMobileClientInstanceObservationRoutes(
		newAuthenticatedSessionRoutesWithObservationCandidates(nil, nil), source, schedulerBackend,
	))

	assertNativeMobileClientInstancePair(t, routes, identity, conversationID)
	wantOwner := assertNativeMobileInventoryOwnerBound(t, routes, identity, source)
	assertNativeMobileSchedulerOwnerBound(t, routes, identity, source, wantOwner)
}

func assertNativeMobileClientInstancePair(
	t *testing.T, routes http.Handler, identity *conversationTestIdentity, conversationID string,
) {
	t.Helper()
	sessionResponse := requestConversationAPI(t, routes, identity, http.MethodGet,
		clientInstanceSessionViewCandidatePath, clientInstanceSessionViewCandidateScope, "", "", "")
	if sessionResponse.Code != http.StatusOK {
		t.Fatalf("native session view status=%d body=%q", sessionResponse.Code, sessionResponse.Body.String())
	}
	var session placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal(sessionResponse.Body.Bytes(), &session); err != nil {
		t.Fatalf("decode native session view: %v", err)
	}
	if err := session.Validate(); err != nil {
		t.Fatalf("validate native session view: %v", err)
	}

	resourceResponse := requestConversationAPI(t, routes, identity, http.MethodGet,
		clientInstanceResourceViewCandidatePath, clientInstanceResourceViewCandidateScope, "", "", "")
	if resourceResponse.Code != http.StatusOK {
		t.Fatalf("native resource view status=%d body=%q", resourceResponse.Code, resourceResponse.Body.String())
	}
	var resource placementclient.ClientInstanceResourceViewObservation
	if err := json.Unmarshal(resourceResponse.Body.Bytes(), &resource); err != nil {
		t.Fatalf("decode native resource view: %v", err)
	}
	if err := resource.Validate(); err != nil {
		t.Fatalf("validate native resource view: %v", err)
	}
	if session.Owner != resource.Owner || len(session.Instances) != 2 ||
		session.Instances[0].InstanceID != "client-mobile" ||
		!containsString(session.Instances[0].SessionIDs, conversationID) ||
		session.Instances[0].ClientKind != placementclient.ClientKindMobile ||
		len(resource.Devices) != 1 || !resource.ReadOnly ||
		resource.Authority != (placementclient.ClientInstanceResourceViewAuthority{}) {
		t.Fatalf("native pair did not converge: session=%#v resource=%#v", session, resource)
	}
}

func assertNativeMobileInventoryOwnerBound(
	t *testing.T, routes http.Handler, identity *conversationTestIdentity,
	source *nativeMobileClientInstanceObservationSource,
) placementowner.Owner {
	t.Helper()
	inventoryResponse := requestConversationAPI(t, routes, identity, http.MethodGet,
		deviceInventoryReadCandidateV2Path, deviceInventoryReadCandidateScope, "", "", "")
	if inventoryResponse.Code != http.StatusOK {
		t.Fatalf("native inventory v2 status=%d body=%q", inventoryResponse.Code, inventoryResponse.Body.String())
	}
	var inventory placementinventory.SessionDeviceObservationInventoryV2
	if err := json.Unmarshal(inventoryResponse.Body.Bytes(), &inventory); err != nil {
		t.Fatalf("decode native inventory v2: %v", err)
	}
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(inventory); err != nil {
		t.Fatalf("validate native inventory v2: %v", err)
	}
	wantOwner := placementowner.Owner{
		Issuer: identity.issuer, Subject: "account-42", TenantID: "tenant-slate",
	}
	if source.inventoryCalls != 1 || source.inventoryOwner != (sessionOwner{
		Issuer: wantOwner.Issuer, Subject: wantOwner.Subject, TenantID: wantOwner.TenantID,
	}) || inventory.Owner != wantOwner || len(inventory.Devices) != 1 ||
		inventory.Devices[0].InstanceID != "runner-a" ||
		inventory.Devices[0].Device.DeviceID != "device-a" ||
		inventory.Devices[0].Device.Owner != wantOwner ||
		inventory.Devices[0].Device.ReservationState != "reserved" ||
		len(inventory.Devices[0].Device.GPUs) != 2 ||
		inventory.ExecutionAuthorized || inventory.ReservationCreated || inventory.DispatchPerformed {
		t.Fatalf("native inventory v2 owner/tuple/authority mismatch: source=%#v inventory=%#v", source, inventory)
	}

	return wantOwner
}

func assertNativeMobileSchedulerOwnerBound(
	t *testing.T, routes http.Handler, identity *conversationTestIdentity,
	source *nativeMobileClientInstanceObservationSource, wantOwner placementowner.Owner,
) {
	t.Helper()
	previewBody := `{"conversation_id":"conversation-native","run_id":"native-scheduler-run","attempt_id":"native-scheduler-attempt","requirements":{"os":"linux","architecture":"amd64","min_cpu_cores":1,"min_memory_bytes":1,"min_storage_bytes":1,"runtime":"go","gpu":{"required":false,"min_memory_bytes":0,"runtime":""},"data_residency_zones":["us-west"],"minimum_trust_zone":"untrusted","sandbox_floor":"process","concurrency_slots":1}}`
	previewResponse := requestConversationAPI(t, routes, identity, http.MethodPost,
		schedulerSelectionPreviewPath, schedulerSelectionPreviewScope, "application/json", "", previewBody)
	if previewResponse.Code != http.StatusOK {
		t.Fatalf("native scheduler preview status=%d body=%q", previewResponse.Code, previewResponse.Body.String())
	}
	var preview placementinventorypolicy.SchedulerSelectionPreviewObservation
	if err := json.Unmarshal(previewResponse.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode native scheduler preview: %v", err)
	}
	if err := preview.Validate(); err != nil {
		t.Fatalf("validate native scheduler preview: %v", err)
	}
	schedulerOwner := sessionOwner{Issuer: wantOwner.Issuer, Subject: wantOwner.Subject, TenantID: wantOwner.TenantID}
	if source.scheduler == nil || source.scheduler.inventoryCalls != 1 || source.scheduler.policyCalls != 1 ||
		source.scheduler.inventoryOwner != schedulerOwner || source.scheduler.policyOwner != schedulerOwner ||
		preview.Owner != wantOwner || preview.SelectedDeviceID == nil || *preview.SelectedDeviceID != "device-a" ||
		preview.SelectedInstanceID == nil || *preview.SelectedInstanceID != "runner-a" ||
		!preview.PreviewOnly || preview.Authority != (placementinventorypolicy.SchedulerSelectionPreviewAuthority{}) {
		t.Fatalf("native scheduler preview owner/tuple/authority mismatch: source=%#v preview=%#v", source.scheduler, preview)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
