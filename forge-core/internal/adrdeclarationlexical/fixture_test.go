package adrdeclarationlexical_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	projector "forgeos/forge-core/internal/adrdeclarationlexical"
	"forgeos/forge-core/internal/adrv2"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	fixtureAPI       = "forgeos.governance.source-bound-adr-declaration-fixture/v1"
	fixtureSemantics = "synthetic_capture_with_exact_proposed_and_legacy_adr_preimages"
	proposedSource   = "docs/contracts/fixtures/ADR-9001-proposed-boundary.md"
	proposedSHA256   = "b37dba8cc6d2750bb0ed73c7ee5b3ae61ad25551ec258584ed14618f1cb5c194"
	legacySource     = "docs/contracts/fixtures/legacy-governance-read-import-ADR-0001.md"
	legacySHA256     = "412064c813fcab0740827df6c6cd0eae2bb1b4837401d9224e1a29a5867b3fe4"
	legacyPath       = "docs/contracts/fixtures/ADR-0001-legacy-fixture.md"
	wrongBasename    = "docs/contracts/fixtures/ADR-9002-proposed-boundary.md"
	trackedAbsent    = "docs/contracts/fixtures/ADR-9003-tracked-absent.md"
)

type declarationFixture struct {
	APIVersion                 string `json:"api_version"`
	FixtureSemantics           string `json:"fixture_semantics"`
	LegacyPath                 string `json:"legacy_path"`
	LegacySourceBase64URL      string `json:"legacy_source_base64url"`
	Path                       string `json:"path"`
	ProjectProductionBase64URL string `json:"project_source_production_base64url"`
	ProjectionBase64URL        string `json:"projection_base64url"`
	RawSourceBase64URL         string `json:"raw_source_base64url"`
	WrongBasename              string `json:"wrong_basename_path"`
}

func TestFrozenADRDeclarationReplayIndependent(t *testing.T) {
	fixture := readDeclarationFixture(t)
	request := fixture.request(t)
	want := decodeFixtureBytes(t, fixture.ProjectionBase64URL)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	actual, err := projector.Project(request)
	if err != nil || !bytes.Equal(actual, want) {
		t.Fatalf("projection differs from independently generated golden: %v, output %s", err, actual)
	}
	if err := projector.Replay(want, request); err != nil {
		t.Fatalf("frozen declaration replay: %v", err)
	}
}

func TestFrozenADRDeclarationRejectsUnboundInputs(t *testing.T) {
	fixture := readDeclarationFixture(t)
	request := fixture.request(t)
	drift := sameSizedValidADR(t, request.ADRSource)
	for _, test := range []struct {
		name, path      string
		capture, source []byte
	}{
		{"same-size-byte-drift", request.Path, request.ProjectProduction, drift},
		{"path-alias", strings.Replace(request.Path, "contracts/", "contracts/../contracts/", 1), request.ProjectProduction, request.ADRSource},
		{"dot-prefix", "./" + request.Path, request.ProjectProduction, request.ADRSource},
		{"doubled-slash", strings.Replace(request.Path, "contracts/", "contracts//", 1), request.ProjectProduction, request.ADRSource},
		{"missing-path", "docs/contracts/fixtures/ADR-9998-missing.md", request.ProjectProduction, request.ADRSource},
		{"capture-trailing-lf", request.Path, append(bytes.Clone(request.ProjectProduction), '\n'), request.ADRSource},
		{"empty-capture", request.Path, nil, request.ADRSource},
		{"empty-source", request.Path, request.ProjectProduction, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			assertProjectionRejected(t, projector.Request{
				ProjectProduction: test.capture, ADRSource: test.source, Path: test.path,
			})
		})
	}
}

func sameSizedValidADR(t *testing.T, original []byte) []byte {
	t.Helper()
	const prefix, delimiter = "---\n", "\n---\n\n"
	front, body, ok := bytes.Cut(bytes.TrimPrefix(original, []byte(prefix)), []byte(delimiter))
	if !ok {
		t.Fatal("frozen ADR did not contain canonical frontmatter")
	}
	var authored map[string]json.RawMessage
	if err := json.Unmarshal(front, &authored); err != nil {
		t.Fatal(err)
	}
	authored["compatibility"] = bytes.Replace(authored["compatibility"], []byte("Legacy"), []byte("legacy"), 1)
	authored["self_sha256"] = json.RawMessage(`""`)
	preimage := encodeFixtureJSON(t, authored)
	digest := sha256.New()
	_, _ = digest.Write([]byte("forgeos.architecture-decision-record.v2\x00"))
	_, _ = digest.Write(preimage)
	_, _ = digest.Write([]byte{0})
	_, _ = digest.Write(body)
	authored["self_sha256"] = encodeFixtureJSON(t, hex.EncodeToString(digest.Sum(nil)))
	altered := bytes.Join([][]byte{[]byte(prefix), encodeFixtureJSON(t, authored), []byte(delimiter), body}, nil)
	if len(altered) != len(original) || bytes.Equal(altered, original) {
		t.Fatal("source drift must differ while preserving exact byte count")
	}
	if _, err := adrv2.ValidateDocument(filepath.Base(proposedSource), altered); err != nil {
		t.Fatalf("same-length source drift must still be independently valid ADR v2: %v", err)
	}
	return altered
}

