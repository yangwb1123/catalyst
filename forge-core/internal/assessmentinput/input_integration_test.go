//go:build unix

package assessmentinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/outputbinding"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	inputFixtureProject = "taskd-data-fixture"
	inputFixtureRun     = "source-aligned-index-fixture"
	inputFixtureChange  = "change-assessment-source-inputs"
	inputFixtureProduct = "docs/design/fixture/02-product.md"
	inputFixtureNA      = "docs/design/fixture/03-no-ux-evidence.md"
	inputFixtureArch    = "docs/design/fixture/05-architecture.md"
	inputIndexFixture   = "source-aligned-partial-observation-index-refresh-v2.json"
	inputIndexDigest    = "e511aacfe6ee00ede99708066d18a32e6be26e70eedfd4d76a9226e44ea12481"
)

type inputContextCounter struct{}

func (inputContextCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{
		TokenizerID:     "forgeos.token-counter.utf8-bytes/v1",
		TokenizerSHA256: "44799f99769528ecb46bcad483faf2d8ff4ab086bf32b2fe692a18f0eebea3cf",
	}
}

func (inputContextCounter) Count(raw []byte) (uint64, error) { return uint64(len(raw)), nil }

type inputRepository struct{ root, git string }

type inputIntegrationFixture struct {
	repository inputRepository
	request    Request
	native     sourcealignedindex.ExtendedRequest
}

func TestAssessmentInputIntegrationReplaysExactDomains(t *testing.T) {
	fixture := newInputIntegrationFixture(t)
	wire, report := buildInputWire(t, fixture.request)
	if err := Replay(wire, fixture.request); err != nil {
		t.Fatalf("exact replay: %v", err)
	}
	if Replay(append(bytes.Clone(wire), '\n'), fixture.request) == nil {
		t.Fatal("noncanonical report accepted")
	}
	assertInputContext(t, fixture.request, report)
	assertInputDesign(t, fixture.request, report)
	assertInputGraph(t, fixture.request.Graph, report)
	assertInputReportSeal(t, fixture.request, wire, report)
}

func TestAssessmentInputSameHEADDesignDriftRebindsButGraphStaysUnknown(t *testing.T) {
	fixture := newInputIntegrationFixture(t)
	before, _ := buildInputWire(t, fixture.request)
	changed := []byte("# Product Brief: renamed task field after baseline\n")
	fixture.repository.write(t, inputFixtureProduct, changed)
	afterCapture := fixture.repository.capture(t, inputFixtureProject)
	oldSnapshot, newSnapshot := inputSnapshot(t, fixture.request.ProjectProduction), inputSnapshot(t, afterCapture)
	if oldSnapshot.Snapshot.SourceManifest.SourceRevision != newSnapshot.Snapshot.SourceManifest.SourceRevision ||
		oldSnapshot.Snapshot.SourceManifestSHA256 == newSnapshot.Snapshot.SourceManifestSHA256 {
		t.Fatal("expected same HEAD but evolved worktree manifest")
	}
	after := fixture.request
	after.ProjectProduction = afterCapture
	assertInputRejects(t, "stale frozen design from same HEAD", after)
	after.DesignSources = slices.Clone(after.DesignSources)
	after.DesignSources[0].Content = changed
	after.DesignManifest = inputDesignManifest(t, after.DesignSources)
	wire, report := buildInputWire(t, after)
	if bytes.Equal(before, wire) || Replay(before, after) == nil || Replay(wire, after) != nil {
		t.Fatal("same HEAD obscured design drift or exact replay failed")
	}
	assertInputDesign(t, after, report)
	assertInputGraph(t, nil, report)
	fixture.native.ProjectProduction = afterCapture
	after.Graph = buildInputIndex(t, fixture.native)
	rebound, reboundReport := buildInputWire(t, after)
	if bytes.Equal(rebound, wire) || Replay(rebound, after) != nil {
		t.Fatal("current capture index failed to rebind")
	}
	assertInputGraph(t, after.Graph, reboundReport)
}

