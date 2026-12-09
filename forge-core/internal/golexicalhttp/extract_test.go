//go:build unix

package golexicalhttp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func patchQuery() Query {
	return Query{
		ConstructorPackage: "example/taskd/internal/httpapi", ConstructorName: "New",
		Method: "PATCH", MuxPattern: "/tasks/",
	}
}

func TestTaskdSourceToPatchMethodAndTestReferencesEndToEnd(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	production := captureBindFixture(t, "examples/go-taskd", material)
	source, err := Bind(production.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	projection := extractTestProjection(t, source)
	view := projection.snapshotCopy()
	if len(view.Routes) != 5 || view.ProjectID != "taskd-example" ||
		view.ProductionSHA256 != production.SHA256() {
		t.Fatalf("unexpected lexical route projection: %+v", view)
	}
	trace, err := Trace(projection, patchQuery())
	if err != nil || trace.Status != "lexical_route_observed" || trace.Route == nil ||
		trace.Route.Handler.Name != "item" || len(trace.TestLinks) != 2 {
		t.Fatalf("no exact PATCH lexical route and two test refs: %+v; %v", trace, err)
	}
	assertPatchEvidence(t, trace, material)
	again := extractTestProjection(t, source)
	first, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	second, err := json.Marshal(again.snapshotCopy())
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("same material did not produce exact deterministic lexical bytes: %v", err)
	}
	view.Routes[0].Calls[0].Use.Path = "mutated"
	fresh, err := json.Marshal(projection.snapshotCopy())
	if err != nil || !bytes.Equal(first, fresh) {
		t.Fatal("public view mutated the underlying projection")
	}
}

func assertPatchEvidence(t *testing.T, trace TraceResult, material map[string][]byte) {
	t.Helper()
	route := trace.Route
	assertExactSpan(t, material, route.Registration, "mux.HandleFunc(\"/tasks/\",")
	assertExactSpan(t, material, route.Branch, "case http.MethodPatch:")
	for _, call := range route.Calls {
		if call.Declaration.Kind != "interface_method" {
			continue
		}
		if call.Declaration.Receiver != "svc" || call.Declaration.Name != "Complete" {
			t.Fatalf("unexpected interface method target: %+v", call.Declaration)
		}
		assertExactSpan(t, material, call.Use, "s.Complete(id)")
		assertExactSpan(t, material, call.Definition, "Complete(id string)")
	}
	if !slices.ContainsFunc(route.Calls, func(call CallRef) bool {
		return call.Declaration.Kind == "interface_method" && call.Declaration.Name == "Complete"
	}) {
		t.Fatal("PATCH did not bind a static interface declaration")
	}
	names := []string{"TestPatchCompletes200AndPersists", "TestPatchMissing404"}
	for index, link := range trace.TestLinks {
		if link.Test.Name != names[index] {
			t.Fatalf("unproven test identity: %+v", link.Test)
		}
		assertExactSpan(t, material, link.Request, "do(t, http.MethodPatch,")
		assertExactSpan(t, material, link.TestServer, "httptest.NewServer(httpapi.New(")
	}
	if !slices.Contains(trace.Unknown, "test_execution_result_and_coverage_not_observed") ||
		!slices.Contains(trace.Unknown, "system_change_impact_not_assessed") {
		t.Fatal("lexical route evidence was promoted to verification or system impact")
	}
}

func TestExactSourceDriftRejectedAndMissingMethodIsUnknown(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	initial := captureBindFixture(t, "examples/go-taskd", material)
	material[taskdServerPath] = bytes.Replace(material[taskdServerPath],
		[]byte("case http.MethodPatch:"), []byte("case http.MethodPut:"), 1)
	bad, err := Bind(initial.ProductionJSON(), sortedSourceMaterial(material))
	if err == nil || bad != nil {
		t.Fatal("changed route was not rejected against the prior ADR-0053 production")
	}
	newProduction := captureBindFixture(t, "examples/go-taskd", material)
	fresh, err := Bind(newProduction.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	projection := extractTestProjection(t, fresh)
	trace, err := Trace(projection, patchQuery())
	if err != nil || trace.Status != "unknown" || trace.Route != nil ||
		len(trace.TestLinks) != 0 || !slices.Contains(trace.Unknown, "lexical_route_not_observed") {
		t.Fatalf("missing PATCH branch gave any stronger result than UNKNOWN: %+v; %v", trace, err)
	}
}

func TestTraceAndExtractRejectUnboundObjects(t *testing.T) {
	if _, err := Extract(&BoundSource{}, "taskd-example"); err == nil {
		t.Fatal("unbound source produced evidence")
	}
	if _, err := Trace(&Projection{}, patchQuery()); err == nil {
		t.Fatal("unbound projection produced evidence")
	}
}

func TestExactSnapshotReplayRejectsByteAndProjectDrift(t *testing.T) {
	material := taskdSourceMaterial(t, "examples/go-taskd")
	production := captureBindFixture(t, "examples/go-taskd", material).ProductionJSON()
	files := sortedSourceMaterial(material)
	source, err := Bind(production, files)
	if err != nil {
		t.Fatal(err)
	}
	want, err := extractTestProjection(t, source).SnapshotJSON()
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := Replay(want, production, files, "taskd-example")
	if err != nil {
		t.Fatal(err)
	}
	trace, err := Trace(replayed, patchQuery())
	if err != nil || trace.Status != "lexical_route_observed" {
		t.Fatalf("replayed projection cannot be queried: %+v, %v", trace, err)
	}
	if p, err := Replay(append(bytes.Clone(want), '\n'), production, files, "taskd-example"); err == nil || p != nil {
		t.Fatal("non-exact representation was accepted")
	}
	if p, err := Replay(want, production, files, "other-project"); err == nil || p != nil {
		t.Fatal("wrong declared project scope was accepted")
	}
}

func extractTestProjection(t *testing.T, source *BoundSource) *Projection {
	t.Helper()
	projection, err := Extract(source, "taskd-example")
	if err != nil {
		t.Fatal(err)
	}
	return projection
}

func assertExactSpan(t *testing.T, material map[string][]byte, proof Evidence, prefix string) {
	t.Helper()
	raw, ok := material[proof.Path]
	digest := sha256.Sum256(raw)
	if !ok || proof.ContentSHA256 != hex.EncodeToString(digest[:]) ||
		proof.StartByte < 0 || proof.EndByte > len(raw) || proof.StartByte >= proof.EndByte {
		t.Fatalf("unbound evidence span: %+v", proof)
	}
	if actual := string(raw[proof.StartByte:proof.EndByte]); !strings.HasPrefix(actual, prefix) {
		t.Fatalf("wrong evidence %q, expected prefix %q", actual, prefix)
	}
}
