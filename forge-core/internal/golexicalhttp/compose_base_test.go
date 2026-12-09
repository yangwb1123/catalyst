//go:build unix

package golexicalhttp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"

	"forgeos/forge-core/internal/graphsnapshot"
)

func TestCompositeBaseKeepsExactADR0066Projection(t *testing.T) {
	const module, project = "examples/go-taskd", "taskd-base-proof"
	material := taskdSourceMaterial(t, module)
	upstream := captureBindFixture(t, module, material)
	source, err := Bind(upstream.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	base, index, err := buildCompositeBase(source, project)
	if err != nil {
		t.Fatal(err)
	}
	want, err := graphsnapshot.BuildTestSource(
		upstream.GraphObservationJSON(), upstream.GraphSHA256(),
		upstream.Package().GraphObservation.Producer.RunID, project,
	)
	if err != nil || !bytes.Equal(base.JSON(), want.JSON()) {
		t.Fatalf("base output differs from legacy projection: %v", err)
	}
	snapshot := base.Envelope().Snapshot
	if index.sourceID != snapshot.Sources[0].SourceID ||
		!slices.ContainsFunc(snapshot.Nodes, func(n graphsnapshot.Node) bool {
			return n.NodeType == "module" && n.NodeID == index.moduleID
		}) {
		t.Fatal("base module and source ID must be exact old anchors")
	}
}

func TestCompositeBaseAnchorsExactNamedPackageAndTestSet(t *testing.T) {
	index, material := baseAnchoringFixture(t)
	compile := assertBaseAnchor(t, index, material, "app/handler/compile.go", "compile", "handler", "p")
	internal := assertBaseAnchor(t, index, material, "app/handler/internal_test.go", "test", "handler", "p")
	external := assertBaseAnchor(t, index, material, "app/handler/external_test.go", "test", "handler", "p_test")
	other := assertBaseAnchor(t, index, material, "app/another/compile.go", "compile", "another", "another")
	if compile.id != internal.id || compile.id == external.id || compile.id == other.id {
		t.Fatal("package anchors conflate file basename or external test package")
	}
	internalSet, err := index.testSourceFor(baseProof(material, "app/handler/internal_test.go"))
	if err != nil || internalSet.id == internal.id || !slices.Equal(internalSet.components, internal.components) {
		t.Fatalf("wrong internal test set: %+v, %v", internalSet, err)
	}
	externalSet, err := index.testSourceFor(baseProof(material, "app/handler/external_test.go"))
	if err != nil || externalSet.id == external.id || externalSet.id == internalSet.id ||
		!slices.Equal(externalSet.components, external.components) {
		t.Fatalf("wrong external test set: %+v, %v", externalSet, err)
	}
	externalSet.components[2] = "mutated"
	again, err := index.testSourceFor(baseProof(material, "app/handler/external_test.go"))
	if err != nil || again.components[2] != "p_test" {
		t.Fatalf("index membership is externally mutable: %+v, %v", again, err)
	}
}

func TestCompositeBaseRejectsUnboundPathDigestRoleAndSpan(t *testing.T) {
	index, material := baseAnchoringFixture(t)
	source := baseProof(material, "app/handler/compile.go")
	if _, err := index.testSourceFor(source); err == nil {
		t.Fatal("compile source masquerades as test-set membership")
	}
	if _, err := index.packageFor(source, "test"); err == nil {
		t.Fatal("compile source masquerades as test package membership")
	}
	for label, change := range map[string]func(*Evidence){
		"same-basename drift": func(p *Evidence) { p.Path = "app/another/compile.go" },
		"diagnostic only":     func(p *Evidence) { *p = baseProof(material, "app/broken.go") },
		"unknown digest":      func(p *Evidence) { p.ContentSHA256 = "wrong" },
		"negative":            func(p *Evidence) { p.StartByte = -1 },
		"empty":               func(p *Evidence) { p.StartByte = p.EndByte },
		"past end":            func(p *Evidence) { p.EndByte++ },
	} {
		t.Run(label, func(t *testing.T) {
			proof := source
			change(&proof)
			if _, err := index.packageFor(proof, "compile"); err == nil {
				t.Fatal("unbound evidence was attached to a base endpoint")
			}
		})
	}
}

func TestCompositeBaseRejectsUnboundProductionOrWrongModule(t *testing.T) {
	for _, source := range []*BoundSource{nil, {}, {productionSHA256: "forged"}} {
		if _, _, err := buildCompositeBase(source, "example"); err == nil {
			t.Fatal("unbound source produced a composite base")
		}
	}
	material := map[string][]byte{
		"go.mod": []byte("module example.test/original\n"),
		"a.go":   []byte("package a\n"),
	}
	upstream := captureBindFixture(t, ".", material)
	source, err := Bind(upstream.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	source.modulePath = "example.test/changed"
	if _, _, err := buildCompositeBase(source, "example"); err == nil {
		t.Fatal("source module drift produced a composite base")
	}
}

func TestCompositeBaseRejectsAmbiguousOrMismatchedLegacyLocators(t *testing.T) {
	material := map[string][]byte{
		"go.mod": []byte("module example.test/original\n"),
		"a.go":   []byte("package a\n"),
	}
	upstream := captureBindFixture(t, ".", material)
	source, err := Bind(upstream.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	base, index, err := buildCompositeBase(source, "example")
	if err != nil {
		t.Fatal(err)
	}
	for label, mutate := range map[string]func(*graphsnapshot.Node){
		"duplicate locator": func(node *graphsnapshot.Node) {
			node.SourceLocators = append(node.SourceLocators, node.SourceLocators[0])
		},
		"foreign source": func(node *graphsnapshot.Node) {
			node.SourceLocators[0].SourceID = "other"
		},
		"wrong package name": func(node *graphsnapshot.Node) {
			node.QualifiedNameComponents[2] = "other"
		},
	} {
		t.Run(label, func(t *testing.T) {
			snapshot := base.Envelope().Snapshot
			for i := range snapshot.Nodes {
				if snapshot.Nodes[i].NodeType == "package" {
					mutate(&snapshot.Nodes[i])
				}
			}
			module := upstream.Package().GraphObservation.Module
			if _, err := indexCompositeBase(snapshot, module, index.files, "example"); err == nil {
				t.Fatal("ambiguous or mismatched membership became an anchor")
			}
		})
	}
}

func baseAnchoringFixture(t *testing.T) (*baseIndex, map[string][]byte) {
	t.Helper()
	material := map[string][]byte{
		"app/go.mod":                   []byte("module example.test/app\n"),
		"app/handler/compile.go":       []byte("package p\n"),
		"app/handler/internal_test.go": []byte("package p\n"),
		"app/handler/external_test.go": []byte("package p_test\n"),
		"app/another/compile.go":       []byte("package another\n"),
		"app/broken.go":                []byte("package broken\nimport (\n"),
	}
	production := captureBindFixture(t, "app", material)
	source, err := Bind(production.ProductionJSON(), sortedSourceMaterial(material))
	if err != nil {
		t.Fatal(err)
	}
	_, index, err := buildCompositeBase(source, "package-membership")
	if err != nil {
		t.Fatal(err)
	}
	return index, material
}

func assertBaseAnchor(t *testing.T, index *baseIndex, material map[string][]byte,
	path, role, relative, name string,
) baseAnchor {
	t.Helper()
	anchor, err := index.packageFor(baseProof(material, path), role)
	if err != nil || anchor.id == "" ||
		!slices.Equal(anchor.components, []string{"example.test/app", relative, name}) {
		t.Fatalf("wrong anchor for %q: %+v, %v", path, anchor, err)
	}
	return anchor
}

func baseProof(material map[string][]byte, path string) Evidence {
	raw := material[path]
	digest := sha256.Sum256(raw)
	return Evidence{Path: path, ContentSHA256: hex.EncodeToString(digest[:]), EndByte: len(raw)}
}