func TestAssessmentInputRejectsReSealedContextAndHostileBinding(t *testing.T) {
	fixture := newInputIntegrationFixture(t)
	good := fixture.request
	forged := good
	forged.ContextPackage = forgeInputContextAccounting(t, good.ContextPackage)
	assertInputRejects(t, "shape-valid resealed token count", forged)
	noncanonical := good
	noncanonical.ContextRequest = append(bytes.Clone(good.ContextRequest), '\n')
	assertInputRejects(t, "noncanonical context request", noncanonical)
	noncanonical = good
	noncanonical.ContextPackage = append(bytes.Clone(good.ContextPackage), '\n')
	assertInputRejects(t, "noncanonical context package", noncanonical)
	wrongScope := good
	wrongScope.ChangeID = "unrelated-change"
	assertInputRejects(t, "exact context for another change", wrongScope)
	forged = good
	forged.DesignSources = slices.Clone(good.DesignSources)
	forged.DesignSources[2].Content = []byte("# Architecture estimate not in the captured file\n")
	forged.DesignManifest = inputDesignManifest(t, forged.DesignSources)
	assertInputRejects(t, "replacement design with internally valid manifest", forged)
	forged = good
	forged.DesignNodes = slices.Clone(good.DesignNodes)
	forged.DesignNodes[1].Paths = []string{inputFixtureProduct}
	assertInputRejects(t, "design byte witness claimed by two node slots", forged)
	forged = good
	forged.DesignNodes = slices.Clone(good.DesignNodes)
	forged.DesignNodes[1].Paths = []string{}
	assertInputRejects(t, "negative applicability with no evidence", forged)
	fixture.native.ProjectProduction = fixture.repository.capture(t, "unrelated-project")
	forged = good
	forged.Graph = buildInputIndex(t, fixture.native)
	assertInputRejects(t, "another project's index", forged)
}

