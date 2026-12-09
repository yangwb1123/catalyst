//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/releaseworkflowlexical"
)

const overlayTestEvent = "docs/contracts/fixtures/source-bound-event-topology-prescan-v1.json"

type overlayIntegrationFixture struct {
	corpus  alignedFixture
	request ExtendedRequest
	inputs  OverlayInputs
	sources map[string][]byte
}

type overlayObservedEvidence struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type overlayObservedAttachment struct {
	APIVersion        string                    `json:"api_version"`
	ArtifactSHA256    string                    `json:"artifact_sha256"`
	NativeSHA256      string                    `json:"native_sha256"`
	ObservationStatus string                    `json:"observation_status"`
	Profile           string                    `json:"profile"`
	Witnesses         []overlayObservedEvidence `json:"witnesses"`
}

type overlayObservedReport struct {
	Attachments              []overlayObservedAttachment `json:"attachments"`
	Atomic                   bool                        `json:"atomic"`
	Authority                string                      `json:"authority"`
	BaseIndex                overlayObservedBase         `json:"base_index"`
	CoverageAggregation      string                      `json:"coverage_aggregation"`
	CrossSurfaceDependencies string                      `json:"cross_surface_dependencies"`
	FreshnessStatus          string                      `json:"freshness_status"`
	G3Eligible               bool                        `json:"g3_eligible"`
	InvestigationRequired    bool                        `json:"investigation_required"`
	ProjectID                string                      `json:"project_id"`
	RunID                    string                      `json:"run_id"`
	SourceEnvelopeSHA256     string                      `json:"source_envelope_sha256"`
	SourceManifestSHA256     string                      `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string                      `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string                      `json:"system_knowledge_status"`
}

