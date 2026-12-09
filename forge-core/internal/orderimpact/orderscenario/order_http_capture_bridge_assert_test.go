package orderscenario

import (
	"encoding/hex"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

type orderHTTPBridgeReport struct {
	APIVersion            string                        `json:"api_version"`
	Association           *orderHTTPBridgeProof         `json:"association"`
	Atomic                *bool                         `json:"atomic"`
	Authority             string                        `json:"authority"`
	Bridge                *orderHTTPBridgeEdge          `json:"bridge"`
	Canonicalization      string                        `json:"canonicalization"`
	DeliveryStatus        string                        `json:"delivery_status"`
	Event                 orderHTTPBridgeNativeIdentity `json:"event"`
	EventMatch            *orderHTTPBridgeEventMatch    `json:"event_match"`
	FreshnessStatus       string                        `json:"freshness_status"`
	G3Eligible            *bool                         `json:"g3_eligible"`
	HTTP                  orderHTTPBridgeNativeIdentity `json:"http"`
	HTTPPrefix            *orderHTTPTracePath           `json:"http_prefix"`
	ProjectID             string                        `json:"project_id"`
	ReportSHA256          string                        `json:"report_sha256"`
	RequiresInvestigation bool                          `json:"requires_investigation"`
	RunID                 string                        `json:"run_id"`
	SourceEnvelopeSHA256  string                        `json:"source_envelope_sha256"`
	SourceManifestSHA256  string                        `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string                        `json:"source_snapshot_sha256"`
	SystemImpactStatus    string                        `json:"system_impact_status"`
	TraceStatus           string                        `json:"trace_status"`
	Unknown               []string                      `json:"unknown_reason_codes"`
}

type orderHTTPBridgeProof struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	StartByte     int    `json:"start_byte"`
}

type orderHTTPBridgeNativeIdentity struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ReportSHA256   string `json:"report_sha256"`
}

type orderHTTPBridgeEdge struct {
	Association *orderHTTPBridgeProof `json:"association"`
	EdgeID      string                `json:"edge_id"`
	FromNodeID  string                `json:"from_node_id"`
	Relation    string                `json:"relation"`
	Role        string                `json:"role"`
	ToNodeID    string                `json:"to_node_id"`
}

type orderHTTPBridgeEventMatch struct {
	Edges []orderHTTPBridgeEdge        `json:"edges"`
	Nodes []orderSourceBindingEndpoint `json:"nodes"`
	Paths []struct {
		Distance     int      `json:"distance"`
		EdgeIDs      []string `json:"edge_ids"`
		TargetNodeID string   `json:"target_node_id"`
	} `json:"paths"`
	SeedNodeID string `json:"seed_node_id"`
}

func assertOrderHTTPBridge(t *testing.T, raw []byte, request sourcealignedindex.HTTPEventBridgeRequest, envelope string, direct orderHTTPDirectPath) {
	t.Helper()
	report := readOrderHTTPBridgeReport(t, raw)
	assertOrderHTTPBridgeUnknown(t, report, "")
	if report.TraceStatus != "declared_cross_surface_paths_observed" || report.Bridge == nil || report.EventMatch == nil {
		t.Fatalf("bridge omitted the declared cross-surface path: %s", raw)
	}
	if report.HTTPPrefix == nil || !reflect.DeepEqual(*report.HTTPPrefix, direct.Path) {
		t.Fatalf("bridge rewrote the exact native HTTP call path: got %+v, want %+v", report.HTTPPrefix, direct.Path)
	}
	edge := report.Bridge
	const edgePrefix = "declared-publish-association-"
	if !strings.HasPrefix(edge.EdgeID, edgePrefix) || !orderHTTPBridgeHash(strings.TrimPrefix(edge.EdgeID, edgePrefix)) ||
		edge.Relation != "declared_publish_association" || edge.FromNodeID != direct.Path.TargetNodeID ||
		edge.ToNodeID != report.EventMatch.SeedNodeID || edge.ToNodeID == "" {
		t.Fatalf("publish association is not the exact forward Go-callee to AsyncAPI-sender link: %+v", edge)
	}
	spine := assertOrderHTTPBridgeSpine(t, request.ProjectProduction, report, envelope)
	assertOrderHTTPBridgeProof(t, spine, report.Association, request.AssociationPath, request.AssociationSource)
	assertOrderHTTPBridgeEvent(t, spine, request.Event, report.EventMatch)
}

func assertMissingOrderHTTPBridge(t *testing.T, raw []byte, reason string) {
	t.Helper()
	report := readOrderHTTPBridgeReport(t, raw)
	assertOrderHTTPBridgeUnknown(t, report, reason)
	if report.TraceStatus != "unknown" || report.Bridge != nil || report.HTTPPrefix != nil || report.EventMatch != nil ||
		(reason == "explicit_publish_association_not_observed" && report.Association != nil) {
		t.Fatalf("missing %s still licensed a cross-surface path: %s", reason, raw)
	}
}

func readOrderHTTPBridgeReport(t *testing.T, raw []byte) orderHTTPBridgeReport {
	t.Helper()
	var report orderHTTPBridgeReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.APIVersion != "forgeos.governance.source-bound-http-event-impact-paths/v1" ||
		report.Canonicalization != "forgeos.canonical-json/v1" || report.Authority != "none" ||
		report.Atomic == nil || *report.Atomic || report.G3Eligible == nil || *report.G3Eligible ||
		report.DeliveryStatus != "not_observed" || report.FreshnessStatus != "unknown" ||
		report.SystemImpactStatus != "unknown" || !report.RequiresInvestigation {
		t.Fatalf("declared bridge drifted outside its non-runtime, non-authoritative scope: %s", raw)
	}
	for _, hash := range []string{report.ReportSHA256, report.HTTP.ArtifactSHA256, report.HTTP.ReportSHA256,
		report.Event.ArtifactSHA256, report.Event.ReportSHA256} {
		if !orderHTTPBridgeHash(hash) {
			t.Fatalf("bridge is missing a native report or artifact identity: %s", raw)
		}
	}
	return report
}

func assertOrderHTTPBridgeUnknown(t *testing.T, report orderHTTPBridgeReport, reason string) {
	t.Helper()
	want := []string{"runtime_event_delivery_not_observed", "system_impact_not_established"}
	if reason != "" {
		want = append(want, reason)
	}
	slices.Sort(want)
	if !slices.Equal(report.Unknown, want) {
		t.Fatalf("bridge advisory exclusions = %v, want %v", report.Unknown, want)
	}
}

func assertOrderHTTPBridgeSpine(t *testing.T, production []byte, report orderHTTPBridgeReport, envelope string) projectsnapshot.Envelope {
	t.Helper()
	captured, err := projectsnapshot.Decode(production)
	if err != nil {
		t.Fatal(err)
	}
	spine := captured.Envelope()
	if report.SourceEnvelopeSHA256 != envelope || envelope != spine.EnvelopeSHA256 ||
		report.SourceManifestSHA256 != spine.Snapshot.SourceManifestSHA256 ||
		report.SourceSnapshotSHA256 != spine.Snapshot.SnapshotSHA256 ||
		report.ProjectID != spine.Snapshot.ProjectID || report.RunID != spine.Snapshot.RunID {
		t.Fatalf("bridge did not retain the exact shared project capture: %+v", report)
	}
	return spine
}

func assertOrderHTTPBridgeProof(t *testing.T, spine projectsnapshot.Envelope, proof *orderHTTPBridgeProof, path string, raw []byte) {
	t.Helper()
	for _, entry := range spine.Snapshot.SourceManifest.Entries {
		if entry.Path != path {
			continue
		}
		digest := orderSourceDigest(raw)
		want := orderHTTPBridgeProof{Bytes: int64(len(raw)), ContentSHA256: digest, EndByte: len(raw),
			EntrySHA256: entry.EntrySHA256, Path: path, PathSHA256: entry.PathSHA256}
		if entry.Kind != "regular" || entry.ContentSHA256 == nil || *entry.ContentSHA256 != digest ||
			entry.Bytes != want.Bytes || proof == nil || *proof != want {
			t.Fatalf("declaration proof for %s = %+v, want exact captured bytes %+v", path, proof, want)
		}
		return
	}
	t.Fatalf("declaration path %s is absent from the shared capture", path)
}

func assertOrderHTTPBridgeEvent(t *testing.T, spine projectsnapshot.Envelope, event sourcealignedindex.EventBridgeInput, match *orderHTTPBridgeEventMatch) {
	t.Helper()
	sender := orderSourceEndpoint("orders")
	if len(event.Seeds) != 1 || event.Seeds[0] != sender || len(event.Routes) != 1 || event.Routes[0].Sender != sender {
		t.Fatal("test did not select the exact synthetic Orders send declaration")
	}
	if len(match.Nodes) != 3 || len(match.Edges) != 2 || len(match.Paths) != 2 {
		t.Fatalf("bridge suffix must contain exactly Orders, Inventory, and Payment: %+v", match)
	}
	nodes := map[string]eventtopology.Endpoint{}
	roles := map[string]bool{"inventory": true, "payment": true}
	for _, node := range match.Nodes {
		if node.NodeID == "" || nodes[node.NodeID] != (eventtopology.Endpoint{}) {
			t.Fatalf("ambiguous native event node: %+v", node)
		}
		nodes[node.NodeID] = node.Endpoint
		assertOrderHTTPBridgeEventNode(t, event.Documents, node, node.NodeID == match.SeedNodeID)
	}
	for _, edge := range match.Edges {
		if !roles[edge.Role] || nodes[match.SeedNodeID] != sender || nodes[edge.ToNodeID] != orderSourceEndpoint(edge.Role) {
			t.Fatalf("unexpected or duplicated downstream role, including Audit: %+v", edge)
		}
		delete(roles, edge.Role)
		assertOrderHTTPBridgeEventEdge(t, spine, event.Routes[0], match, edge)
	}
}

func assertOrderHTTPBridgeEventNode(t *testing.T, documents []eventtopology.DocumentSource, node orderSourceBindingEndpoint, seed bool) {
	t.Helper()
	action := "receive"
	if seed {
		action = "send"
	}
	for _, document := range documents {
		if document.Path == node.Endpoint.Path && node.SourceContentSHA256 == orderSourceDigest(document.Source) &&
			node.Operation.Action == action && node.Operation.OperationID == node.Endpoint.OperationID &&
			node.Operation.MessageName == orderSourceEventName && node.Operation.ChannelAddress == orderSourceChannel {
			return
		}
	}
	t.Fatalf("node does not match its exact OrderStatusChanged source document and operation: %+v", node)
}

func assertOrderHTTPBridgeEventEdge(t *testing.T, spine projectsnapshot.Envelope, route eventtopology.DeclaredRouteInput, match *orderHTTPBridgeEventMatch, edge orderHTTPBridgeEdge) {
	t.Helper()
	if edge.EdgeID == "" || edge.FromNodeID != match.SeedNodeID || edge.Relation != "declared_event_binding" {
		t.Fatalf("suffix did not follow the native declaration from the sender: %+v", edge)
	}
	assertOrderHTTPBridgeProof(t, spine, edge.Association, route.RegistryPath, route.RegistrySource)
	matches := 0
	for _, path := range match.Paths {
		if path.Distance == 1 && slices.Equal(path.EdgeIDs, []string{edge.EdgeID}) && path.TargetNodeID == edge.ToNodeID {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("want one exact, distance-one path to %s through %s; got %d", edge.Role, edge.EdgeID, matches)
	}
}

func orderHTTPBridgeHash(raw string) bool {
	decoded, err := hex.DecodeString(raw)
	return err == nil && len(decoded) == 32 && raw == strings.ToLower(raw)
}