func newInputIntegrationFixture(t *testing.T) inputIntegrationFixture {
	t.Helper()
	native := inputNativeRequest(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	repo := inputRepository{root, git}
	for _, file := range native.GoFiles {
		repo.write(t, file.Path, file.Content)
	}
	repo.write(t, native.SQLitePath, native.SQLiteSource)
	repo.write(t, native.Event.Path, native.Event.Source)
	repo.write(t, native.HTTP.Path, native.HTTP.Source)
	design := []DesignSource{
		{Path: inputFixtureProduct, Content: []byte("# Product Brief\nFixture-only migration scope.\n")},
		{Path: inputFixtureNA, Content: []byte("# Declared UI non-applicability rationale\nNo interaction selected; not authenticated.\n")},
		{Path: inputFixtureArch, Content: []byte("# Architecture\nCandidate preserves API compatibility.\n")},
	}
	for _, source := range design {
		repo.write(t, source.Path, source.Content)
	}
	repo.runGit(t, "init", "-q", "--object-format=sha1")
	repo.runGit(t, "add", "--", ".")
	repo.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic assessment input fixture")
	native.ProjectProduction = repo.capture(t, inputFixtureProject)
	snapshot := inputSnapshot(t, native.ProjectProduction)
	contextRequest, contextPackage := makeInputContext(t, snapshot)
	request := Request{
		ProjectProduction: native.ProjectProduction, ChangeID: inputFixtureChange,
		ContextRequest: contextRequest, ContextPackage: contextPackage,
		DesignManifest: inputDesignManifest(t, design), DesignSources: design, DesignNodes: inputDesignNodes(),
		Graph: buildInputIndex(t, native), Participants: ParticipantInput{
			DeclaredMinimum: "L3", AssessorRef: "person:reviewer", PrincipalDesignerRef: "person:designer",
		},
	}
	return inputIntegrationFixture{repo, request, native}
}

func inputDesignNodes() []DesignNodeInput {
	return []DesignNodeInput{
		{NodeID: "02", Status: "present", Paths: []string{inputFixtureProduct}},
		{NodeID: "03", Status: "declared_not_applicable", Reason: "no_ux_selected", Paths: []string{inputFixtureNA}},
		{NodeID: "04", Status: "unknown", Reason: "domain_design_unresolved", Paths: []string{}},
		{NodeID: "05", Status: "present", Paths: []string{inputFixtureArch}},
		{NodeID: "06", Status: "unknown", Reason: "data_design_unresolved", Paths: []string{}},
		{NodeID: "07", Status: "unknown", Reason: "api_design_unresolved", Paths: []string{}},
	}
}

func inputDesignManifest(t *testing.T, sources []DesignSource) []byte {
	t.Helper()
	items := make([]outputbinding.ManifestItem, 0, len(sources))
	for _, source := range sources {
		items = append(items, outputbinding.ManifestItem{
			Path: source.Path, Bytes: int64(len(source.Content)), SHA256: inputDigest(source.Content),
		})
	}
	manifest, err := outputbinding.SealManifest(items)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := outputbinding.CanonicalManifestJSON(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func makeInputContext(t *testing.T, snapshot projectsnapshot.Envelope) ([]byte, []byte) {
	t.Helper()
	var fixture struct {
		Request contextpackagecontract.BuildRequest `json:"request"`
	}
	if err := json.Unmarshal(readInputFixture(t, "context-package-v1.json"), &fixture); err != nil {
		t.Fatal(err)
	}
	request := fixture.Request
	request.TaskBinding.ProjectID = snapshot.Snapshot.ProjectID
	request.TaskBinding.RunID = snapshot.Snapshot.RunID
	request.TaskBinding.ChangeID = inputFixtureChange
	request.SourceBinding.SourceRevision = snapshot.Snapshot.SourceManifest.SourceRevision
	// Pin a distinct, asserted tree digest; neither equality nor real tree
	// alignment follows from carrying the same commit label as ADR-0070.
	request.SourceBinding.SourceTreeSHA256 = inputDigest([]byte("context-native asserted tree"))
	return assembleInputContext(t, &request)
}

func assembleInputContext(t *testing.T, request *contextpackagecontract.BuildRequest) ([]byte, []byte) {
	t.Helper()
	requestWire, err := contextpackagecontract.CanonicalRequestJSON(request)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := contextpackagecontract.Assemble(request, inputContextCounter{})
	if err != nil {
		t.Fatal(err)
	}
	packageWire, err := contextpackagecontract.CanonicalPackageJSON(pkg)
	if err != nil {
		t.Fatal(err)
	}
	return requestWire, packageWire
}

func forgeInputContextAccounting(t *testing.T, raw []byte) []byte {
	t.Helper()
	pkg := inputJSON(t, raw)
	accounting := inputObject(t, pkg, "accounting")
	if accounting["actual_tokens"] == json.Number("0") {
		t.Fatal("fixture has no selected projection tokens")
	}
	accounting["actual_tokens"] = 0
	pkg["context_sha256"] = ""
	pkg["context_sha256"] = inputDigest(append([]byte("forgeos.context-package.v1\x00"), inputCanonical(t, pkg)...))
	wire := inputCanonical(t, pkg)
	if _, err := contextpackagecontract.DecodeCanonicalPackage(wire); err != nil {
		t.Fatalf("expected structurally valid, independently re-sealed context: %v", err)
	}
	return wire
}

type inputFrozenIndex struct {
	Base struct {
		HTTP string `json:"http_source_base64url"`
	} `json:"base"`
	Common struct {
		GoProduction string `json:"go_dependency_production_base64url"`
		GoFiles      []struct {
			Path    string `json:"path"`
			Content string `json:"content_base64url"`
		} `json:"go_selected_files"`
		SQLitePath   string `json:"sqlite_path"`
		SQLiteConst  string `json:"sqlite_const_identifier"`
		SQLiteSource string `json:"sqlite_source_base64url"`
		EventPath    string `json:"event_path"`
		EventSource  string `json:"event_source_base64url"`
		HTTPPath     string `json:"http_path"`
	} `json:"common"`
}

func inputNativeRequest(t *testing.T) sourcealignedindex.ExtendedRequest {
	t.Helper()
	raw := readInputFixture(t, inputIndexFixture)
	if inputDigest(raw) != inputIndexDigest {
		t.Fatal("pinned v2 index witness drifted")
	}
	var fixture inputFrozenIndex
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	common := fixture.Common
	base := sourcealignedindex.ExtendedRequest{
		GoProduction: inputDecodeB64(t, common.GoProduction),
		SQLitePath:   common.SQLitePath, SQLiteConstant: common.SQLiteConst,
		SQLiteSource: inputDecodeB64(t, common.SQLiteSource),
		Event:        sourcealignedindex.ContractSource{Path: common.EventPath, Source: inputDecodeB64(t, common.EventSource)},
		HTTP:         sourcealignedindex.ContractSource{Path: common.HTTPPath, Source: inputDecodeB64(t, fixture.Base.HTTP)},
	}
	for _, file := range common.GoFiles {
		base.GoFiles = append(base.GoFiles, golexicalhttp.SourceFile{Path: file.Path, Content: inputDecodeB64(t, file.Content)})
	}
	return base
}

func inputDecodeB64(t *testing.T, raw string) []byte {
	t.Helper()
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	if err != nil || len(decoded) == 0 || base64.RawURLEncoding.EncodeToString(decoded) != raw {
		t.Fatal("bad frozen input bytes")
	}
	return decoded
}

func readInputFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (repo inputRepository) write(t *testing.T, path string, content []byte) {
	t.Helper()
	full := filepath.Join(repo.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (repo inputRepository) runGit(t *testing.T, arguments ...string) {
	t.Helper()
	args := append([]string{"-C", repo.root, "-c", "core.autocrlf=false", "-c", "core.hooksPath=" + os.DevNull}, arguments...)
	cmd := exec.Command(repo.git, args...)
	cmd.Env = []string{"PATH=" + filepath.Dir(repo.git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("temporary fixture Git %q: %v: %s", arguments, err, output)
	}
}

func (repo inputRepository) capture(t *testing.T, project string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	value, err := projectsnapshot.Capture(ctx, repo.root, []string{"PATH=" + filepath.Dir(repo.git)}, project, inputFixtureRun)
	if err != nil {
		t.Fatal(err)
	}
	return value.JSON()
}

func inputSnapshot(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	value, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value.Envelope()
}

func buildInputIndex(t *testing.T, request sourcealignedindex.ExtendedRequest) *sourcealignedindex.ExtendedProjection {
	t.Helper()
	index, err := sourcealignedindex.BuildExtended(request)
	if err != nil {
		t.Fatal(err)
	}
	return index
}

func buildInputWire(t *testing.T, request Request) ([]byte, map[string]any) {
	t.Helper()
	wire, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	return wire, inputJSON(t, wire)
}

func assertInputRejects(t *testing.T, reason string, request Request) {
	t.Helper()
	if wire, err := Build(request); err == nil || wire != nil {
		t.Fatalf("accepted %s: err=%v", reason, err)
	}
}

func inputObject(t *testing.T, object map[string]any, key string) map[string]any {
	t.Helper()
	child, ok := object[key].(map[string]any)
	if !ok {
		t.Fatalf("field %s is not an object: %v", key, object[key])
	}
	return child
}

func inputJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil {
		t.Fatal(err)
	}
	return object
}

func inputCanonical(t *testing.T, data any) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(data); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})
}

func inputDigest(raw []byte) string {
	value := sha256.Sum256(raw)
	return hex.EncodeToString(value[:])
}
