package deletionimpact

import (
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

func TestNativeHTTPRejectsResealedForeignCaptureOrVerdict(t *testing.T) {
	report, _, capture := observedEmployeeHTTP(t)
	for _, tc := range []struct {
		name   string
		mutate func(*nativeHTTPWire)
	}{
		{"project", func(w *nativeHTTPWire) { w.ProjectID += "-foreign" }},
		{"capture", func(w *nativeHTTPWire) { w.SourceEnvelopeSHA256 = rawDigest([]byte("other capture")) }},
		{"index capture", func(w *nativeHTTPWire) { w.IndexSourceEnvelopeSHA256 = rawDigest([]byte("other index capture")) }},
		{"freshness verdict", func(w *nativeHTTPWire) { w.FreshnessStatus = "current" }},
		{"impact verdict", func(w *nativeHTTPWire) { w.ImpactStatus = "no_impact" }},
		{"investigation exemption", func(w *nativeHTTPWire) { w.RequiresInvestigation = false }},
		{"unknown with observed paths", func(w *nativeHTTPWire) { w.TraceStatus = "unknown" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mutated := report.wire
			tc.mutate(&mutated)
			mutated.ReportSHA256 = ""
			mutated.ReportSHA256 = domainDigest(nativeHTTPDomain, httpTestEncode(t, mutated))
			if _, err := decodeNativeHTTP(httpTestEncode(t, mutated), report.wire.Selector, capture.Anchor()); err == nil {
				t.Fatal("re-sealed non-advisory or foreign HTTP evidence was accepted")
			}
		})
	}
	wire := httpTestEncode(t, report.wire)
	if _, err := decodeNativeHTTP(append(wire, '\n'), report.wire.Selector, capture.Anchor()); err == nil {
		t.Fatal("noncanonical native report accepted")
	}
}

func TestNativeHTTPWalkRejectsAlteredProofs(t *testing.T) {
	report, declaration, capture := observedEmployeeHTTP(t)
	for _, tc := range []struct {
		name   string
		mutate func(*nativeHTTPWire)
	}{
		{"call orientation", func(w *nativeHTTPWire) { employeeCallPath(w).Steps[2].Direction = "reverse" }},
		{"call evidence outside capture", func(w *nativeHTTPWire) { employeeCallPath(w).Steps[2].SourceRanges[0].EndByte = 1 << 30 }},
		{"different route prefix", func(w *nativeHTTPWire) { employeeCallPath(w).Steps[0].FromNodeID = "invented" }},
		{"ambiguous path", func(w *nativeHTTPWire) { w.Paths = append(w.Paths, *employeeCallPath(w)) }},
		{"invented test reference", func(w *nativeHTTPWire) { w.TestReferences[0].APINodeID = "unrelated" }},
		{"test helper not on edge", func(w *nativeHTTPWire) { w.TestReferences[0].RequestHelper.EndByte++ }},
		{"test target not on route", func(w *nativeHTTPWire) { w.TestReferences[0].RequestTargetLiteral = "/other" }},
		{"test edge without request", func(w *nativeHTTPWire) { w.TestReferences = []golexicalhttp.OverlayTestReference{} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mutated := report
			if err := json.Unmarshal(httpTestEncode(t, report.wire), &mutated.wire); err != nil {
				t.Fatal(err)
			}
			tc.mutate(&mutated.wire)
			if link, err := matchHTTP(mutated, declaration, capture); err == nil || link != nil {
				t.Fatalf("altered native proof must fail closed, got link=%+v error=%v", link, err)
			}
		})
	}
}

func TestNativeHTTPAssociationRequiresExactCallAndDefinition(t *testing.T) {
	report, declaration, capture := observedEmployeeHTTP(t)
	link, err := matchHTTP(report, declaration, capture)
	if err != nil || link == nil || len(link.TestReferences) != 1 || link.TestReferences[0].RequestTargetLiteral != employeeOperationPath {
		t.Fatalf("selected link did not preserve original lexical evidence: %+v, %v", link, err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*associationDeclaration)
	}{
		{"declared edge", func(d *associationDeclaration) { d.GoCallEdgeID = httpOverlayEdge + rawDigest([]byte("other")) }},
		{"declared target", func(d *associationDeclaration) { d.GoTarget.NodeID = httpOverlayNode + rawDigest([]byte("other")) }},
		{"Go call use is not its definition", func(d *associationDeclaration) {
			for _, r := range link.Path.Steps[2].SourceRanges {
				if r != d.GoTarget.Definition {
					d.GoTarget.Definition = r
					return
				}
			}
			t.Fatal("fixture did not distinguish direct call use from declaration")
		}},
		{"exact OpenAPI operation", func(d *associationDeclaration) { d.DeleteOperation.OperationID += "Other" }},
		{"exact binding bytes", func(d *associationDeclaration) { d.HTTPRouteBinding.ContentSHA256 = d.HTTPContract.ContentSHA256 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mutated := declaration
			tc.mutate(&mutated)
			if link, err := matchHTTP(report, mutated, capture); err != nil || link != nil {
				t.Fatalf("different declaration should be unobserved, got link=%+v error=%v", link, err)
			}
		})
	}
}

func observedEmployeeHTTP(t *testing.T) (httpEvidence, associationDeclaration, *sourceevidence.Capture) {
	t.Helper()
	fixture := newEmployeeGitFixture(t)
	index, err := sourcealignedindex.BuildExtended(fixture.index)
	if err != nil {
		t.Fatal(err)
	}
	capture, err := sourceevidence.Decode(fixture.index.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	report, err := projectHTTP(index, Request{
		Index: fixture.index, Selector: fixture.selector, RouteBindingPath: employeeRouteBindingPath, RouteBindingSource: []byte(employeeRouteBinding),
	}, capture)
	if err != nil {
		t.Fatal(err)
	}
	witness := fixture.witness(t)
	declaration := associationDeclaration{
		DeleteOperation: fixture.selector, GoCallEdgeID: witness.Path.Steps[2].EdgeID,
		GoTarget:         goTargetProof{Definition: witness.Definition, NodeID: witness.Path.Target},
		HTTPContract:     fileLocator{ContentSHA256: rawDigest([]byte(employeeOpenAPI)), Path: employeeContractPath},
		HTTPRouteBinding: fileLocator{ContentSHA256: rawDigest([]byte(employeeRouteBinding)), Path: employeeRouteBindingPath},
	}
	return report, declaration, capture
}

func httpTestEncode(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := encodeCanonical(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func employeeCallPath(view *nativeHTTPWire) *httpPathProof {
	return &view.Paths[slices.IndexFunc(view.Paths, func(path httpPathProof) bool { return len(path.Steps) == 3 })]
}
