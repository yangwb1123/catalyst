//go:build unix

package golexicalhttp

import (
	"bytes"
	"encoding/base64"
	"slices"
	"testing"

	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/graphsnapshot"
)

func TestTaskdComposedPathsAnchorToUnchangedADR0066(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	composite, producer := taskdComposite(t, material)
	base := checkTaskdBase(t, composite.viewCopy(), producer)
	trace, err := TraceComposite(composite, patchQuery())
	if err != nil || trace.Status != "lexical_paths_observed" || trace.Route == nil ||
		len(trace.Paths) != 6 || len(trace.TestReferences) != 2 {
		t.Fatalf("no complete lexical package/API/symbol/test link: %v", err)
	}
	if !slices.ContainsFunc(base.Nodes, func(node graphsnapshot.Node) bool {
		return node.NodeType == "package" && node.NodeID == trace.Route.PackageNodeID
	}) {
		t.Fatal("composite package is not an exact base node")
	}
	for _, ref := range trace.TestReferences {
		if !slices.ContainsFunc(base.Nodes, func(node graphsnapshot.Node) bool {
			return node.NodeType == "test" && node.NodeID == ref.TestSourceNodeID
		}) {
			t.Fatal("test reference has no exact base test-source-set")
		}
	}
	checkConnectedPaths(t, trace)
	checkTraceNames(t, trace)
	missing := patchQuery()
	missing.Method = "PUT"
	gap, err := TraceComposite(composite, missing)
	if err != nil || gap.Status != "unknown" || gap.Route != nil || len(gap.Paths) != 0 {
		t.Fatal("missing composition path was reported as known")
	}
}

func TestSameNamedInternalAndExternalTestsHaveSeparateGraphIdentities(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	const external = "examples/go-taskd/test/httpapi_external_test.go"
	raw := material[taskdHTTPTestPath]
	material[external] = bytes.Replace(raw, []byte("package test\n"), []byte("package test_test\n"), 1)
	if bytes.Equal(raw, material[external]) {
		t.Fatal("fixture did not split the declared test packages")
	}
	composite, producer := taskdComposite(t, material)
	view := composite.viewCopy()
	base := checkTaskdBase(t, view, producer)
	trace, err := TraceComposite(composite, patchQuery())
	if err != nil || trace.Status != "lexical_paths_observed" || len(trace.TestReferences) != 4 {
		t.Fatalf("same-directory test packages should retain both pairs of lexical requests: %+v, %v", trace.TestReferences, err)
	}
	checkConnectedPaths(t, trace)
	names := map[string]string{"test": taskdHTTPTestPath, "test_test": external}
	paired := pairedTestReferences(t, trace, base, names)
	left, right := paired["test"], paired["test_test"]
	if left.TestNodeID == right.TestNodeID || left.TestSourceNodeID == right.TestSourceNodeID ||
		left.ReferenceEdgeID == right.ReferenceEdgeID {
		t.Fatal("separate declared test packages were merged into one test, source set, or edge")
	}
}

func pairedTestReferences(t *testing.T, trace CompositeTrace, base graphsnapshot.Snapshot,
	paths map[string]string) map[string]OverlayTestReference {
	t.Helper()
	nodes := make(map[string]OverlayNode, len(trace.Nodes))
	for _, node := range trace.Nodes {
		nodes[node.NodeID] = node
	}
	result := make(map[string]OverlayTestReference)
	for _, ref := range trace.TestReferences {
		node := nodes[ref.TestNodeID]
		if node.NodeType != "test" || len(node.Components) != 4 || node.Components[3] != "TestPatchMissing404" {
			continue
		}
		name := node.Components[2]
		if want := paths[name]; want == "" || ref.Source.Path != want || result[name].TestNodeID != "" {
			t.Fatalf("unexpected or duplicate test package anchor: %v, %s", node.Components, ref.Source.Path)
		}
		if !slices.ContainsFunc(base.Nodes, func(n graphsnapshot.Node) bool {
			return n.NodeID == ref.TestSourceNodeID && n.IdentityProfileID == baseTestSetProfile &&
				slices.Equal(n.QualifiedNameComponents, node.Components[:3])
		}) {
			t.Fatalf("test %s does not anchor to its exact ADR-0066 test source set", name)
		}
		if !slices.ContainsFunc(trace.Edges, func(edge OverlayEdge) bool {
			return edge.EdgeID == ref.ReferenceEdgeID && edge.FromID == ref.TestNodeID &&
				edge.ToID == trace.Route.APINodeID && edge.Relation == "depends_on" &&
				edge.SourceRole == "test" && slices.Contains(edge.Evidence, ref.Source)
		}) {
			t.Fatalf("test %s lacks its independent lexical reference edge", name)
		}
		result[name] = ref
	}
	if len(result) != len(paths) {
		t.Fatalf("same-named tests were suppressed: %v", result)
	}
	return result
}

