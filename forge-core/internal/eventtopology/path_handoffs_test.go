package eventtopology

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/projectsnapshot"
)

const handoffTestPath = "contracts/explicit-handoffs.json"

func TestPathHandoffBindsExactSameAppReceiveToSend(t *testing.T) {
	pair := testHandoffPair()
	raw := testHandoffJSON(t, []pathHandoffPair{pair})
	spine := handoffTestEnvelope(raw)
	graph, err := projectPathHandoffs(spine, testHandoffDocs("receive", "send"), handoffTestPath, raw)
	if err != nil || len(graph.Edges) != 1 || len(graph.Nodes) != 2 || len(graph.Evidence.Checks) != 1 {
		t.Fatalf("expected exactly one proof-backed handoff: %+v, %v", graph, err)
	}
	proof, edge, check := graph.Evidence.Binding, graph.Edges[0], graph.Evidence.Checks[0]
	entry := spine.Snapshot.SourceManifest.Entries[0]
	if proof == nil || edge.Association != proof || proof.Path != handoffTestPath ||
		proof.Bytes != int64(len(raw)) || proof.StartByte != 0 || proof.EndByte != len(raw) ||
		proof.ContentSHA256 != rawDigest(raw) || proof.EntrySHA256 != entry.EntrySHA256 || proof.PathSHA256 != entry.PathSHA256 {
		t.Fatalf("handoff lost exact whole-file evidence: %+v", proof)
	}
	from, to := graph.Nodes[edge.FromNodeID], graph.Nodes[edge.ToNodeID]
	if graph.Evidence.Status != "captured_declaration" || graph.Evidence.SelectedPath != handoffTestPath ||
		from == nil || from.Endpoint != pair.From || from.Operation.Action != "receive" ||
		to == nil || to.Endpoint != pair.To || to.Operation.Action != "send" ||
		check.From != pair.From || check.To != pair.To || check.Status != "declared_match" ||
		check.EdgeID != edge.EdgeID || check.ReasonCode != "declared_application_handoff" ||
		edge.Relation != check.ReasonCode || edge.Role != "" {
		t.Fatal("handoff acquired unrelated or incomplete edge facts")
	}
	key := fmt.Sprintf(`{"from_node_id":%q,"to_node_id":%q}`, edge.FromNodeID, edge.ToNodeID)
	digest := sha256.Sum256([]byte("forgeos.governance.declared-application-handoff.identity.v1\x00" + key))
	if edge.EdgeID != "declared-application-handoff-"+hex.EncodeToString(digest[:]) {
		t.Fatal("handoff identity did not use its dedicated domain")
	}
}

func TestPathHandoffAbsenceNeverAddsAnEdge(t *testing.T) {
	raw := testHandoffJSON(t, []pathHandoffPair{testHandoffPair()})
	spine := handoffTestEnvelope(raw)
	for _, path := range []string{"", "contracts/missing-handoff.json", handoffTestPath} {
		if path == handoffTestPath {
			spine.Snapshot.SourceManifest.Entries[0].Kind = "tracked_absent"
		}
		graph, err := projectPathHandoffs(spine, testHandoffDocs("receive", "send"), path, nil)
		if err != nil || graph.Evidence.Binding != nil || graph.Evidence.Status != "unknown" ||
			graph.Evidence.SelectedPath != path || graph.Evidence.Checks == nil ||
			len(graph.Evidence.Checks) != 0 || graph.Edges == nil || len(graph.Edges) != 0 || len(graph.Nodes) != 0 {
			t.Fatalf("absence acquired positive evidence for %q: %+v, %v", path, graph, err)
		}
	}
}

func TestPathHandoffUnresolvedEndpointsAndDirectionsStayUnknown(t *testing.T) {
	for _, test := range []struct {
		from, to, reason string
	}{
		{"", "send", "handoff_source_operation_not_observed"},
		{"send", "send", "handoff_source_action_not_receive"},
		{"receive", "", "handoff_target_operation_not_observed"},
		{"receive", "receive", "handoff_target_action_not_send"},
	} {
		t.Run(test.reason, func(t *testing.T) {
			raw := testHandoffJSON(t, []pathHandoffPair{testHandoffPair()})
			graph, err := projectPathHandoffs(handoffTestEnvelope(raw), testHandoffDocs(test.from, test.to), handoffTestPath, raw)
			if err != nil || len(graph.Evidence.Checks) != 1 || len(graph.Edges) != 0 || len(graph.Nodes) != 0 {
				t.Fatalf("unresolved handoff was not preserved: %+v, %v", graph, err)
			}
			row := graph.Evidence.Checks[0]
			if graph.Evidence.Binding == nil || row.EdgeID != "" || row.ReasonCode != test.reason || row.Status != "unknown" {
				t.Fatalf("unresolved handoff evidence mismatch: %+v", row)
			}
		})
	}
}

