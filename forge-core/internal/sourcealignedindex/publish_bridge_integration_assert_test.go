//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
)

type publishBridgeObservedNode struct {
	Endpoint eventtopology.Endpoint `json:"endpoint"`
	NodeID   string                 `json:"node_id"`
}

type publishBridgeObservedEdge struct {
	EdgeID     string `json:"edge_id"`
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	ToNodeID   string `json:"to_node_id"`
}

func assertPublishBridgeProof(t *testing.T, request HTTPEventBridgeRequest, report httpEventBridgeWire) {
	t.Helper()
	capture := fixtureSpine(t, request.ProjectProduction)
	proof := report.Association
	if report.SourceEnvelopeSHA256 != capture.EnvelopeSHA256 ||
		report.SourceManifestSHA256 != capture.Snapshot.SourceManifestSHA256 ||
		report.SourceSnapshotSHA256 != capture.Snapshot.SnapshotSHA256 ||
		report.ProjectID != alignedProject || report.RunID != alignedRun ||
		proof.Path != request.AssociationPath || proof.StartByte != 0 ||
		proof.EndByte != len(request.AssociationSource) || proof.ContentSHA256 != digestBytes(request.AssociationSource) {
		t.Fatal("joined witness does not bind the exact shared capture and association preimage")
	}
	if !slices.ContainsFunc(capture.Snapshot.SourceManifest.Entries, func(entry projectsnapshot.Entry) bool {
		return entry.Path == proof.Path && entry.Kind == "regular" && entry.Bytes == proof.Bytes &&
			entry.ContentSHA256 != nil && *entry.ContentSHA256 == proof.ContentSHA256 &&
			entry.EntrySHA256 == proof.EntrySHA256 && entry.PathSHA256 == proof.PathSHA256
	}) {
		t.Fatal("association does not name an exact regular capture entry")
	}
	var declaration publishBridgeRecordedAssociation
	if err := json.Unmarshal(request.AssociationSource, &declaration); err != nil {
		t.Fatal(err)
	}
	prefix := report.HTTPPrefix
	if report.Bridge.FromNodeID != declaration.GoTarget.NodeID ||
		report.Bridge.ToNodeID != report.EventMatch.SeedNodeID ||
		report.Bridge.Relation != "declared_publish_association" ||
		prefix.TargetNodeID != report.Bridge.FromNodeID || len(prefix.Steps) != 3 {
		t.Fatal("publish edge did not connect the exact selected source call to its event seed")
	}
	for i, want := range []string{"declared_route_binding", "implements", "calls"} {
		if prefix.Steps[i].Relation != want {
			t.Fatal("combined report rewrote a native HTTP edge's semantics")
		}
	}
	step := prefix.Steps[2]
	if step.EdgeID != declaration.GoCallEdgeID || step.Direction != "forward" ||
		prefix.Steps[1].Direction != "reverse" || !slices.Contains(step.SourceRanges, impactEvidence(declaration.GoTarget.Definition)) {
		t.Fatal("bridge target lost its direct call or exact Go definition range")
	}
	value := marshalPublishBridgeTest(t, map[string]string{
		"association_path": proof.Path, "association_raw_sha256": proof.ContentSHA256,
		"from_node_id": report.Bridge.FromNodeID, "project_id": report.ProjectID, "to_node_id": report.Bridge.ToNodeID,
	})
	const identityDomain = "forgeos.governance.declared-publish-association.identity.v1\x00"
	if report.Bridge.EdgeID != "declared-publish-association-"+digestBytes(append([]byte(identityDomain), value...)) {
		t.Fatal("cross-surface identity did not derive from its exact independent association domain")
	}
}

func assertPublishBridgeNativeReports(t *testing.T, fixture publishBridgeIntegrationFixture, report httpEventBridgeWire) {
	t.Helper()
	httpRaw, err := TraceContractImpact(fixture.Index, publishBridgeHTTPQuery(fixture.Bridge))
	if err != nil {
		t.Fatal(err)
	}
	http := readImpactTestWire(t, httpRaw)
	if report.HTTP.ArtifactSHA256 != digestBytes(httpRaw) || report.HTTP.ReportSHA256 != http.ReportSHA256 ||
		!slices.ContainsFunc(http.Paths, func(path impactPath) bool {
			return path.TargetNodeID == report.HTTPPrefix.TargetNodeID &&
				bytes.Equal(marshalPublishBridgeTest(t, path), marshalPublishBridgeTest(t, report.HTTPPrefix))
		}) {
		t.Fatal("HTTP source digest, native seal or exact prefix differs from replayed contributor")
	}
	input := fixture.Bridge.Event
	eventRaw, err := eventtopology.TraceDeclaredEventPaths(eventtopology.DeclaredPathRequest{
		ProjectProduction: fixture.Bridge.ProjectProduction, Documents: input.Documents, Routes: input.Routes,
		HandoffPath: input.HandoffPath, HandoffSource: input.HandoffSource, Seeds: input.Seeds,
	})
	if err != nil {
		t.Fatal(err)
	}
	var event struct {
		Edges        []json.RawMessage `json:"edges"`
		Nodes        []json.RawMessage `json:"nodes"`
		ReportSHA256 string            `json:"report_sha256"`
	}
	if err := json.Unmarshal(eventRaw, &event); err != nil {
		t.Fatal(err)
	}
	if report.Event.ArtifactSHA256 != digestBytes(eventRaw) || report.Event.ReportSHA256 != event.ReportSHA256 {
		t.Fatal("combined report collapsed exact native event artifact and report seals")
	}
	assertPublishBridgeSubset(t, report.EventMatch.Edges, event.Edges)
	assertPublishBridgeSubset(t, report.EventMatch.Nodes, event.Nodes)
}

