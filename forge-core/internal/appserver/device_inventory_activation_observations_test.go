package appserver

import (
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementinventorypolicy "forgeos/forge-core/internal/deviceplacement/inventorypolicy"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"net/http"
	"testing"
)

func assertActivationLifecycleReadSurface(t *testing.T, handler http.Handler, identity *conversationTestIdentity, owner deviceidentity.Owner) {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodGet,
		lifecycleRegistryCandidatePath, lifecycleRegistryCandidateReadScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activated lifecycle registry status=%d body=%q", response.Code, response.Body.String())
	}
	var lifecycle lifecycleRegistryCandidateEnvelope
	if err := json.Unmarshal(response.Body.Bytes(), &lifecycle); err != nil {
		t.Fatalf("decode activated lifecycle registry: %v", err)
	}
	if lifecycle.Owner != owner || len(lifecycle.States) != 2 || lifecycle.SchemaVersion == "" {
		t.Fatalf("activated lifecycle registry=%#v", lifecycle)
	}
	response = requestConversationAPI(t, handler, identity, http.MethodPut,
		lifecycleRegistryCandidatePath, lifecycleRegistryCandidateReadScope,
		"application/json", "", `{"states":[]}`)
	if response.Code != http.StatusNotFound || response.Body.String() != string(notFoundBody) {
		t.Fatalf("activated lifecycle write status=%d body=%q", response.Code, response.Body.String())
	}
}

func assertActivationInventoryReadSurface(t *testing.T, handler http.Handler, identity *conversationTestIdentity, owner deviceidentity.Owner) {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodGet,
		deviceInventoryReadCandidatePath, deviceInventoryReadCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activated v1 status=%d body=%q", response.Code, response.Body.String())
	}
	var v1 placementsession.SessionDeviceObservationInventory
	if err := json.Unmarshal(response.Body.Bytes(), &v1); err != nil {
		t.Fatalf("decode activated v1: %v", err)
	}
	if err := placementsession.ValidateSessionDeviceObservationInventory(v1); err != nil {
		t.Fatalf("validate activated v1: %v", err)
	}
	if v1.Owner.Subject != owner.Subject || len(v1.Devices) != 2 ||
		v1.Devices[0].Device.DeviceID != "device-a" || v1.Devices[1].Device.DeviceID != "device-b" ||
		v1.ExecutionAuthorized || v1.ReservationCreated || v1.DispatchPerformed {
		t.Fatalf("activated v1 projection=%#v", v1)
	}

	response = requestConversationAPI(t, handler, identity, http.MethodGet,
		deviceInventoryReadCandidateV2Path, deviceInventoryReadCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activated v2 status=%d body=%q", response.Code, response.Body.String())
	}
	var v2 placementinventory.SessionDeviceObservationInventoryV2
	if err := json.Unmarshal(response.Body.Bytes(), &v2); err != nil {
		t.Fatalf("decode activated v2: %v", err)
	}
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(v2); err != nil {
		t.Fatalf("validate activated v2: %v", err)
	}
	if v2.Owner.Subject != owner.Subject || len(v2.Devices) != 2 ||
		v2.Devices[0].Device.DeviceID != "device-a" || v2.Devices[1].Device.DeviceID != "device-b" ||
		v2.ExecutionAuthorized || v2.ReservationCreated || v2.DispatchPerformed {
		t.Fatalf("activated v2 projection=%#v", v2)
	}
}

func assertActivationPlacementSurface(t *testing.T, handler http.Handler, identity *conversationTestIdentity, owner deviceidentity.Owner) {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodPost,
		devicePlacementRegistryCandidatePath, devicePlacementRegistryCandidateScope,
		"application/json", "", registryPlacementRequirementsBody(t))
	if response.Code != http.StatusOK {
		t.Fatalf("activated registry placement status=%d body=%q", response.Code, response.Body.String())
	}
	var placement placementinventorypolicy.PersistedInventoryPlacementV2Evaluation
	if err := json.Unmarshal(response.Body.Bytes(), &placement); err != nil {
		t.Fatalf("decode activated registry placement: %v", err)
	}
	if !validDevicePlacementRegistryCandidateResult(
		placement, sessionOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}, placement.EvaluatedAtMS,
	) || len(placement.Decisions) != 2 || placement.SelectedDeviceID != nil || placement.SelectedInstanceID != nil ||
		placement.Authority != (placementinventory.PersistedInventoryPlacementBatchAuthority{}) {
		t.Fatalf("activated registry placement=%#v", placement)
	}
}

func assertActivationClientInstanceViews(t *testing.T, handler http.Handler, identity *conversationTestIdentity, owner deviceidentity.Owner) {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodGet,
		clientInstanceSessionViewCandidatePath, clientInstanceSessionViewCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activated client-instance session view status=%d body=%q", response.Code, response.Body.String())
	}
	var sessionsView placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal(response.Body.Bytes(), &sessionsView); err != nil {
		t.Fatalf("decode activated client-instance session view: %v", err)
	}
	if err := sessionsView.Validate(); err != nil || sessionsView.Owner.Subject != owner.Subject || len(sessionsView.Instances) != 5 || !sessionsView.ReadOnly {
		t.Fatalf("activated client-instance session view=%#v err=%v", sessionsView, err)
	}
	response = requestConversationAPI(t, handler, identity, http.MethodGet,
		clientInstanceResourceViewCandidatePath, clientInstanceResourceViewCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("activated client-instance resource view status=%d body=%q", response.Code, response.Body.String())
	}
	var resourceView placementclient.ClientInstanceResourceViewObservation
	if err := json.Unmarshal(response.Body.Bytes(), &resourceView); err != nil {
		t.Fatalf("decode activated client-instance resource view: %v", err)
	}
	if err := resourceView.Validate(); err != nil || resourceView.Owner.Subject != owner.Subject || len(resourceView.Instances) != 5 || len(resourceView.Devices) != 2 || !resourceView.ReadOnly || resourceView.Authority.ExecutionAuthorized || resourceView.Authority.ReservationCreated || resourceView.Authority.DispatchPerformed {
		t.Fatalf("activated client-instance resource view=%#v err=%v", resourceView, err)
	}
}

func readActivationSessionView(t *testing.T, handler http.Handler, identity *conversationTestIdentity) placementclient.ClientInstanceSessionViewObservation {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodGet,
		clientInstanceSessionViewCandidatePath, clientInstanceSessionViewCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("session view status=%d body=%q", response.Code, response.Body.String())
	}
	var view placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode session view: %v", err)
	}
	if err := view.Validate(); err != nil {
		t.Fatalf("validate session view: %v", err)
	}
	return view
}

func readActivationResourceView(t *testing.T, handler http.Handler, identity *conversationTestIdentity) placementclient.ClientInstanceResourceViewObservation {
	t.Helper()
	response := requestConversationAPI(t, handler, identity, http.MethodGet,
		clientInstanceResourceViewCandidatePath, clientInstanceResourceViewCandidateScope, "", "", "")
	if response.Code != http.StatusOK {
		t.Fatalf("resource view status=%d body=%q", response.Code, response.Body.String())
	}
	var view placementclient.ClientInstanceResourceViewObservation
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode resource view: %v", err)
	}
	if err := view.Validate(); err != nil {
		t.Fatalf("validate resource view: %v", err)
	}
	return view
}
