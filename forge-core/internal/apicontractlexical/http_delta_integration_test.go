//go:build unix

package apicontractlexical

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

const httpDeltaFixtureSource = "../../../docs/contracts/fixtures/source-bound-api-event-declarations-v1.json"

type httpDeltaCorpus struct {
	root, git, path string
	baseline        Request
}

func TestHTTPCompatibilitySameHEADProvesTwoDeclarationBreaks(t *testing.T) {
	corpus := newHTTPDeltaCorpus(t)
	request := corpus.breakingPair(t)
	exact, report := mustHTTPCompatibility(t, request, "breaking")
	if len(report.Operations) != 2 || len(report.ComponentChanges) != 0 {
		t.Fatal("expected two operation facts and unchanged component bodies")
	}
	removed := report.Operations[0]
	if removed.Method != "GET" || removed.Baseline == nil || removed.Candidate != nil || removed.Status != "breaking" ||
		!slices.Contains(removed.Reasons, "operation_removed") || report.Candidate.PathsRange == nil {
		t.Fatal("operation removal lost baseline or complete candidate paths evidence")
	}
	tightened := report.Operations[1]
	if tightened.Method != "POST" || tightened.Baseline == nil || tightened.Candidate == nil ||
		tightened.Baseline.RequestBody == nil || tightened.Candidate.RequestBody == nil ||
		tightened.Baseline.RequestBody.Required || !tightened.Candidate.RequestBody.Required ||
		!slices.Contains(tightened.Reasons, "request_body_required") {
		t.Fatal("request-body tightening lost its original ranges or required values")
	}
	assertDeltaNativeSide(t, request.Baseline, report.Baseline)
	assertDeltaNativeSide(t, request.Candidate, report.Candidate)
	assertDeltaSameHEAD(t, request, report)
	assertHTTPDeltaReplay(t, exact, report, request)
	mustHTTPCompatibility(t, HTTPCompatibilityRequest{request.Candidate, request.Baseline}, "unknown")
}

func TestHTTPCompatibilityAdditionRequiresUnchangedRetainedSurface(t *testing.T) {
	corpus := newHTTPDeltaCorpus(t)
	baseline := corpus.baseline
	clone := decodeHTTPDeltaObject(t, baseline.ContractSource)
	deltaMethods(clone)["head"] = map[string]any{
		"operationId": "headsTasks", "responses": map[string]any{"204": map[string]any{"description": "selected declaration"}},
	}
	after := corpus.capture(t, encodeHTTPDeltaObject(t, clone), "candidate", testProject)
	_, additive := mustHTTPCompatibility(t, HTTPCompatibilityRequest{baseline, after}, "additive")
	if len(additive.Operations) != 3 || additive.Operations[1].Status != "added" {
		t.Fatal("new operation did not produce a scoped added row")
	}
	deltaPost(clone)["operationId"] = "renamedCreateTask"
	after = corpus.capture(t, encodeHTTPDeltaObject(t, clone), "candidate", testProject)
	mustHTTPCompatibility(t, HTTPCompatibilityRequest{baseline, after}, "unknown")
	deltaPost(clone)["operationId"] = "createTask"
	clone["components"].(map[string]any)["schemas"].(map[string]any)["Unused"] = true
	after = corpus.capture(t, encodeHTTPDeltaObject(t, clone), "candidate", testProject)
	_, unknown := mustHTTPCompatibility(t, HTTPCompatibilityRequest{baseline, after}, "unknown")
	if len(unknown.ComponentChanges) != 1 || !slices.Contains(unknown.Unknown, "opaque_component_map_changed") {
		t.Fatal("opaque unreferenced component falsely cleared compatibility")
	}
}