func assertPublishBridgeSubset(t *testing.T, picked, native []json.RawMessage) {
	t.Helper()
	for _, row := range picked {
		if !slices.ContainsFunc(native, func(candidate json.RawMessage) bool { return bytes.Equal(row, candidate) }) {
			t.Fatal("bridge fabricated a native suffix node or edge")
		}
	}
}

func assertPublishBridgeSuffix(t *testing.T, match *eventPublishMatch, audit bool, depth int) {
	t.Helper()
	if match == nil || len(match.Paths) != depth || len(match.Edges) != depth || len(match.Nodes) != depth+1 {
		t.Fatalf("unexpected declared suffix size for depth %d, audit=%v: %+v", depth, audit, match)
	}
	nodes := make(map[string]eventtopology.Endpoint, len(match.Nodes))
	for _, raw := range match.Nodes {
		var node publishBridgeObservedNode
		if err := json.Unmarshal(raw, &node); err != nil {
			t.Fatal(err)
		}
		nodes[node.NodeID] = node.Endpoint
	}
	if nodes[match.SeedNodeID].ApplicationID != publishBridgeOrdersApp ||
		nodes[match.SeedNodeID].OperationID != "publishOrder" {
		t.Fatal("downstream replay was not rooted in the exact selected order publisher")
	}
	edges := make(map[string]publishBridgeObservedEdge, len(match.Edges))
	for _, raw := range match.Edges {
		var edge publishBridgeObservedEdge
		if err := json.Unmarshal(raw, &edge); err != nil {
			t.Fatal(err)
		}
		edges[edge.EdgeID] = edge
	}
	foundAudit := false
	for _, path := range match.Paths {
		last := assertPublishBridgeConnectedPath(t, match.SeedNodeID, path, edges)
		if nodes[last].ApplicationID == publishBridgeAuditApp && nodes[last].OperationID == "receivePayment" {
			foundAudit = true
			if len(path.EdgeIDs) != 3 || edges[path.EdgeIDs[1]].Relation != "declared_application_handoff" {
				t.Fatal("Audit witness bypassed the explicit intermediate payment handoff")
			}
		}
	}
	if foundAudit != audit {
		t.Fatalf("end-to-end Audit path presence was %v, wanted %v", foundAudit, audit)
	}
}

func assertPublishBridgeConnectedPath(t *testing.T, seed string, path eventPublishPath, edges map[string]publishBridgeObservedEdge) string {
	t.Helper()
	current := seed
	for _, id := range path.EdgeIDs {
		edge := edges[id]
		if edge.EdgeID != id || edge.FromNodeID != current {
			t.Fatal("selected suffix refers to a detached or unoriented edge")
		}
		current = edge.ToNodeID
	}
	if path.Distance != len(path.EdgeIDs) || current != path.TargetNodeID {
		t.Fatal("suffix path lost its exact native distance or target")
	}
	return current
}

func checkPublishBridgeReSeal(t *testing.T, original []byte, fixture publishBridgeIntegrationFixture) {
	t.Helper()
	assertOverlayCompactJSON(t, original)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(original, &fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, sealPublishBridgeFields(t, fields)) {
		t.Fatal("native combined report has an incorrect canonical seal")
	}
	fields["g3_eligible"] = json.RawMessage(`true`)
	if ReplayHTTPEventBridge(sealPublishBridgeFields(t, fields), fixture.Extended, fixture.Bridge) == nil {
		t.Fatal("re-sealed G3 eligibility was trusted")
	}
	fields["g3_eligible"] = json.RawMessage(`false`)
	var match map[string]json.RawMessage
	if err := json.Unmarshal(fields["event_match"], &match); err != nil {
		t.Fatal(err)
	}
	match["paths"] = json.RawMessage(`[]`)
	fields["event_match"] = jsonFields(t, match)
	if ReplayHTTPEventBridge(sealPublishBridgeFields(t, fields), fixture.Extended, fixture.Bridge) == nil ||
		ReplayHTTPEventBridge(append(bytes.Clone(original), '\n'), fixture.Extended, fixture.Bridge) == nil {
		t.Fatal("replay accepted a re-sealed omitted path or noncanonical suffix")
	}
}

func sealPublishBridgeFields(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	const bridgeDomain = "forgeos.governance.source-bound-http-event-impact-paths.v1\x00"
	fields["report_sha256"] = json.RawMessage(`""`)
	sum := digestBytes(append([]byte(bridgeDomain), jsonFields(t, fields)...))
	fields["report_sha256"] = json.RawMessage(`"` + sum + `"`)
	return jsonFields(t, fields)
}
