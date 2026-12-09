package assessmentinput

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/projectsnapshot"
)

func TestContextEvidenceReplaysCrossLanguageGolden(t *testing.T) {
	fixture, capture := loadContextBindingFixture(t)
	result, err := projectContext(fixture.Request, fixture.Package, capture, "change-0055")
	if err != nil {
		t.Fatal(err)
	}
	if result.ContextSHA256 != "6ec5a7733132de93beee9f75f1dc8ee8a3da4e473b1bf9f1c313e909092fee85" ||
		result.RequestSHA256 != "a5918fa6b07d90eb9e799eb422506260f7e925f0b6b81be2c786e0f54e06587b" ||
		result.ProjectionSHA256 != "8f1fd201f4d4c19b54da8237da4cf5b4b63348a2ac6d7c1afc6015edbf33fb72" ||
		result.RequestArtifactSHA256 != rawDigest(fixture.Request) || result.PackageArtifactSHA256 != rawDigest(fixture.Package) ||
		result.SourceRevision != "tree-rev-1" || result.SourceRevisionAlignment != "matched_declared_label_only" ||
		result.SourceTreeSHA256 != capture.Snapshot.SourceManifestSHA256 ||
		result.SourceTreeAlignment != "unknown" || result.FreshnessStatus != "unknown" {
		t.Fatalf("context evidence promoted source equivalence or lost its original digests: %+v", result)
	}
}

func TestContextEvidenceRejectsScopeAndCanonicalDrift(t *testing.T) {
	fixture, capture := loadContextBindingFixture(t)
	for _, field := range []string{"project", "run", "change", "revision", "request", "package"} {
		t.Run(field, func(t *testing.T) {
			wrong := capture
			changeID := "change-0055"
			request, pkg := fixture.Request, fixture.Package
			switch field {
			case "project":
				wrong.Snapshot.ProjectID = "foreign-project"
			case "run":
				wrong.Snapshot.RunID = "wrong-run"
			case "change":
				changeID = "other-change"
			case "revision":
				wrong.Snapshot.SourceManifest.SourceRevision = "TREE-rev-1"
			case "request":
				request = append(bytes.Clone(request), '\n')
			case "package":
				pkg = append(bytes.Clone(pkg), '\n')
			}
			if result, err := projectContext(request, pkg, wrong, changeID); err == nil || result != (contextEvidence{}) {
				t.Fatalf("context evidence accepted %s drift", field)
			}
		})
	}
}

func TestContextEvidenceRejectsResealedPackageFromDifferentRequest(t *testing.T) {
	fixture, capture := loadContextBindingFixture(t)
	request := decodeContextFixtureRequest(t, fixture.Request)
	request.SourceBinding.SourceTreeSHA256 = strings.Repeat("e", 64)
	pkg := reassembleContextFixture(t, request, contextByteCounter{})
	if result, err := projectContext(fixture.Request, pkg, capture, "change-0055"); err == nil || result != (contextEvidence{}) {
		t.Fatal("context evidence accepted a valid but unpaired package")
	}
}

func TestContextEvidenceUsesOnlyPinnedByteCounter(t *testing.T) {
	fixture, capture := loadContextBindingFixture(t)
	request := decodeContextFixtureRequest(t, fixture.Request)
	for _, variant := range []string{"miscount_with_same_identity", "different_identity"} {
		t.Run(variant, func(t *testing.T) {
			input := *request
			if variant == "different_identity" {
				input.Budget.TokenizerID = "fixture/alternative-counter"
			}
			counter := skewedContextCounter{identity: contextpackagecontract.TokenizerIdentity{
				TokenizerID: input.Budget.TokenizerID, TokenizerSHA256: input.Budget.TokenizerSHA256,
			}}
			raw, err := contextpackagecontract.CanonicalRequestJSON(&input)
			if err != nil {
				t.Fatal(err)
			}
			pkg := reassembleContextFixture(t, &input, counter)
			if result, err := projectContext(raw, pkg, capture, "change-0055"); err == nil || result != (contextEvidence{}) {
				t.Fatal("different counter semantics accepted")
			}
		})
	}
}

type contextBindingFixture struct {
	Package json.RawMessage `json:"expected_package"`
	Request json.RawMessage `json:"request"`
}

func loadContextBindingFixture(t *testing.T) (contextBindingFixture, projectsnapshot.Envelope) {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/context-package-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture contextBindingFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture, projectsnapshot.Envelope{Snapshot: projectsnapshot.Snapshot{
		ProjectID: "forgeos", RunID: "run-fixture",
		SourceManifest:       projectsnapshot.SourceManifest{SourceRevision: "tree-rev-1"},
		SourceManifestSHA256: strings.Repeat("3", 64),
	}}
}

func decodeContextFixtureRequest(t *testing.T, raw []byte) *contextpackagecontract.BuildRequest {
	t.Helper()
	request, err := contextpackagecontract.DecodeCanonicalRequest(raw)
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func reassembleContextFixture(t *testing.T, request *contextpackagecontract.BuildRequest, counter contextpackagecontract.TokenCounter) []byte {
	t.Helper()
	pkg, err := contextpackagecontract.Assemble(request, counter)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := contextpackagecontract.CanonicalPackageJSON(pkg)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type skewedContextCounter struct {
	identity contextpackagecontract.TokenizerIdentity
}

func (counter skewedContextCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return counter.identity
}

func (skewedContextCounter) Count(projection []byte) (uint64, error) {
	return uint64(len(projection)) + 1, nil
}
