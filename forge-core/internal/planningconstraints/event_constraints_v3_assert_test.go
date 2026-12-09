//go:build unix

package planningconstraints

import (
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/sourcealignedindex"
)

type eventV3NativeProofForTest struct {
	HTTP  eventV3ObservedSeal `json:"http"`
	Match struct {
		Edges []struct {
			ID       string `json:"edge_id"`
			Relation string `json:"relation"`
			Role     string `json:"role"`
			To       string `json:"to_node_id"`
		} `json:"edges"`
		Paths []struct {
			Distance int      `json:"distance"`
			EdgeIDs  []string `json:"edge_ids"`
			Target   string   `json:"target_node_id"`
		} `json:"paths"`
		Nodes []struct {
			NodeID    string                 `json:"node_id"`
			Endpoint  eventtopology.Endpoint `json:"endpoint"`
			Operation struct {
				Action string `json:"action"`
			} `json:"operation"`
		} `json:"nodes"`
	} `json:"event_match"`
	ReportSHA256 string `json:"report_sha256"`
}

func assertEventV3NativeProof(t *testing.T, request RequestV3, got eventV3ObservedProof) {
	t.Helper()
	impact := request.Planning.Impact
	bridge, err := sourcealignedindex.TraceHTTPEventBridge(impact.Index, sourcealignedindex.HTTPEventBridgeRequest{
		ProjectProduction: request.Planning.ProjectProduction, HTTPSelector: impact.Selector,
		RouteBindingPath: impact.BindingPath, RouteBindingSource: impact.BindingSource,
		AssociationPath: request.Event.AssociationPath, AssociationSource: request.Event.AssociationSource,
		Event: request.Event.Event,
	})
	if err != nil {
		t.Fatal(err)
	}
	var native eventV3NativeProofForTest
	if err := json.Unmarshal(bridge, &native); err != nil {
		t.Fatal(err)
	}
	if got.Bridge.ArtifactSHA256 != constraintsTestDigest(bridge) || got.Bridge.ReportSHA256 != native.ReportSHA256 ||
		len(native.Match.Paths) != 3 {
		t.Fatal("lost the raw/sealed trace binding or the intermediate native sender")
	}
	for _, consumer := range got.DeclaredConsumers {
		assertEventV3ConsumerWitness(t, native, consumer)
	}
	if got.DeclaredConsumers[0].DeclaredRole == got.DeclaredConsumers[1].DeclaredRole {
		t.Fatal("one receiver was counted twice")
	}
	assertEventV3PlanningHTTPBinding(t, request, native.HTTP.ArtifactSHA256)
}

func assertEventV3ConsumerWitness(t *testing.T, native eventV3NativeProofForTest, consumer eventV3ObservedConsumer) {
	t.Helper()
	const fixtureRoot = "docs/contracts/fixtures/event-impact-synthetic/"
	want := map[string]struct {
		app, file, operation string
		distance             int
	}{"payments": {"payments", "payments.json", "receiveOrder", 1}, "audit": {"audit", "audit.json", "receivePayment", 3}}
	chosen, found := want[consumer.DeclaredRole]
	if !found || consumer.Distance != chosen.distance || len(consumer.EdgeIDs) != chosen.distance || consumer.Status != "unknown" ||
		consumer.Endpoint != (eventtopology.Endpoint{ApplicationID: "urn:forgeos:fixture:" + chosen.app,
			Path: fixtureRoot + chosen.file, OperationID: chosen.operation}) {
		t.Fatalf("unsupported consumer or runtime claim: %+v", consumer)
	}
	var pathMatches, terminalMatches, targetMatches int
	for _, path := range native.Match.Paths {
		if path.Target == consumer.NodeID && path.Distance == consumer.Distance && slices.Equal(path.EdgeIDs, consumer.EdgeIDs) {
			pathMatches++
		}
	}
	for _, edge := range native.Match.Edges {
		if edge.ID == consumer.EdgeIDs[len(consumer.EdgeIDs)-1] && edge.To == consumer.NodeID &&
			edge.Relation == "declared_event_binding" && edge.Role == consumer.DeclaredRole {
			terminalMatches++
		}
	}
	for _, node := range native.Match.Nodes {
		if node.NodeID == consumer.NodeID && node.Endpoint == consumer.Endpoint && node.Operation.Action == "receive" {
			targetMatches++
		}
	}
	if pathMatches != 1 || terminalMatches != 1 || targetMatches != 1 {
		t.Fatal("consumer proof did not carry the exact native path, terminal binding and receive target")
	}
}

func assertEventV3PlanningHTTPBinding(t *testing.T, request RequestV3, bridgeHTTP string) {
	t.Helper()
	raw, err := changeplanning.BuildV2(request.Planning)
	if err != nil {
		t.Fatal(err)
	}
	var planner struct {
		Impact struct {
			EvidenceStatus string `json:"evidence_status"`
			PrescanSHA256  string `json:"prescan_wire_sha256"`
		} `json:"impact"`
	}
	if err := json.Unmarshal(raw, &planner); err != nil {
		t.Fatal(err)
	}
	if bridgeHTTP == "" || planner.Impact.EvidenceStatus != "source_bound_lexical_only" || planner.Impact.PrescanSHA256 != bridgeHTTP {
		t.Fatal("bridge proof and planning used different exact HTTP prescan bytes")
	}
}
