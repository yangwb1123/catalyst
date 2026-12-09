//go:build unix

package sourcealignedindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	fixtureIndexAPI      = "forgeos.governance.source-aligned-partial-observation-index/v1"
	fixtureIndexDomain   = "forgeos.governance.source-aligned-partial-observation-index.v1\x00"
	fixtureGoProfile     = "go-lexical-http-composed-view/v1"
	fixtureSQLiteProfile = "sqlite-migration-declarations/v1"
)

type expectedIndex struct {
	APIVersion               string               `json:"api_version"`
	Atomic                   *bool                `json:"atomic"`
	Canonicalization         string               `json:"canonicalization"`
	CrossSurfaceDependencies string               `json:"cross_surface_dependencies"`
	FreshnessStatus          string               `json:"freshness_status"`
	InventoryParity          string               `json:"inventory_parity"`
	ProjectID                string               `json:"project_id"`
	RunID                    string               `json:"run_id"`
	SourceAlignment          string               `json:"source_alignment"`
	SourceEnvelopeSHA256     string               `json:"source_envelope_sha256"`
	SourceManifestSHA256     string               `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string               `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string               `json:"system_knowledge_status"`
	Attachments              []expectedAttachment `json:"attachments"`
	MatchedPreimages         []expectedPreimage   `json:"matched_preimages"`
}

type expectedAttachment struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	Profile        string `json:"profile"`
	UpstreamSHA256 string `json:"upstream_sha256"`
}

type expectedPreimage struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	Profile       string `json:"profile"`
}

func TestSourceAlignedExactReplayAndIndependentCrosswalk(t *testing.T) {
	corpus := newAlignedFixture(t)
	wire := mustBuildIndex(t, corpus.request)
	observeIndex(t, wire, corpus.request)
	if err := Replay(wire, corpus.request); err != nil {
		t.Fatal(err)
	}
	// A second Git root has the same deterministic commit and read-only inputs.
	// The comparison applies to synthetic recordings, not production clocks.
	second := newAlignedFixture(t)
	if actual := mustBuildIndex(t, second.request); !bytes.Equal(actual, wire) {
		t.Fatal("independent synthetic fixture roots did not reproduce the same exact index")
	}
}

