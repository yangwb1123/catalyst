package appserver

import (
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	placementdispatch "forgeos/forge-core/internal/deviceplacement/dispatch"
	"forgeos/forge-core/internal/executionleaseregistry"
	"forgeos/forge-core/internal/runnertransport"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"net/http"
	"strings"
	"testing"
)

func TestRunnerTransportAdmissionRebindsVerifiedObservationToDurableLease(t *testing.T) {
	identity, authenticator := newConversationTestIdentity(t)
	owner := deviceidentity.Owner{Issuer: identity.issuer, Subject: "account-42", TenantID: "tenant-slate"}
	entry, sessions, backend := newRunnerAdmissionTestSession(t, owner)

	request := runnerTransportAdmissionTestRequest(t, owner, entry)
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/conversations/conversation-1/runs/run-1/runner-transport-admission/preview"
	response := requestConversationAPI(t, authenticator.Handler(sessions), identity, http.MethodPost,
		path, schedulerSelectionLeaseScope, "application/json", "", string(body))
	if response.Code != http.StatusOK {
		t.Fatalf("transport admission status=%d body=%q", response.Code, response.Body.String())
	}
	var observation placementdispatch.RunnerTransportAdmissionObservation
	if err := json.Unmarshal(response.Body.Bytes(), &observation); err != nil {
		t.Fatal(err)
	}
	if err := observation.Validate(); err != nil {
		t.Fatalf("transport admission observation invalid: %v", err)
	}
	if !observation.AdmissionReady || !observation.TransportBindingValid ||
		observation.LeaseEpoch != entry.Grant.Epoch || observation.TargetID != entry.InstanceID ||
		observation.Authority != (placementdispatch.RunnerTransportAdmissionAuthority{}) {
		t.Fatalf("transport admission observation=%#v", observation)
	}
	if strings.Contains(response.Body.String(), "fencing_token") ||
		strings.Contains(response.Body.String(), "argv") ||
		strings.Contains(response.Body.String(), "workspace_ref") {
		t.Fatalf("transport admission response leaked proof material: %q", response.Body.String())
	}
	backend.runPage.Runs = []runmodel.OwnedRunSummary{}
	response = requestConversationAPI(t, authenticator.Handler(sessions), identity, http.MethodPost,
		path, schedulerSelectionLeaseScope, "application/json", "", string(body))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"code":"not_found"`) {
		t.Fatalf("missing durable Run transport admission status=%d body=%q", response.Code, response.Body.String())
	}
}

func runnerTransportAdmissionTestRequest(
	t *testing.T, owner deviceidentity.Owner, entry executionleaseregistry.RegistryEntry,
) placementdispatch.RunnerTransportAdmissionRequest {
	t.Helper()
	transport := runnerTransportAdmissionObservation(t)
	command := runnerDispatchAdmissionIntent(t)
	return placementdispatch.RunnerTransportAdmissionRequest{
		Owner: ownerToPlacement(owner), ConversationID: "conversation-1", RunID: "run-1",
		AttemptID: "attempt-1", AttemptState: "accepted", Command: command,
		Lease: placementdispatch.RunnerDispatchAdmissionLease{
			TargetID: entry.InstanceID, Epoch: entry.Grant.Epoch,
			IssuedAtMS: entry.Grant.IssuedAtMS, ExpiresAtMS: entry.Grant.ExpiresAtMS,
			Current: true, Active: true,
		},
		Transport: transport, ExpectedPayloadSHA256: transport.PayloadSHA256, EvaluatedAtMS: 1,
	}
}

func runnerTransportAdmissionObservation(t *testing.T) runnertransport.Observation {
	t.Helper()
	path := placementdispatch.TransportPayloadBindingPath("runner-a")
	payload := []byte(`{"attempt_id":"attempt-1","command_id":"command-1","target_id":"runner-a"}`)
	const timestamp = int64(1_700_000_000)
	const nonce = "transport-admission-route-1"
	// secret-scan:ignore — deterministic HMAC fixture, never used outside this test.
	const secret = "runner-transport-admission-secret"
	signature, err := runnertransport.Sign(secret, "POST", path, timestamp, nonce, payload)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := runnertransport.Verify(secret, "POST", path, runnertransport.Envelope{
		TS: timestamp, Nonce: nonce, Sig: signature, Payload: json.RawMessage(payload),
	}, timestamp, runnertransport.NewReplayCache(4))
	if err != nil {
		t.Fatal(err)
	}
	return observation
}