type overlayObservedBase struct {
	APIVersion     string `json:"api_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	IndexSHA256    string `json:"index_sha256"`
}

func TestOverlayIntegrationBindsTwoIndependentNativeProjections(t *testing.T) {
	fixture := newOverlayIntegrationFixture(t)
	index := buildExtendedFixture(t, fixture.request)
	before := index.JSON()
	raw, err := BuildObservationOverlay(index, fixture.request.ProjectProduction, fixture.inputs)
	if err != nil {
		t.Fatal(err)
	}
	var report overlayObservedReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	envelope := fixtureSpine(t, fixture.request.ProjectProduction)
	assertOverlayReportScope(t, report, envelope, before)
	assertOverlayNativeAttachments(t, fixture, report.Attachments, envelope)
	if !bytes.Equal(index.JSON(), before) || ReplayExtended(before, fixture.request) != nil ||
		ReplayObservationOverlay(raw, fixture.request, fixture.inputs) != nil {
		t.Fatal("overlay changed v2 bytes or failed independent cold reconstruction")
	}
	checkOverlayIntegrationRejections(t, fixture, index, raw)
}

func assertOverlayReportScope(t *testing.T, report overlayObservedReport, env projectsnapshot.Envelope, before []byte) {
	t.Helper()
	if report.ProjectID != alignedProject || report.RunID != alignedRun ||
		report.SourceEnvelopeSHA256 != env.EnvelopeSHA256 ||
		report.SourceManifestSHA256 != env.Snapshot.SourceManifestSHA256 ||
		report.SourceSnapshotSHA256 != env.Snapshot.SnapshotSHA256 {
		t.Fatal("overlay lost the identity of the one shared capture")
	}
	if report.Atomic || report.Authority != "none" || report.G3Eligible || !report.InvestigationRequired ||
		report.FreshnessStatus != "unknown" || report.SystemKnowledgeStatus != "unknown" ||
		report.CrossSurfaceDependencies != "unknown" || report.CoverageAggregation != "not_performed" {
		t.Fatal("independent declarations were promoted to complete, current or authoritative knowledge")
	}
	var base struct {
		APIVersion  string `json:"api_version"`
		IndexSHA256 string `json:"index_sha256"`
	}
	if err := json.Unmarshal(before, &base); err != nil {
		t.Fatal(err)
	}
	if report.BaseIndex.APIVersion != base.APIVersion || report.BaseIndex.IndexSHA256 != base.IndexSHA256 ||
		report.BaseIndex.ArtifactSHA256 != digestBytes(before) || len(base.IndexSHA256) != 64 {
		t.Fatal("overlay lost the native v2 index identity or used its seal in place of the raw digest")
	}
}

type overlayNativeFixture struct {
	raw    []byte
	field  string
	status string
	paths  []string
}

func assertOverlayNativeAttachments(t *testing.T, fixture overlayIntegrationFixture,
	attachments []overlayObservedAttachment, env projectsnapshot.Envelope) {
	t.Helper()
	want := overlayNativeFixtures(t, fixture)
	if len(attachments) != len(want) {
		t.Fatalf("expected release and event attachments, got %d", len(attachments))
	}
	for i, attachment := range attachments {
		native, found := want[attachment.APIVersion]
		if !found || attachment.Profile == "" || i > 0 && attachments[i-1].Profile >= attachment.Profile {
			t.Fatal("attachment profile order, version, or uniqueness drifted")
		}
		delete(want, attachment.APIVersion)
		var digests map[string]json.RawMessage
		if err := json.Unmarshal(native.raw, &digests); err != nil {
			t.Fatal(err)
		}
		var nativeSeal string
		if err := json.Unmarshal(digests[native.field], &nativeSeal); err != nil {
			t.Fatal(err)
		}
		if attachment.ArtifactSHA256 != digestBytes(native.raw) || len(nativeSeal) != 64 ||
			attachment.NativeSHA256 != nativeSeal || attachment.ObservationStatus != native.status {
			t.Fatalf("attachment failed to preserve distinct raw and native seals or covered scope: %s", attachment.APIVersion)
		}
		assertOverlayWitnesses(t, fixture, env, attachment.Witnesses, native.paths)
	}
}

func assertOverlayWitnesses(t *testing.T, fixture overlayIntegrationFixture, env projectsnapshot.Envelope,
	witnesses []overlayObservedEvidence, want []string) {
	t.Helper()
	if len(witnesses) != len(want) {
		t.Fatalf("wrong captured witness count: got %d, want %d", len(witnesses), len(want))
	}
	captured := make(map[string]projectsnapshot.Entry)
	for _, entry := range env.Snapshot.SourceManifest.Entries {
		captured[entry.Path] = entry
	}
	for i, row := range witnesses {
		if row.Path != want[i] {
			t.Fatalf("wrong witness path at %d: got %s, want %s", i, row.Path, want[i])
		}
		entry := captured[row.Path]
		source := fixture.sources[row.Path]
		if len(source) == 0 || entry.Kind != "regular" || entry.ContentSHA256 == nil ||
			row.Bytes != int64(len(source)) || row.Bytes != entry.Bytes || row.ContentSHA256 != *entry.ContentSHA256 ||
			row.ContentSHA256 != digestBytes(source) || row.EntrySHA256 != entry.EntrySHA256 || row.PathSHA256 != entry.PathSHA256 {
			t.Fatalf("witness is not backed by the exact shared captured source: %s", row.Path)
		}
	}
}

func overlayNativeFixtures(t *testing.T, fixture overlayIntegrationFixture) map[string]overlayNativeFixture {
	t.Helper()
	production, inputs := fixture.request.ProjectProduction, fixture.inputs
	release, err := releaseworkflowlexical.Project(production, inputs.ReleaseWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	query := inputs.Event
	events, err := eventtopology.Build(eventtopology.Request{
		ProjectProduction: production, Documents: query.Documents, RegistryPath: query.RegistryPath,
		RegistrySource: query.RegistrySource, Sender: query.Sender, ExpectedConsumerRoles: query.ExpectedConsumerRoles,
	})
	if err != nil {
		t.Fatal(err)
	}
	eventPaths := []string{query.RegistryPath}
	for _, document := range query.Documents {
		eventPaths = append(eventPaths, document.Path)
	}
	slices.Sort(eventPaths)
	return map[string]overlayNativeFixture{
		"forgeos.governance.source-bound-release-workflow-declarations/v1": {release, "declarations_sha256", "partial", []string{releaseworkflowlexical.WorkflowPath}},
		"forgeos.governance.source-bound-event-topology-prescan/v1":        {events, "report_sha256", "unknown", eventPaths},
	}
}

func checkOverlayIntegrationRejections(t *testing.T, fixture overlayIntegrationFixture, index *ExtendedProjection, raw []byte) {
	t.Helper()
	unchangedHead := fixture.corpus.runGit(t, "rev-parse", "HEAD")
	writeAlignedSource(t, fixture.corpus.root, "overlay-worktree-note.txt", []byte("same HEAD, different capture\n"))
	current := captureDriftSnapshot(t, fixture.corpus, alignedProject, alignedRun)
	if unchangedHead != fixture.corpus.runGit(t, "rev-parse", "HEAD") || bytes.Equal(current, fixture.request.ProjectProduction) {
		t.Fatal("fixture did not produce distinct captures of the same HEAD")
	}
	if stale, err := BuildObservationOverlay(index, current, fixture.inputs); err == nil || stale != nil {
		t.Fatal("overlay accepted a stale v2 capture with the same project, run, HEAD and selected files")
	}
	rebound := fixture.request
	rebound.ProjectProduction = current
	newIndex := buildExtendedFixture(t, rebound)
	currentWire, err := BuildObservationOverlay(newIndex, current, fixture.inputs)
	if err != nil || bytes.Equal(raw, currentWire) || ReplayObservationOverlay(raw, rebound, fixture.inputs) == nil {
		t.Fatal("fresh source capture did not rebind the overlay or let old output replay")
	}
	forged := reSealOverlayG3(t, raw)
	if bytes.Equal(raw, forged) || ReplayObservationOverlay(forged, fixture.request, fixture.inputs) == nil {
		t.Fatal("overlay replay accepted a re-sealed caller-asserted G3 verdict")
	}
}

func reSealOverlayG3(t *testing.T, raw []byte) []byte {
	t.Helper()
	const domain = "forgeos.governance.source-aligned-observation-overlay.v1\x00"
	assertOverlayCompactJSON(t, raw)
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	nativeSeal := fields["overlay_sha256"]
	fields["overlay_sha256"] = json.RawMessage(`""`)
	digest := digestBytes(append([]byte(domain), jsonFields(t, fields)...))
	fields["overlay_sha256"] = json.RawMessage(`"` + digest + `"`)
	if !bytes.Equal(nativeSeal, fields["overlay_sha256"]) || !bytes.Equal(raw, jsonFields(t, fields)) {
		t.Fatal("overlay wire failed the independent compact JSON / domain SHA-256 oracle")
	}
	fields["g3_eligible"], fields["overlay_sha256"] = json.RawMessage(`true`), json.RawMessage(`""`)
	digest = digestBytes(append([]byte(domain), jsonFields(t, fields)...))
	fields["overlay_sha256"] = json.RawMessage(`"` + digest + `"`)
	return jsonFields(t, fields)
}

func assertOverlayCompactJSON(t *testing.T, raw []byte) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})) {
		t.Fatal("overlay did not preserve recursive canonical field order")
	}
}

func newOverlayIntegrationFixture(t *testing.T) overlayIntegrationFixture {
	t.Helper()
	base := decodeImpactGolden(t, readOverlayFixtureFile(t, impactGoldenPath))
	request, _ := base.requests(t)
	inputs, sources := overlayFixtureInputs(t)
	for _, input := range request.GoFiles {
		sources[input.Path] = input.Content
	}
	for _, input := range []ContractSource{request.Event, request.HTTP, {Path: request.SQLitePath, Source: request.SQLiteSource}} {
		sources[input.Path] = input.Source
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	corpus := alignedFixture{root: root, git: git}
	for path, raw := range sources {
		writeAlignedSource(t, root, path, raw)
	}
	corpus.runGit(t, "init", "-q", "--object-format=sha1")
	corpus.runGit(t, "add", "--", ".")
	corpus.runGit(t, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic combined overlay source fixture")
	request.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	return overlayIntegrationFixture{corpus, request, inputs, sources}
}

func overlayFixtureInputs(t *testing.T) (OverlayInputs, map[string][]byte) {
	t.Helper()
	sources := make(map[string][]byte)
	path := releaseworkflowlexical.WorkflowPath
	sources[path] = readOverlayFixtureFile(t, filepath.Join("..", "..", "..", filepath.FromSlash(path)))
	result := OverlayInputs{
		ReleaseWorkflow: sources[path],
		Event:           overlayFixtureEvent(t, sources),
	}
	return result, sources
}

func overlayFixtureEvent(t *testing.T, sources map[string][]byte) *EventOverlayInput {
	t.Helper()
	var recorded struct {
		Documents []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
		ExpectedConsumerRoles []string               `json:"expected_consumer_roles"`
		RegistryPath          string                 `json:"registry_path"`
		RegistrySource        string                 `json:"registry_source_base64url"`
		Sender                eventtopology.Endpoint `json:"sender"`
	}
	raw := readOverlayFixtureFile(t, filepath.Join("..", "..", "..", overlayTestEvent))
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	if len(recorded.Documents) != 4 || len(recorded.ExpectedConsumerRoles) != 3 || recorded.RegistryPath == "" {
		t.Fatal("synthetic event fixture lost its documented scope")
	}
	sources[recorded.RegistryPath] = decodeAlignedBase64(t, recorded.RegistrySource)
	query := &EventOverlayInput{
		RegistryPath: recorded.RegistryPath, RegistrySource: sources[recorded.RegistryPath],
		Sender: recorded.Sender, ExpectedConsumerRoles: recorded.ExpectedConsumerRoles,
	}
	for _, document := range recorded.Documents {
		sources[document.Path] = decodeAlignedBase64(t, document.Source)
		query.Documents = append(query.Documents, eventtopology.DocumentSource{Path: document.Path, Source: sources[document.Path]})
	}
	return query
}

func readOverlayFixtureFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