func TestFrozenADRDeclarationRejectsBoundNonProposals(t *testing.T) {
	fixture := readDeclarationFixture(t)
	request := fixture.request(t)
	legacy := decodeFixtureBytes(t, fixture.LegacySourceBase64URL)
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	manifest := capture.Envelope().Snapshot.SourceManifest
	for _, test := range []struct {
		name, path string
		source     []byte
	}{
		{"known-file-with-wrong-adr-basename", fixture.WrongBasename, request.ADRSource},
		{"legacy-claims-acceptance", fixture.LegacyPath, legacy},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := fixtureEntry(t, manifest, test.path)
			sum := sha256.Sum256(test.source)
			if entry.Kind != "regular" || int64(len(test.source)) != entry.Bytes ||
				entry.ContentSHA256 == nil || *entry.ContentSHA256 != hex.EncodeToString(sum[:]) {
				t.Fatal("negative case must be an exact captured regular-source binding")
			}
			assertProjectionRejected(t, projector.Request{
				ProjectProduction: request.ProjectProduction, ADRSource: test.source, Path: test.path,
			})
		})
	}
	if entry := fixtureEntry(t, manifest, trackedAbsent); entry.Kind != "tracked_absent" {
		t.Fatalf("tracked-absent fixture has wrong entry kind: %q", entry.Kind)
	}
	request.Path = trackedAbsent
	assertProjectionRejected(t, request)
}

func TestFrozenADRDeclarationReplayRejectsForgedProjection(t *testing.T) {
	fixture := readDeclarationFixture(t)
	request := fixture.request(t)
	expected := decodeFixtureBytes(t, fixture.ProjectionBase64URL)
	for _, test := range []struct {
		name string
		data []byte
	}{
		{"self-consistent-forged-project", resealWrongProject(t, expected)},
		{"trailing-lf", append(bytes.Clone(expected), '\n')},
		{"empty-output", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := projector.Replay(test.data, request); err == nil {
				t.Fatal("expected replay to reject mismatched report")
			}
		})
	}
}

func resealWrongProject(t *testing.T, expected []byte) []byte {
	t.Helper()
	var report map[string]json.RawMessage
	if err := json.Unmarshal(expected, &report); err != nil {
		t.Fatal(err)
	}
	report["project_id"] = json.RawMessage(`"other-project"`)
	report["declaration_sha256"] = json.RawMessage(`""`)
	preimage := encodeFixtureJSON(t, report)
	const domain = "forgeos.governance.source-bound-adr-declaration.v1\x00"
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(preimage)
	report["declaration_sha256"] = encodeFixtureJSON(t, hex.EncodeToString(hash.Sum(nil)))
	forged := encodeFixtureJSON(t, report)
	if bytes.Equal(forged, expected) {
		t.Fatal("forged report must differ from golden")
	}
	return forged
}

func encodeFixtureJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertProjectionRejected(t *testing.T, request projector.Request) {
	t.Helper()
	if raw, err := projector.Project(request); err == nil || raw != nil {
		t.Fatalf("invalid input must return only an error; output=%s error=%v", raw, err)
	}
}

func fixtureEntry(t *testing.T, manifest projectsnapshot.SourceManifest, path string) projectsnapshot.Entry {
	t.Helper()
	for _, entry := range manifest.Entries {
		if entry.Path == path {
			return entry
		}
	}
	t.Fatalf("synthetic capture missing deliberate entry %q", path)
	return projectsnapshot.Entry{}
}

func readDeclarationFixture(t *testing.T) declarationFixture {
	t.Helper()
	raw := readRepositoryFixture(t, "docs/contracts/fixtures/source-bound-adr-declaration-v1.json")
	var fixture declarationFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) {
		t.Fatalf("fixture wrapper is not the closed canonical format: %v", err)
	}
	if fixture.APIVersion != fixtureAPI || fixture.FixtureSemantics != fixtureSemantics ||
		fixture.Path != proposedSource || fixture.LegacyPath != legacyPath || fixture.WrongBasename != wrongBasename {
		t.Fatal("unexpected fixture provenance or selection")
	}
	assertExactRepositorySample(t, proposedSource, proposedSHA256, fixture.RawSourceBase64URL)
	assertExactRepositorySample(t, legacySource, legacySHA256, fixture.LegacySourceBase64URL)
	return fixture
}

func (fixture declarationFixture) request(t *testing.T) projector.Request {
	t.Helper()
	return projector.Request{
		Path: fixture.Path, ProjectProduction: decodeFixtureBytes(t, fixture.ProjectProductionBase64URL),
		ADRSource: decodeFixtureBytes(t, fixture.RawSourceBase64URL),
	}
}

func assertExactRepositorySample(t *testing.T, path, pin, encoded string) {
	t.Helper()
	raw := decodeFixtureBytes(t, encoded)
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != pin || !bytes.Equal(raw, readRepositoryFixture(t, path)) {
		t.Fatalf("fixture did not preserve the pinned repository source at %s", path)
	}
}

func readRepositoryFixture(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func decodeFixtureBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		t.Fatal("fixture contains noncanonical or empty Base64URL")
	}
	return raw
}