func mustBuildIndex(t *testing.T, request Request) []byte {
	t.Helper()
	wire, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func observeIndex(t *testing.T, wire []byte, request Request) {
	t.Helper()
	var actual expectedIndex
	if err := json.Unmarshal(wire, &actual); err != nil {
		t.Fatal(err)
	}
	if actual.APIVersion != fixtureIndexAPI || actual.Canonicalization != "forgeos.canonical-json/v1" ||
		actual.Atomic == nil || *actual.Atomic || actual.ProjectID != alignedProject || actual.RunID != alignedRun ||
		actual.SourceAlignment != "matched_input_preimages" || actual.InventoryParity != "not_evaluated" ||
		actual.CrossSurfaceDependencies != "unknown" || actual.FreshnessStatus != "unknown" ||
		actual.SystemKnowledgeStatus != "unknown" {
		t.Fatal("partial source alignment was missing or promoted beyond its authority")
	}
	capture := fixtureSpine(t, request.ProjectProduction)
	if actual.SourceEnvelopeSHA256 != capture.EnvelopeSHA256 ||
		actual.SourceManifestSHA256 != capture.Snapshot.SourceManifestSHA256 ||
		actual.SourceSnapshotSHA256 != capture.Snapshot.SnapshotSHA256 {
		t.Fatal("index changed or detached its exact ADR-0070 capture identity")
	}
	checkIndexAttachments(t, actual.Attachments, request, capture.EnvelopeSHA256)
	checkIndexPreimages(t, actual.MatchedPreimages, capture.Snapshot.SourceManifest.Entries, request)
	checkIndexSeal(t, wire)
}

func fixtureSpine(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	capture, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return capture.Envelope()
}

func checkIndexAttachments(t *testing.T, actual []expectedAttachment, request Request, sqliteUpstream string) {
	t.Helper()
	if len(actual) != 2 {
		t.Fatal("expected two distinctly scoped native attachments")
	}
	goProduction, err := gopackagedependencyobservationproducer.DecodeProduction(request.GoProduction)
	if err != nil {
		t.Fatal(err)
	}
	expected := [2]expectedAttachment{
		{digestBytes(request.GoView), fixtureGoProfile, goProduction.SHA256()},
		{digestBytes(request.SQLiteView), fixtureSQLiteProfile, sqliteUpstream},
	}
	for i, want := range expected {
		if actual[i] != want {
			t.Fatalf("attachment %d misbound: got %+v; want %+v", i, actual[i], want)
		}
	}
}

func checkIndexPreimages(t *testing.T, actual []expectedPreimage, entries []projectsnapshot.Entry, request Request) {
	t.Helper()
	crosswalk := make(map[string]projectsnapshot.Entry, len(entries))
	for _, entry := range entries {
		crosswalk[entry.Path] = entry
	}
	expected := make(map[string]expectedPreimage, len(request.GoFiles)+1)
	for _, file := range request.GoFiles {
		expected[file.Path] = checkExactSource(t, crosswalk[file.Path], file.Content, fixtureGoProfile)
	}
	expected[request.SQLitePath] = checkExactSource(t, crosswalk[request.SQLitePath], request.SQLiteSource, fixtureSQLiteProfile)
	if len(actual) != len(expected) {
		t.Fatalf("crosswalk has %d rows for %d consumed preimages", len(actual), len(expected))
	}
	for i, record := range actual {
		want, exists := expected[record.Path]
		if !exists || record != want || i > 0 && actual[i-1].Path >= record.Path {
			t.Fatalf("misbound, duplicate, or unordered crosswalk occurrence: %+v", record)
		}
	}
}

func checkExactSource(t *testing.T, entry projectsnapshot.Entry, raw []byte, profile string) expectedPreimage {
	t.Helper()
	digest := digestBytes(raw)
	if entry.Kind != "regular" || entry.Bytes != int64(len(raw)) ||
		entry.ContentSHA256 == nil || *entry.ContentSHA256 != digest {
		t.Fatalf("native output cannot be crosswalked to the exact source entry for %q", entry.Path)
	}
	return expectedPreimage{
		Bytes: int64(len(raw)), ContentSHA256: digest,
		EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256, Profile: profile,
	}
}

func checkIndexSeal(t *testing.T, wire []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 16 || !bytes.Equal(wire, jsonFields(t, fields)) {
		t.Fatal("index is not exact compact JSON with the expected outer fields")
	}
	seal := fields["index_sha256"]
	alternate := independentlySeal(t, fields)
	if !bytes.Equal(seal, fields["index_sha256"]) || !bytes.Equal(alternate, wire) {
		t.Fatal("index seal failed independent raw-byte verification")
	}
}

func jsonFields(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})
}

func TestIndependentSealOracleKeepsLiteralHTMLCharacters(t *testing.T) {
	const want = `{"path":"other<&>.rs"}`
	fields := map[string]json.RawMessage{"path": []byte(`"other<&>.rs"`)}
	if got := jsonFields(t, fields); !bytes.Equal(got, []byte(want)) {
		t.Fatalf("independent canonical encoding escaped admitted source path: %s", got)
	}
}

func independentlySeal(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	fields["index_sha256"] = json.RawMessage(`""`)
	digest := digestBytes(append([]byte(fixtureIndexDomain), jsonFields(t, fields)...))
	fields["index_sha256"] = json.RawMessage(`"` + digest + `"`)
	return jsonFields(t, fields)
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func assertRejectedIndex(t *testing.T, request Request, diagnostic string) {
	t.Helper()
	wire, err := Build(request)
	if err == nil || !strings.Contains(err.Error(), diagnostic) || wire != nil {
		t.Fatalf("expected no index and diagnostic %q, got %v", diagnostic, err)
	}
}
