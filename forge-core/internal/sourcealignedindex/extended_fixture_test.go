//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
)

const (
	refreshGoldenPath      = "../../../docs/contracts/fixtures/source-aligned-partial-observation-index-refresh-v2.json"
	refreshGoldenAPI       = "forgeos.governance.source-aligned-partial-observation-index-refresh-fixture/v2"
	refreshGoldenSemantics = "frozen_synthetic_same_head_capture_with_one_http_declaration_edit_not_current"
	refreshGoldenSHA256    = "e511aacfe6ee00ede99708066d18a32e6be26e70eedfd4d76a9226e44ea12481"
	refreshGoldenBaseSHA   = "4def1b5f9e5d3bfed237db2b39b2bbaa67c62034b9c6158516c866e7ef7790c9"
	refreshGoldenNextSHA   = "dfda85f21d27eb8319546f8314a74d4516424e5dad13a4de997c96f910f7913e"
	refreshIndexSealDomain = "forgeos.governance.source-aligned-partial-observation-index.v2\x00"
)

type refreshGolden struct {
	APIVersion       string              `json:"api_version"`
	Base             refreshGoldenState  `json:"base"`
	Common           refreshGoldenCommon `json:"common"`
	FixtureSemantics string              `json:"fixture_semantics"`
	Next             refreshGoldenState  `json:"next"`
}

type refreshGoldenState struct {
	ExpectedIndexBase64URL           string `json:"expected_index_base64url"`
	HTTPSourceBase64URL              string `json:"http_source_base64url"`
	ProjectSourceProductionBase64URL string `json:"project_source_production_base64url"`
}

type refreshGoldenCommon struct {
	EventPath                       string                `json:"event_path"`
	EventSourceBase64URL            string                `json:"event_source_base64url"`
	GoDependencyProductionBase64URL string                `json:"go_dependency_production_base64url"`
	GoSelectedFiles                 []alignedGoldenSource `json:"go_selected_files"`
	HTTPPath                        string                `json:"http_path"`
	SQLiteConstIdentifier           string                `json:"sqlite_const_identifier"`
	SQLitePath                      string                `json:"sqlite_path"`
	SQLiteSourceBase64URL           string                `json:"sqlite_source_base64url"`
}