func checkTraceNames(t *testing.T, trace CompositeTrace) {
	t.Helper()
	nodes := make(map[string]OverlayNode)
	for _, node := range trace.Nodes {
		nodes[node.NodeID] = node
	}
	if !slices.ContainsFunc(trace.Nodes, func(node OverlayNode) bool {
		return node.IdentityProfile == "go-interface-method-declaration-lexical-v1" &&
			slices.Equal(node.Components[len(node.Components)-2:], []string{"svc", "Complete"})
	}) {
		t.Fatal("trace alone cannot identify the static Complete declaration")
	}
	for _, path := range trace.Paths {
		if nodes[path.TargetNodeID].NodeID == "" {
			t.Fatal("trace must carry overlay records for independently identifying path targets")
		}
	}
	for _, ref := range trace.TestReferences {
		if nodes[ref.TestNodeID].NodeType != "test" {
			t.Fatal("trace omitted a test declaration name and provenance")
		}
	}
}

func taskdComposite(t *testing.T, material map[string][]byte) (
	*CompositeProjection, *gopackagedependencyobservationproducer.Production,
) {
	t.Helper()
	source := captureBindFixture(t, "examples/go-taskd", material)
	bound, err := Bind(source.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	composite, err := Compose(extractTestProjection(t, bound))
	if err != nil {
		t.Fatal(err)
	}
	return composite, source
}

func checkTaskdBase(t *testing.T, view CompositeView,
	producer *gopackagedependencyobservationproducer.Production) graphsnapshot.Snapshot {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(view.BaseEnvelopeBase64URL)
	if err != nil {
		t.Fatal(err)
	}
	base, err := graphsnapshot.BuildTestSource(producer.GraphObservationJSON(), producer.GraphSHA256(),
		producer.Package().GraphObservation.Producer.RunID, view.ProjectID)
	if err != nil || !bytes.Equal(base.JSON(), raw) || view.BaseEnvelopeSHA256 != base.SHA256() ||
		view.BaseSnapshotSHA256 != base.SnapshotSHA256() || view.ADR0053ProductionSHA256 != producer.SHA256() {
		t.Fatalf("composition changed the frozen ADR-0066 base: %v", err)
	}
	if view.SystemKnowledgeStatus != "unknown" || view.FreshnessStatus != "unknown" ||
		view.EpistemicStatus != "derived" || len(view.OverlayCoverage) != 3 {
		t.Fatal("composition promoted lexical facts beyond supplied proofs")
	}
	return base.Envelope().Snapshot
}

func checkConnectedPaths(t *testing.T, trace CompositeTrace) {
	t.Helper()
	edges := make(map[string]OverlayEdge)
	for _, edge := range trace.Edges {
		if edge.Relation == "verified_by" || edge.Relation == "observed_by" || len(edge.Evidence) == 0 {
			t.Fatal("unsupported asserted verification or missing evidence")
		}
		edges[edge.EdgeID] = edge
	}
	for _, path := range trace.Paths {
		node := trace.Route.PackageNodeID
		for _, step := range path.Steps {
			edge, exists := edges[step.EdgeID]
			if !exists {
				t.Fatal("traversal step lacks an edge")
			}
			switch {
			case step.Direction == "forward" && edge.FromID == node:
				node = edge.ToID
			case step.Direction == "reverse" && edge.ToID == node:
				node = edge.FromID
			default:
				t.Fatal("traversal jumped fields rather than following a directed edge")
			}
		}
		if node != path.TargetNodeID {
			t.Fatal("traversal target is not connected")
		}
	}
}

func TestCompositeIDsAreStableAcrossSourceOffsetsAndRevisions(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	before, _ := taskdComposite(t, material)
	material[taskdServerPath] = append([]byte("// source offset changes\n"), material[taskdServerPath]...)
	after, _ := taskdComposite(t, material)
	a, b := before.viewCopy(), after.viewCopy()
	if a.BaseSnapshotSHA256 == b.BaseSnapshotSHA256 ||
		!slices.EqualFunc(a.OverlayNodes, b.OverlayNodes, func(a, b OverlayNode) bool {
			return a.NodeID == b.NodeID
		}) || !slices.EqualFunc(a.OverlayEdges, b.OverlayEdges, func(a, b OverlayEdge) bool {
		return a.EdgeID == b.EdgeID
	}) {
		t.Fatal("source movement either did not seal differently or changed stable IDs")
	}
}

func TestCompositeReplayRevalidatesBaseAndOverlayBytes(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	composite, source := taskdComposite(t, material)
	encoded, err := composite.JSON()
	if err != nil {
		t.Fatal(err)
	}
	files := sortedSourceMaterial(material)
	if _, err := ReplayComposite(encoded, source.ProductionJSON(), files, "taskd-example"); err != nil {
		t.Fatal(err)
	}
	mutations := [][2][]byte{
		{[]byte(`"source_role":"test"`), []byte(`"source_role":"compile"`)},
		{[]byte(composite.view.BaseSnapshotSHA256), bytes.Repeat([]byte{'0'}, 64)},
	}
	for _, change := range mutations {
		changed := bytes.Replace(encoded, change[0], change[1], 1)
		if bytes.Equal(changed, encoded) {
			t.Fatal("composed replay mutation did not change bytes")
		}
		if value, err := ReplayComposite(changed, source.ProductionJSON(), files, "taskd-example"); err == nil || value != nil {
			t.Fatal("composed replay trusted caller-supplied base or overlay metadata")
		}
	}
}

func TestComposedUnprovenMethodRetainsLiteralRegistrationEvidence(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	material[taskdServerPath] = []byte(modifySource(t, string(material[taskdServerPath]),
		"id, ok := parseID(r.URL.Path)",
		"alias := r\n alias.Method = http.MethodGet\n id, ok := parseID(r.URL.Path)"))
	composite, producer := taskdComposite(t, material)
	view := composite.viewCopy()
	base := checkTaskdBase(t, view, producer)
	trace, err := TraceComposite(composite, patchQuery())
	if err != nil || trace.Status != "unknown" || len(trace.Paths) != 0 || len(trace.MethodGaps) != 1 ||
		!slices.Contains(trace.Unknown, unprovenMethodPartition) {
		t.Fatalf("unproven method gap was ignored or promoted: %v", err)
	}
	gap := trace.MethodGaps[0]
	if !slices.ContainsFunc(base.Nodes, func(node graphsnapshot.Node) bool {
		return node.NodeType == "package" && node.NodeID == gap.PackageNodeID
	}) {
		t.Fatal("gap is not anchored to its real compile package")
	}
	assertExactSpan(t, material, gap.Gap.Registration.Source, "mux.HandleFunc(\"/tasks/\",")
	if view.OverlayCoverage[0].Status != "partial" ||
		!slices.Contains(view.OverlayCoverage[0].ReasonCodes, unprovenMethodPartition) {
		t.Fatal("API coverage did not disclose the lexical method gap")
	}
}
