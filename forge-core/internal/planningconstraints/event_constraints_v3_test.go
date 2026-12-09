//go:build unix

package planningconstraints

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	eventV3ReportAPI    = "forgeos.governance.planning-control-constraints-preview/v3"
	eventV3SealDomain   = "forgeos.governance.planning-control-constraints-preview.v3\x00"
	eventV3ProofField   = "event_consumer_proof"
	eventV3ProofScope   = "selected_declared_receive_paths_only"
	eventV3NoTargetCode = "no_declared_receive_target_observed"
)

type eventV3ObservedSeal struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ReportSHA256   string `json:"report_sha256"`
}

type eventV3ObservedConsumer struct {
	DeclaredRole string                 `json:"declared_role"`
	Distance     int                    `json:"distance"`
	EdgeIDs      []string               `json:"edge_ids"`
	Endpoint     eventtopology.Endpoint `json:"endpoint"`
	NodeID       string                 `json:"node_id"`
	Status       string                 `json:"status"`
}

type eventV3ObservedProof struct {
	ActualConsumerStatus string                    `json:"actual_consumer_status"`
	Bridge               *eventV3ObservedSeal      `json:"bridge"`
	DeclaredConsumers    []eventV3ObservedConsumer `json:"declared_consumers"`
	DeliveryStatus       string                    `json:"delivery_status"`
	EventSupportStatus   string                    `json:"event_support_status"`
	RequiredEvidence     []string                  `json:"required_evidence"`
	Scope                string                    `json:"scope"`
	Status               string                    `json:"status"`
	UnknownReasonCodes   []string                  `json:"unknown_reason_codes"`
}

func TestEventConstraintsV3UsesReplayedDeclaredConsumerPaths(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	fixture := loadEventV3Inputs(t)
	raw, got := buildEventV3TestReport(t, fixture.request)
	if got.Status != "declared_cross_surface_paths_observed" || got.Scope != eventV3ProofScope ||
		got.Bridge == nil || len(got.DeclaredConsumers) != 2 || !eventV3FixedInvestigations(got.RequiredEvidence) ||
		!slices.Contains(got.UnknownReasonCodes, "runtime_event_delivery_not_observed") ||
		!slices.Contains(got.UnknownReasonCodes, "system_impact_not_established") {
		t.Fatalf("lost exact declared consumer obligations: %+v", got)
	}
	assertEventV3NativeProof(t, fixture.request, got)
	assertEventV3PriorWire(t, fixture.request.RequestV2, raw)

	// No graph observation is required to authorize this advisory projection.
	withoutGraph := fixture.request
	withoutGraph.Assessment.Graph = nil
	_, reduced := buildEventV3TestReport(t, withoutGraph)
	if reduced.Status != got.Status || reduced.Bridge == nil || *reduced.Bridge != *got.Bridge ||
		len(reduced.DeclaredConsumers) != len(got.DeclaredConsumers) {
		t.Fatal("an optional assessment graph changed the exact event-path evidence")
	}
}

func TestEventConstraintsV3WithoutSelectionKeepsKnownFloor(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	request := loadEventV3Inputs(t).request
	request.Event = nil
	raw, proof := buildEventV3TestReport(t, request)
	if proof.Status != "not_selected" || proof.Bridge != nil ||
		proof.DeclaredConsumers == nil || len(proof.DeclaredConsumers) != 0 ||
		proof.RequiredEvidence == nil || len(proof.RequiredEvidence) != 0 ||
		!slices.Equal(proof.UnknownReasonCodes, []string{"event_consumer_evidence_not_selected"}) {
		t.Fatalf("omission became a proof, applicability verdict or prior-floor change: %+v", proof)
	}
	assertEventV3PriorWire(t, request.RequestV2, raw)
}

func TestEventConstraintsV3UnmatchedHTTPStillRequiresInvestigation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	request := loadEventV3Inputs(t).request
	impact := *request.Planning.Impact
	// The capture still has the exact POST binding. Selecting GET cannot
	// make that declaration or its publish association witness another route.
	impact.Selector = sourcealignedindex.ContractOperation{Method: "GET", OperationID: "listTasks", Path: "/tasks"}
	request.Planning.Impact = &impact
	raw, proof := buildEventV3TestReport(t, request)
	if proof.Status != "unknown" || proof.Scope != eventV3ProofScope || proof.Bridge == nil ||
		proof.DeclaredConsumers == nil || len(proof.DeclaredConsumers) != 0 || !eventV3FixedInvestigations(proof.RequiredEvidence) ||
		!slices.Contains(proof.UnknownReasonCodes, eventV3NoTargetCode) ||
		!slices.Contains(proof.UnknownReasonCodes, "declared_native_http_call_not_observed") {
		t.Fatalf("incompatible exact association supplied an impact conclusion: %+v", proof)
	}
	assertEventV3PriorWire(t, request.RequestV2, raw)
}