func TestSourceAlignedExtendedFrozenRefresh(t *testing.T) {
	raw, err := os.ReadFile(refreshGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if digestBytes(raw) != refreshGoldenSHA256 {
		t.Fatal("frozen v2 refresh recording drifted")
	}
	recording := decodeRefreshGolden(t, raw)
	base, next := recording.requests(t)
	assertSingleHTTPEdit(t, base, next)
	before := decodeAlignedBase64(t, recording.Base.ExpectedIndexBase64URL)
	after := decodeAlignedBase64(t, recording.Next.ExpectedIndexBase64URL)
	if digestBytes(before) != refreshGoldenBaseSHA || digestBytes(after) != refreshGoldenNextSHA {
		t.Fatal("frozen native index bytes drifted")
	}
	verifyRefreshPair(t, base, next, before, after)
}

func decodeRefreshGolden(t *testing.T, raw []byte) refreshGolden {
	t.Helper()
	var value refreshGolden
	if len(raw) == 0 || len(raw) > 32<<20 {
		t.Fatal("extended refresh fixture wrapper outside its size bound")
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(raw, canonical) || value.APIVersion != refreshGoldenAPI ||
		value.FixtureSemantics != refreshGoldenSemantics || value.Common.SQLitePath != alignedSQLite ||
		value.Common.SQLiteConstIdentifier != alignedConstant ||
		value.Common.EventPath != "docs/contracts/forge-prompt-accepted-audit-v1.schema.json" ||
		value.Common.HTTPPath != "docs/contracts/fixtures/openapi-taskd-contract-source.json" ||
		len(value.Common.GoSelectedFiles) < 2 {
		t.Fatal("extended refresh fixture is not the exact canonical synthetic recording")
	}
	return value
}

func (value refreshGolden) requests(t *testing.T) (ExtendedRequest, ExtendedRequest) {
	t.Helper()
	shared := value.Common.request(t)
	base, next := shared, shared
	base.ProjectProduction = decodeAlignedBase64(t, value.Base.ProjectSourceProductionBase64URL)
	base.HTTP.Source = decodeAlignedBase64(t, value.Base.HTTPSourceBase64URL)
	next.ProjectProduction = decodeAlignedBase64(t, value.Next.ProjectSourceProductionBase64URL)
	next.HTTP.Source = decodeAlignedBase64(t, value.Next.HTTPSourceBase64URL)
	return base, next
}

func (common refreshGoldenCommon) request(t *testing.T) ExtendedRequest {
	t.Helper()
	files := make([]golexicalhttp.SourceFile, len(common.GoSelectedFiles))
	for i, file := range common.GoSelectedFiles {
		if i > 0 && common.GoSelectedFiles[i-1].Path >= file.Path {
			t.Fatal("extended fixture Go paths are not strictly sorted")
		}
		files[i] = golexicalhttp.SourceFile{Path: file.Path, Content: decodeAlignedBase64(t, file.ContentBase64URL)}
	}
	return ExtendedRequest{
		GoProduction: decodeAlignedBase64(t, common.GoDependencyProductionBase64URL), GoFiles: files,
		SQLitePath: common.SQLitePath, SQLiteConstant: common.SQLiteConstIdentifier,
		SQLiteSource: decodeAlignedBase64(t, common.SQLiteSourceBase64URL),
		Event:        ContractSource{Path: common.EventPath, Source: decodeAlignedBase64(t, common.EventSourceBase64URL)},
		HTTP:         ContractSource{Path: common.HTTPPath},
	}
}

func verifyRefreshPair(t *testing.T, base, next ExtendedRequest, before, after []byte) {
	t.Helper()
	checkRefreshSeal(t, before)
	checkRefreshSeal(t, after)
	previous := buildExtendedFixture(t, base)
	if !bytes.Equal(previous.JSON(), before) || ReplayExtended(before, base) != nil {
		t.Fatal("base capture differs from its frozen exact cold wire")
	}
	warm, reuse, err := RefreshExtended(previous, next)
	if err != nil || !bytes.Equal(warm.JSON(), after) ||
		reuse != (Reuse{Go: true, SQLite: true, Event: true}) {
		t.Fatalf("changed HTTP declaration was reused or warm output diverged: %+v, %v", reuse, err)
	}
	if ReplayExtended(after, next) != nil || ReplayExtended(after, base) == nil ||
		ReplayExtended(before, next) == nil || bytes.Equal(before, after) {
		t.Fatal("cold replay accepted swapped capture wires or failed the new exact output")
	}
}

func checkRefreshSeal(t *testing.T, wire []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(wire, &fields); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wire, jsonFields(t, fields)) {
		t.Fatal("v2 fixture index is not exact compact ordered JSON")
	}
	want := fields["index_sha256"]
	fields["index_sha256"] = json.RawMessage(`""`)
	actual := digestBytes(append([]byte(refreshIndexSealDomain), jsonFields(t, fields)...))
	if string(want) != `"`+actual+`"` {
		t.Fatal("v2 fixture index failed independent domain seal verification")
	}
}

func assertSingleHTTPEdit(t *testing.T, base, next ExtendedRequest) {
	t.Helper()
	raw := base.HTTP.Source
	if bytes.Count(raw, []byte(`"listTasks"`)) != 1 || len(raw) != len(next.HTTP.Source) ||
		!bytes.Equal(next.HTTP.Source, bytes.Replace(raw, []byte(`"listTasks"`), []byte(`"scanTasks"`), 1)) {
		t.Fatal("recording does not contain the same-size requested HTTP declaration edit")
	}
	prior := fixtureSpine(t, base.ProjectProduction).Snapshot.SourceManifest
	actual := fixtureSpine(t, next.ProjectProduction).Snapshot.SourceManifest
	if prior.SourceRevision != actual.SourceRevision || prior.SourceManifestSHA256 == actual.SourceManifestSHA256 ||
		len(prior.Entries) != len(actual.Entries) {
		t.Fatal("recording did not change a manifest preimage while retaining Git HEAD and entry count")
	}
	changed := false
	for i, old := range prior.Entries {
		current := actual.Entries[i]
		if old.Path != current.Path || old.Bytes != current.Bytes ||
			(old.EntrySHA256 != current.EntrySHA256) != (old.Path == base.HTTP.Path) {
			t.Fatalf("unexpected source entry change: %q", old.Path)
		}
		if old.Path == base.HTTP.Path {
			if old.ContentSHA256 == nil || current.ContentSHA256 == nil ||
				*old.ContentSHA256 != digestBytes(base.HTTP.Source) ||
				*current.ContentSHA256 != digestBytes(next.HTTP.Source) {
				t.Fatal("capture did not record the exact HTTP declaration preimages")
			}
			changed = true
		}
	}
	if !changed {
		t.Fatal("selected HTTP declaration was absent from the paired capture")
	}
}

// Generate only when requested, to a previously nonexistent absolute path:
// FORGE_WRITE_SOURCE_ALIGNED_REFRESH_FIXTURE=/abs/new.json go test ./internal/sourcealignedindex -run '^TestGenerateSourceAlignedRefreshFixture$' -count=1
func TestGenerateSourceAlignedRefreshFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_SOURCE_ALIGNED_REFRESH_FIXTURE")
	if destination == "" {
		t.Skip("frozen refresh witness generation is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	corpus, base := extendedCorpus(t)
	next := base
	next.HTTP.Source = bytes.Replace(base.HTTP.Source, []byte(`"listTasks"`), []byte(`"scanTasks"`), 1)
	writeAlignedSource(t, corpus.root, next.HTTP.Path, next.HTTP.Source)
	next.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	assertSingleHTTPEdit(t, base, next)
	baseWire := buildExtendedFixture(t, base).JSON()
	nextWire := buildExtendedFixture(t, next).JSON()
	verifyRefreshPair(t, base, next, baseWire, nextWire)
	recordRefreshGolden(t, destination, refreshGolden{
		APIVersion: refreshGoldenAPI, FixtureSemantics: refreshGoldenSemantics,
		Common: recordRefreshCommon(base), Base: recordRefreshState(base, baseWire), Next: recordRefreshState(next, nextWire),
	})
}

func recordRefreshCommon(request ExtendedRequest) refreshGoldenCommon {
	encode := base64.RawURLEncoding.EncodeToString
	files := make([]alignedGoldenSource, len(request.GoFiles))
	for i, file := range request.GoFiles {
		files[i] = alignedGoldenSource{Path: file.Path, ContentBase64URL: encode(file.Content)}
	}
	return refreshGoldenCommon{
		EventPath: request.Event.Path, EventSourceBase64URL: encode(request.Event.Source),
		GoDependencyProductionBase64URL: encode(request.GoProduction), GoSelectedFiles: files, HTTPPath: request.HTTP.Path,
		SQLitePath: request.SQLitePath, SQLiteConstIdentifier: request.SQLiteConstant, SQLiteSourceBase64URL: encode(request.SQLiteSource),
	}
}

func recordRefreshState(request ExtendedRequest, wire []byte) refreshGoldenState {
	encode := base64.RawURLEncoding.EncodeToString
	return refreshGoldenState{
		ExpectedIndexBase64URL: encode(wire), HTTPSourceBase64URL: encode(request.HTTP.Source),
		ProjectSourceProductionBase64URL: encode(request.ProjectProduction),
	}
}

func recordRefreshGolden(t *testing.T, destination string, value refreshGolden) {
	t.Helper()
	canonical, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := target.Write(canonical)
	closeErr := target.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("record extended synthetic fixture: write=%v close=%v", writeErr, closeErr)
	}
}