func TestHTTPCompatibilityNormalizesOnlySelectedSafeDeclarations(t *testing.T) {
	corpus := newHTTPDeltaCorpus(t)
	clone := decodeHTTPDeltaObject(t, corpus.baseline.ContractSource)
	delete(deltaPost(clone)["requestBody"].(map[string]any), "required")
	after := corpus.capture(t, encodeHTTPDeltaObject(t, clone), "candidate", testProject)
	mustHTTPCompatibility(t, HTTPCompatibilityRequest{corpus.baseline, after}, "compatible")
	deltaPost(clone)["responses"].(map[string]any)["500"] = map[string]any{"description": "failure declaration"}
	after = corpus.capture(t, encodeHTTPDeltaObject(t, clone), "candidate", testProject)
	mustHTTPCompatibility(t, HTTPCompatibilityRequest{corpus.baseline, after}, "unknown")
}

func TestHTTPCompatibilityUnavailableOrUntrustedSourcesAreNotDeletion(t *testing.T) {
	corpus := newHTTPDeltaCorpus(t)
	baseline := corpus.baseline
	absent := corpus.capture(t, nil, "candidate", testProject)
	_, unknown := mustHTTPCompatibility(t, HTTPCompatibilityRequest{baseline, absent}, "unknown")
	if unknown.Candidate.Status != "not_observed" || unknown.Candidate.Source != nil || len(unknown.Operations) != 0 {
		t.Fatal("unobserved entire document was treated as an empty inventory")
	}
	unsupported := corpus.capture(t, []byte(`{"openapi":"3.2.0","paths":{}}`), "candidate", testProject)
	_, unknown = mustHTTPCompatibility(t, HTTPCompatibilityRequest{baseline, unsupported}, "unknown")
	if unknown.Candidate.Status != "unsupported_document" || unknown.Candidate.Source == nil ||
		unknown.Candidate.PathsRange != nil || len(unknown.Operations) != 0 {
		t.Fatal("unsupported captured source produced an operation-removal verdict")
	}
	stale := unsupported
	stale.ContractSource = baseline.ContractSource
	foreign := corpus.capture(t, baseline.ContractSource, "candidate", "foreign-project")
	other := baseline
	other.Path = "docs/contracts/different-path.json"
	for _, mismatch := range []Request{stale, foreign, other} {
		if raw, err := CompareHTTPCompatibility(HTTPCompatibilityRequest{baseline, mismatch}); err == nil || raw != nil {
			t.Fatal("stale/mixed-project/mismatched-path source pair accepted")
		}
	}
}

