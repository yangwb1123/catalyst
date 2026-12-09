package golexicalhttp

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func overlaySample(path string, start, end int) Evidence {
	return Evidence{Path: path, ContentSHA256: strings.Repeat("a", 64), StartByte: start, EndByte: end}
}

func TestOverlayRecordGroupsSourceDriftWithoutChangingNodeIdentity(t *testing.T) {
	first := overlaySample("b.go", 8, 11)
	earlier := overlaySample("a.go", 8, 11)
	moved := overlaySample("b.go", 25, 29)
	moved.ContentSHA256 = strings.Repeat("b", 64)
	components := []string{"example.org/app", ".", "main", "serve"}
	builder := newOverlayBuilder("stage1")
	node, err := builder.node("symbol", "go-package-function-lexical-v1", components, first, first)
	if err != nil {
		t.Fatal(err)
	}
	grouped, err := builder.node("symbol", "go-package-function-lexical-v1", components, moved, earlier)
	if err != nil || grouped != node {
		t.Fatalf("source changes altered node identity: %q != %q (%v)", grouped, node, err)
	}
	replay := newOverlayBuilder("stage1")
	id, err := replay.node("symbol", "go-package-function-lexical-v1", components, earlier, moved, first)
	if err != nil || id != node {
		t.Fatalf("evidence order altered stable identity: %q != %q (%v)", id, node, err)
	}
	checkOverlayNodeRecords(t, builder, replay, earlier, first, moved)
	components[3] = "changed by caller"
	checkOverlayNodeRecords(t, builder, replay, earlier, first, moved)
}

func checkOverlayNodeRecords(t *testing.T, builder, replay *overlayBuilder, want ...Evidence) {
	t.Helper()
	nodes, edges := builder.records()
	replayed, _ := replay.records()
	if len(nodes) != 1 || len(edges) != 0 || !slices.Equal(nodes[0].Evidence, want) ||
		!reflect.DeepEqual(nodes, replayed) || builder.proofsLeft != maxOverlayProofs-len(want) {
		t.Fatalf("unexpected records: %#v / %#v", nodes, edges)
	}
	nodes[0].Components[0] = "changed by consumer"
	nodes[0].Evidence[0].Path = "changed-by-consumer.go"
	current, _ := builder.records()
	if !reflect.DeepEqual(current, replayed) {
		t.Fatalf("consumer mutation affected retained records: %#v", current)
	}
}

func TestOverlayStableIDsFrameScopeProfileAndEdgeDiscriminator(t *testing.T) {
	first := newOverlayBuilder("stage1")
	second := newOverlayBuilder("stage2")
	proof := overlaySample("test.go", 0, 1)
	left := mustOverlayTestNode(t, first, "test-function-v1", []string{"ab", "c"}, proof)
	right := mustOverlayTestNode(t, first, "test-function-v1", []string{"a", "bc"}, proof)
	byProfile := mustOverlayTestNode(t, first, "test-function-v2", []string{"ab", "c"}, proof)
	byProject := mustOverlayTestNode(t, second, "test-function-v1", []string{"ab", "c"}, proof)
	if left == right || left == byProject || left == byProfile || left != overlayNodePrefix+framedOverlayTestID(
		overlayNodeDomain, "stage1", "test", "test-function-v1", "ab", "c",
	) {
		t.Fatal("missing component boundary or identity domain separation")
	}
	testOverlayDiscriminators(t, first, left, right, proof)
}

func testOverlayDiscriminators(t *testing.T, builder *overlayBuilder, from, to string, proof Evidence) {
	t.Helper()
	id := mustOverlayTestEdge(t, builder, from, to, "request1", proof, proof)
	shifted := overlaySample("test.go", 32, 34)
	grouped := mustOverlayTestEdge(t, builder, from, to, "request1", shifted)
	parallel := mustOverlayTestEdge(t, builder, from, to, "request2", shifted)
	if id != grouped || id == parallel || id != overlayEdgePrefix+framedOverlayTestID(
		overlayEdgeDomain, "stage1", from, to, "depends_on", "static_source", "test", "request1",
	) {
		t.Fatal("proofs should not affect edge identity; the discriminator should")
	}
	nodes, edges := builder.records()
	if len(nodes) != 3 || len(edges) != 2 || edges[0].EdgeID > edges[1].EdgeID {
		t.Fatalf("unexpected overlay inventory: %v nodes, %v", len(nodes), edges)
	}
	for _, edge := range edges {
		if edge.EdgeID == id && !slices.Equal(edge.Evidence, []Evidence{proof, shifted}) {
			t.Fatalf("edge proofs did not group and sort: %v", edge)
		}
	}
}