func TestEventConstraintsV3RejectsStaleOpaqueWitnesses(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	fixture := loadEventV3Inputs(t)
	baseline := fixture.extended
	baseline.ProjectProduction = fixture.previousSource
	old := constraintsDecodeCapture(t, baseline.ProjectProduction)
	current := constraintsDecodeCapture(t, fixture.extended.ProjectProduction)
	if old.Snapshot.ProjectID != current.Snapshot.ProjectID || old.Snapshot.RunID != current.Snapshot.RunID ||
		old.EnvelopeSHA256 == current.EnvelopeSHA256 {
		t.Fatal("stale negative requires matching labels but different exact captures")
	}
	stale, err := sourcealignedindex.BuildExtended(baseline)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("planning witness", func(t *testing.T) {
		request := fixture.request
		impact := *request.Planning.Impact
		impact.Index = stale
		request.Planning.Impact, request.Assessment.Graph = &impact, nil
		assertEventV3Rejects(t, request)
	})
	t.Run("assessment graph", func(t *testing.T) {
		request := fixture.request
		request.Assessment.Graph = stale
		assertEventV3Rejects(t, request)
	})
	t.Run("no prescan", func(t *testing.T) {
		request := fixture.request
		request.Planning.Impact = nil
		assertEventV3Rejects(t, request)
	})
}

func TestEventConstraintsV3ReplayRejectsForgedAdvisoryBytes(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	request := loadEventV3Inputs(t).request
	raw, _ := buildEventV3TestReport(t, request)
	for _, mutation := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"invented route role", func(wire map[string]any) {
			proof := wire["obligations"].(map[string]any)[eventV3ProofField].(map[string]any)
			proof["declared_consumers"].([]any)[0].(map[string]any)["declared_role"] = "loyalty"
		}},
		{"invented authorization", func(wire map[string]any) { wire["execution_ready"] = true }},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			forged := decodeConstraintJSON(t, raw)
			mutation.edit(forged)
			if ReplayV3(resealFrontendForTest(t, forged, eventV3SealDomain), request) == nil {
				t.Fatal("re-sealed parent report supplied external proof")
			}
		})
	}
	if ReplayV3(append(bytes.Clone(raw), '\n'), request) == nil {
		t.Fatal("accepted noncanonical replay")
	}
}

func buildEventV3TestReport(t *testing.T, request RequestV3) ([]byte, eventV3ObservedProof) {
	t.Helper()
	raw, err := BuildV3(request)
	if err != nil || ReplayV3(raw, request) != nil {
		t.Fatalf("build or cold replay failed: %v", err)
	}
	decoded := decodeConstraintJSON(t, raw)
	if decoded["api_version"] != eventV3ReportAPI || decoded["requires_investigation"] != true ||
		decoded["execution_ready"] != false || decoded["g3_eligible"] != false ||
		decoded["authorization_decision"] != "none" || decoded["assessment_join_status"] != "not_performed" ||
		decoded["freshness_status"] != "unknown" || decoded["source_envelope_sha256"] != eventV3CaptureSeal {
		t.Fatal("source scope or authorization boundary changed")
	}
	if !bytes.Equal(raw, resealFrontendForTest(t, decoded, eventV3SealDomain)) {
		t.Fatal("report differs from independently reconstructed seal")
	}
	var observed struct {
		Obligations struct {
			Proof eventV3ObservedProof `json:"event_consumer_proof"`
		} `json:"obligations"`
	}
	if err := json.Unmarshal(raw, &observed); err != nil {
		t.Fatal(err)
	}
	if proof := observed.Obligations.Proof; proof.ActualConsumerStatus != "not_observed" ||
		proof.DeliveryStatus != "not_observed" || proof.EventSupportStatus != "unknown" {
		t.Fatal("declaration or omission became a runtime event observation")
	}
	return raw, observed.Obligations.Proof
}

func eventV3FixedInvestigations(got []string) bool {
	return slices.Equal(got, []string{
		"actual_consumer_identity", "delivery_observation", "idempotency", "observability",
		"ordering", "outbox", "registry_binding", "replay", "schema_compatibility",
	})
}

func assertEventV3PriorWire(t *testing.T, request RequestV2, v3 []byte) {
	t.Helper()
	v2, err := BuildV2(request)
	if err != nil {
		t.Fatal(err)
	}
	prior, newer := decodeConstraintJSON(t, v2), decodeConstraintJSON(t, v3)
	obligations := newer["obligations"].(map[string]any)
	if obligations["minimum_materiality"] != "L4" || obligations["minimum_workflow"] != "W3_systemic" ||
		obligations["effective_materiality"] != "unknown" {
		t.Fatal("event context weakened or resolved the known materiality floor")
	}
	delete(obligations, eventV3ProofField)
	newer["api_version"], newer["report_sha256"] = prior["api_version"], prior["report_sha256"]
	if !bytes.Equal(v2, canonicalConstraintJSON(t, newer)) || ReplayV3(v2, RequestV3{RequestV2: request}) == nil {
		t.Fatal("v3 rewrote the v2 constraints, materiality, authorization or inert topology")
	}
}

func assertEventV3Rejects(t *testing.T, request RequestV3) {
	t.Helper()
	if wire, err := BuildV3(request); err == nil || wire != nil {
		t.Fatal("invalid evidence yielded a constraints report")
	}
}