func newHTTPDeltaCorpus(t *testing.T) httpDeltaCorpus {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(httpDeltaFixtureSource)
	if err != nil {
		t.Fatal(err)
	}
	original := decodeContractFixture(t, raw).Selections[1]
	corpus := httpDeltaCorpus{root: t.TempDir(), git: git, path: original.Path}
	base := decodeHTTPDeltaObject(t, decodeFixtureBase64(t, original.SourceBase64URL))
	deltaPost(base)["requestBody"].(map[string]any)["required"] = false
	baseRaw := encodeHTTPDeltaObject(t, base)
	filename := filepath.Join(corpus.root, filepath.FromSlash(corpus.path))
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, baseRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	runContractGit(t, corpus.root, git, "init", "-q", "--object-format=sha1")
	runContractGit(t, corpus.root, git, "add", "--", corpus.path)
	runContractGit(t, corpus.root, git, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic OpenAPI compatibility baseline")
	corpus.baseline = corpus.capture(t, baseRaw, "baseline", testProject)
	return corpus
}

func (corpus httpDeltaCorpus) breakingPair(t *testing.T) HTTPCompatibilityRequest {
	t.Helper()
	candidate := decodeHTTPDeltaObject(t, corpus.baseline.ContractSource)
	delete(deltaMethods(candidate), "get")
	deltaPost(candidate)["requestBody"].(map[string]any)["required"] = true
	return HTTPCompatibilityRequest{corpus.baseline, corpus.capture(t, encodeHTTPDeltaObject(t, candidate), "candidate", testProject)}
}

func (corpus httpDeltaCorpus) capture(t *testing.T, raw []byte, run, project string) Request {
	t.Helper()
	filename := filepath.Join(corpus.root, filepath.FromSlash(corpus.path))
	var err error
	if raw == nil {
		err = os.Remove(filename)
	} else {
		err = os.WriteFile(filename, raw, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	production, err := projectsnapshot.Capture(t.Context(), corpus.root,
		[]string{"PATH=" + filepath.Dir(corpus.git)}, project, "compat-"+run)
	if err != nil {
		t.Fatal(err)
	}
	return Request{ProjectProduction: production.JSON(), ContractSource: bytes.Clone(raw), Path: corpus.path, Profile: OpenAPI31PayloadDeclarations}
}

func mustHTTPCompatibility(t *testing.T, request HTTPCompatibilityRequest, verdict string) ([]byte, httpCompatibilityReport) {
	t.Helper()
	wire, err := CompareHTTPCompatibility(request)
	if err != nil {
		t.Fatal(err)
	}
	var report httpCompatibilityReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	if report.Compatibility != verdict || report.SystemImpactStatus != "unknown" || report.Authority != "none" ||
		report.G3Eligible || report.Atomic || !report.RequiresInvestigation || report.ReversibilityStatus != "unknown" ||
		report.SourceAncestryStatus != "unknown" || report.MigrationStatus != "not_evaluated" {
		t.Fatalf("unexpected declared compatibility %q (wanted %q) or enlarged authority", report.Compatibility, verdict)
	}
	return wire, report
}

func assertDeltaNativeSide(t *testing.T, request Request, side deltaSideEvidence) {
	t.Helper()
	raw, err := Project(request)
	if err != nil {
		t.Fatal(err)
	}
	var native contractWire
	if err := json.Unmarshal(raw, &native); err != nil {
		t.Fatal(err)
	}
	if side.ArtifactSHA256 != rawDigest(raw) || side.DeclarationsSHA256 != native.DeclarationsSHA256 ||
		side.Source == nil || *side.Source != native.Source || side.Status != "observed" || side.PathsRange == nil {
		t.Fatal("comparison side no longer binds exact native artifact and source evidence")
	}
}

func assertDeltaSameHEAD(t *testing.T, request HTTPCompatibilityRequest, report httpCompatibilityReport) {
	t.Helper()
	if report.Baseline.SourceEnvelopeSHA256 == report.Candidate.SourceEnvelopeSHA256 ||
		report.Baseline.SourceManifestSHA256 == report.Candidate.SourceManifestSHA256 {
		t.Fatal("changed worktree did not have separately bound provenance")
	}
	before, err := projectsnapshot.Decode(request.Baseline.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	after, err := projectsnapshot.Decode(request.Candidate.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	if before.Envelope().Snapshot.SourceManifest.SourceRevision != after.Envelope().Snapshot.SourceManifest.SourceRevision {
		t.Fatal("fixture changed Git HEAD instead of re-capturing the edited declaration")
	}
}

func assertHTTPDeltaReplay(t *testing.T, exact []byte, report httpCompatibilityReport, request HTTPCompatibilityRequest) {
	t.Helper()
	if ReplayHTTPCompatibility(exact, request) != nil ||
		ReplayHTTPCompatibility(append(bytes.Clone(exact), '\n'), request) == nil ||
		ReplayHTTPCompatibility(exact, HTTPCompatibilityRequest{request.Candidate, request.Baseline}) == nil {
		t.Fatal("comparison replay lost byte canonicality or direction")
	}
	report.Compatibility, report.G3Eligible = "compatible", true
	forged, err := sealHTTPCompatibility(report)
	if err != nil || ReplayHTTPCompatibility(forged, request) == nil {
		t.Fatal("resealed compatibility and authority claims accepted")
	}
}

func decodeHTTPDeltaObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func encodeHTTPDeltaObject(t *testing.T, value map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func deltaMethods(value map[string]any) map[string]any {
	return value["paths"].(map[string]any)["/tasks"].(map[string]any)
}

func deltaPost(value map[string]any) map[string]any {
	return deltaMethods(value)["post"].(map[string]any)
}