func TestOverlayBudgetsRejectBeforeRetainingAnyPartialRecord(t *testing.T) {
	builder := newOverlayBuilder("stage1")
	builder.nodesLeft, builder.edgesLeft, builder.proofsLeft = 1, 1, 2
	one := overlaySample("a.go", 1, 2)
	two := overlaySample("a.go", 2, 3)
	three := overlaySample("a.go", 3, 4)
	if _, err := builder.node("api", "mux-v1", []string{"route"}, one, two, three); err == nil {
		t.Fatal("excess proofs were accepted")
	}
	if len(builder.nodes) != 0 || len(builder.edges) != 0 || builder.proofsLeft != 2 || builder.nodesLeft != 1 {
		t.Fatal("failed batch partially consumed budget")
	}
	api, err := builder.node("api", "mux-v1", []string{"route"}, one)
	if err != nil {
		t.Fatal(err)
	}
	from := "graph-node-" + strings.Repeat("1", 64)
	edge := mustOverlayTestEdge(t, builder, from, api, "request", two)
	if again := mustOverlayTestEdge(t, builder, from, api, "request", two, two); edge != again {
		t.Fatal("duplicate exhausted a depleted budget")
	}
	if _, err := builder.node("test", "mux-v2", []string{"route"}, one); err == nil {
		t.Fatal("excess node was accepted")
	}
	if _, err := builder.edge(from, api, "depends_on", "static_source", "test", "new", two); err == nil {
		t.Fatal("excess edge was accepted")
	}
	if _, err := builder.node("api", "mux-v1", []string{"route"}, two); err == nil {
		t.Fatal("additional proof exceeded shared budget")
	}
	nodes, edges := builder.records()
	if len(nodes) != 1 || len(edges) != 1 || len(nodes[0].Evidence) != 1 || len(edges[0].Evidence) != 1 {
		t.Fatal("budget error published a partial record")
	}
}

func TestOverlayByteBudgetsRejectWithoutChangingProofInventory(t *testing.T) {
	builder := newOverlayBuilder("stage1")
	parts := []string{"route"}
	one := overlaySample("a.go", 1, 2)
	two := overlaySample("a.go", 2, 3)
	builder.identityBytesLeft = len("stage1") + len("api") + len("mux-v1") + len("route")
	builder.evidenceBytesLeft = len(one.Path) + len(one.ContentSHA256) + 16
	if _, err := builder.node("api", "mux-v1", parts, one, two); err == nil ||
		len(builder.nodes) != 0 || builder.evidenceBytesLeft == 0 {
		t.Fatal("rejected multi-proof batch consumed retained byte budget")
	}
	id, err := builder.node("api", "mux-v1", parts, one)
	if err != nil || builder.identityBytesLeft != 0 || builder.evidenceBytesLeft != 0 {
		t.Fatalf("exact byte budget did not bind: %v", err)
	}
	if repeated, err := builder.node("api", "mux-v1", parts, one); err != nil || repeated != id {
		t.Fatalf("an identical proof should remain admissible after exhausting capacity: %v", err)
	}
	if _, err := builder.node("api", "mux-v1", parts, two); err == nil {
		t.Fatal("fresh proof was admitted after exhausting the proof byte budget")
	}
	if _, err := builder.node("api", "mux-v2", parts, one); err == nil {
		t.Fatal("fresh identity was admitted after exhausting the identity byte budget")
	}
}

func TestOverlayRejectsInvalidShapeAndUnsupportedRelations(t *testing.T) {
	builder := newOverlayBuilder("stage1")
	proof := overlaySample("test.go", 0, 1)
	from := "graph-node-" + strings.Repeat("1", 64)
	to := overlayNodePrefix + strings.Repeat("2", 64)
	for _, key := range []overlayEdgeKey{
		{from, to, "verified_by", "verification", "test", "result"},
		{from, to, "calls", "runtime", "compile", "target"},
		{from, to, "exposes", "static_source", "test", "route"},
		{"unknown", to, "depends_on", "static_source", "test", "request"},
		{from, to, "depends_on", "static_source", "test", ""},
	} {
		if _, err := builder.edge(key.from, key.to, key.relation, key.axis, key.role, key.discriminator, proof); err == nil {
			t.Fatalf("bad identity accepted: %+v", key)
		}
	}
	if _, err := builder.node("test", "p", []string{"x"}); err == nil {
		t.Fatal("absent proof accepted")
	}
	proof.EndByte = proof.StartByte
	if _, err := builder.node("test", "p", []string{"x"}, proof); err == nil {
		t.Fatal("invalid source range accepted")
	}
}

func framedOverlayTestID(domain string, fields ...string) string {
	framed := append([]byte(domain), 0)
	framed = binary.AppendUvarint(framed, uint64(len(fields)))
	for _, field := range fields {
		framed = binary.AppendUvarint(framed, uint64(len(field)))
		framed = append(framed, field...)
	}
	digest := sha256.Sum256(framed)
	return hex.EncodeToString(digest[:])
}

func mustOverlayTestNode(t *testing.T, builder *overlayBuilder, profile string, components []string, proof Evidence) string {
	t.Helper()
	id, err := builder.node("test", profile, components, proof)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustOverlayTestEdge(t *testing.T, builder *overlayBuilder, from, to, discriminator string, proof ...Evidence) string {
	t.Helper()
	id, err := builder.edge(from, to, "depends_on", "static_source", "test", discriminator, proof...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