func TestPathHandoffRejectsStaleOrNonRegularCapture(t *testing.T) {
	current := testHandoffJSON(t, []pathHandoffPair{testHandoffPair()})
	modified := bytes.Replace(current, []byte("submit"), []byte("reject"), 1)
	if bytes.Equal(modified, current) || len(modified) != len(current) {
		t.Fatal("test requires same-length modified source")
	}
	for _, test := range []struct {
		name, path string
		submitted  []byte
		mutate     func(*projectsnapshot.Envelope)
	}{
		{"same-length recapture", handoffTestPath, modified, nil},
		{"named regular without bytes", handoffTestPath, nil, nil},
		{"non-selected path", "other/handoffs.json", current, nil},
		{"not a JSON path", "contracts/explicit-handoffs.yaml", current, nil},
		{"unsafe path", "contracts/../contracts/explicit-handoffs.json", current, nil},
		{"unnamed payload", "", current, nil},
		{"symlink", handoffTestPath, current, func(e *projectsnapshot.Envelope) {
			e.Snapshot.SourceManifest.Entries[0].Kind = "symlink"
		}},
		{"ambiguous entry", handoffTestPath, current, func(e *projectsnapshot.Envelope) {
			entries := e.Snapshot.SourceManifest.Entries
			e.Snapshot.SourceManifest.Entries = append(entries, entries[0])
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			spine := handoffTestEnvelope(current)
			if test.mutate != nil {
				test.mutate(&spine)
			}
			requireHandoffFailure(t, spine, test.path, test.submitted)
		})
	}
}

func TestPathHandoffCanonicalShapeAndBounds(t *testing.T) {
	pair := testHandoffPair()
	valid := testHandoffJSON(t, []pathHandoffPair{pair})
	other := pair
	other.To.OperationID = "submitOther"
	crossApp := pair
	crossApp.To.ApplicationID = "urn:forgeos:unrelated"
	malformed := [][]byte{
		append(bytes.Clone(valid), '\n'),
		bytes.Replace(valid, []byte(`"handoffs":`), []byte(`"extra":false,"handoffs":`), 1),
		bytes.Replace(valid, []byte(`"from":`), []byte(`"\u0066rom":`), 1),
		bytes.Replace(valid, []byte(`"operation_id":"receiveStatus"`), []byte(`"operation_id":"receiveStatus","operation_id":"receiveStatus"`), 1),
		bytes.Replace(valid, []byte(pathHandoffAPI), []byte(registryAPI), 1),
		testHandoffJSON(t, nil),
		testHandoffJSON(t, []pathHandoffPair{crossApp}),
		testHandoffJSON(t, []pathHandoffPair{pair, pair}),
		testHandoffJSON(t, []pathHandoffPair{other, pair}),
		append(bytes.Clone(valid), bytes.Repeat([]byte{' '}, maxPathHandoffBytes)...),
	}
	pairs := make([]pathHandoffPair, maxPathHandoffPairs+1)
	for i := range pairs {
		pairs[i] = pair
		pairs[i].To.OperationID = fmt.Sprintf("submit%02d", i)
	}
	malformed = append(malformed, testHandoffJSON(t, pairs))
	for _, raw := range malformed {
		if bytes.Equal(raw, valid) {
			t.Fatal("adversarial fixture failed to change input")
		}
		requireHandoffFailure(t, handoffTestEnvelope(raw), handoffTestPath, raw)
	}
	for _, admitted := range [][]pathHandoffPair{{}, pairs[:maxPathHandoffPairs]} {
		raw := testHandoffJSON(t, admitted)
		graph, err := projectPathHandoffs(handoffTestEnvelope(raw), nil, handoffTestPath, raw)
		if err != nil || graph.Evidence.Binding == nil || len(graph.Evidence.Checks) != len(admitted) || len(graph.Edges) != 0 {
			t.Fatalf("bounded declaration without matching endpoint evidence: %+v, %v", graph, err)
		}
	}
}

func requireHandoffFailure(t *testing.T, spine projectsnapshot.Envelope, path string, raw []byte) {
	t.Helper()
	graph, err := projectPathHandoffs(spine, testHandoffDocs("receive", "send"), path, raw)
	if err == nil || graph.Evidence.Binding != nil || len(graph.Edges) != 0 || len(graph.Nodes) != 0 {
		t.Fatalf("invalid handoff emitted positive evidence: %+v, %v", graph, err)
	}
}

func testHandoffPair() pathHandoffPair {
	return pathHandoffPair{
		From: Endpoint{"urn:forgeos:orders", "receiveStatus", "contracts/orders.json"},
		To:   Endpoint{"urn:forgeos:orders", "submitNotification", "contracts/orders.json"},
	}
}

func testHandoffDocs(from, to string) map[string]attachedDocument {
	pair := testHandoffPair()
	operations := make([]apicontractlexical.AsyncOperation, 0, 2)
	if from != "" {
		operations = append(operations, apicontractlexical.AsyncOperation{OperationID: pair.From.OperationID, Action: from})
	}
	if to != "" {
		operations = append(operations, apicontractlexical.AsyncOperation{OperationID: pair.To.OperationID, Action: to})
	}
	return map[string]attachedDocument{pair.From.Path: {
		artifactSHA256: rawDigest([]byte("bound-document-artifact")),
		observation: apicontractlexical.AsyncObservation{
			Contract:   apicontractlexical.AsyncDocument{ApplicationID: pair.From.ApplicationID, Operations: operations},
			SourcePath: pair.From.Path, SourceContentSHA256: rawDigest([]byte("bound-document")),
		},
	}}
}

func testHandoffJSON(t *testing.T, pairs []pathHandoffPair) []byte {
	t.Helper()
	raw, err := json.Marshal(pathHandoffDocument{APIVersion: pathHandoffAPI, Handoffs: pairs})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func handoffTestEnvelope(raw []byte) projectsnapshot.Envelope {
	spine := registryEnvelope(raw)
	spine.Snapshot.ProjectID = "event-handoff-fixture"
	entry := &spine.Snapshot.SourceManifest.Entries[0]
	entry.Path = handoffTestPath
	entry.PathSHA256 = rawDigest([]byte(handoffTestPath))
	return spine
}
