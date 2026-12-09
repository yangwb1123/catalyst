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
	alignedGoldenPath      = "../../../docs/contracts/fixtures/source-aligned-partial-observation-index-v1.json"
	alignedGoldenAPI       = "forgeos.governance.source-aligned-partial-observation-index-fixture/v1"
	alignedGoldenSemantics = "frozen_synthetic_git_capture_with_aligned_preimages_not_current"
	alignedGoldenSHA256    = "9f2d03a18e2a1c13ba8f8f8869e6cf1f7d1de31722d849ce9af866ec87886d50"
)

type alignedGolden struct {
	APIVersion                       string                `json:"api_version"`
	ExpectedIndexBase64URL           string                `json:"expected_index_base64url"`
	FixtureSemantics                 string                `json:"fixture_semantics"`
	GoComposedViewBase64URL          string                `json:"go_composed_view_base64url"`
	GoDependencyProductionBase64URL  string                `json:"go_dependency_production_base64url"`
	GoSelectedFiles                  []alignedGoldenSource `json:"go_selected_files"`
	ProjectSourceProductionBase64URL string                `json:"project_source_production_base64url"`
	SQLiteConstIdentifier            string                `json:"sqlite_const_identifier"`
	SQLiteDeclarationBase64URL       string                `json:"sqlite_declaration_base64url"`
	SQLitePath                       string                `json:"sqlite_path"`
	SQLiteSourceBase64URL            string                `json:"sqlite_source_base64url"`
}

type alignedGoldenSource struct {
	ContentBase64URL string `json:"content_base64url"`
	Path             string `json:"path"`
}

func TestSourceAlignedFrozenInputReplaysWithoutCapture(t *testing.T) {
	raw, err := os.ReadFile(alignedGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if digestBytes(raw) != alignedGoldenSHA256 {
		t.Fatal("recorded source-aligned witness bytes drifted")
	}
	golden := decodeAlignedGolden(t, raw)
	expected := decodeAlignedBase64(t, golden.ExpectedIndexBase64URL)
	request := golden.request(t)
	observeIndex(t, expected, request)
	if err := Replay(expected, request); err != nil {
		t.Fatal(err)
	}
}

func decodeAlignedGolden(t *testing.T, raw []byte) alignedGolden {
	t.Helper()
	var value alignedGolden
	if len(raw) == 0 || len(raw) > 32<<20 {
		t.Fatal("fixture wrapper outside size bound")
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(raw, canonical) || value.APIVersion != alignedGoldenAPI ||
		value.FixtureSemantics != alignedGoldenSemantics || value.SQLitePath != alignedSQLite ||
		value.SQLiteConstIdentifier != alignedConstant || len(value.GoSelectedFiles) < 2 {
		t.Fatal("source-aligned fixture is not the exact frozen synthetic recording")
	}
	return value
}

func (value alignedGolden) request(t *testing.T) Request {
	t.Helper()
	files := make([]golexicalhttp.SourceFile, len(value.GoSelectedFiles))
	for i, file := range value.GoSelectedFiles {
		if i > 0 && value.GoSelectedFiles[i-1].Path >= file.Path {
			t.Fatal("fixture Go paths are not strictly sorted")
		}
		files[i] = golexicalhttp.SourceFile{Path: file.Path, Content: decodeAlignedBase64(t, file.ContentBase64URL)}
	}
	return Request{
		ProjectProduction: decodeAlignedBase64(t, value.ProjectSourceProductionBase64URL),
		GoProduction:      decodeAlignedBase64(t, value.GoDependencyProductionBase64URL),
		GoFiles:           files,
		GoView:            decodeAlignedBase64(t, value.GoComposedViewBase64URL),
		SQLitePath:        value.SQLitePath,
		SQLiteConstant:    value.SQLiteConstIdentifier,
		SQLiteSource:      decodeAlignedBase64(t, value.SQLiteSourceBase64URL),
		SQLiteView:        decodeAlignedBase64(t, value.SQLiteDeclarationBase64URL),
	}
}

func decodeAlignedBase64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if value == "" || err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		t.Fatal("expected non-empty exact unpadded base64url bytes")
	}
	return raw
}

// Explicit recording only:
// FORGE_WRITE_SOURCE_ALIGNED_FIXTURE=/abs/new.json go test ./internal/sourcealignedindex -run '^TestGenerateSourceAlignedFixture$' -count=1
func TestGenerateSourceAlignedFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_SOURCE_ALIGNED_FIXTURE")
	if destination == "" {
		t.Skip("frozen witness generation is explicitly opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a clean absolute path to a new file")
	}
	corpus := newAlignedFixture(t)
	wire := mustBuildIndex(t, corpus.request)
	observeIndex(t, wire, corpus.request)
	recordAlignedGolden(t, destination, frozenAlignedRequest(corpus.request, wire))
}

func frozenAlignedRequest(request Request, wire []byte) alignedGolden {
	encode := base64.RawURLEncoding.EncodeToString
	files := make([]alignedGoldenSource, len(request.GoFiles))
	for i, file := range request.GoFiles {
		files[i] = alignedGoldenSource{ContentBase64URL: encode(file.Content), Path: file.Path}
	}
	return alignedGolden{
		APIVersion: alignedGoldenAPI, ExpectedIndexBase64URL: encode(wire),
		FixtureSemantics: alignedGoldenSemantics, GoComposedViewBase64URL: encode(request.GoView),
		GoDependencyProductionBase64URL: encode(request.GoProduction), GoSelectedFiles: files,
		ProjectSourceProductionBase64URL: encode(request.ProjectProduction),
		SQLiteConstIdentifier:            request.SQLiteConstant, SQLitePath: request.SQLitePath,
		SQLiteDeclarationBase64URL: encode(request.SQLiteView), SQLiteSourceBase64URL: encode(request.SQLiteSource),
	}
}

func recordAlignedGolden(t *testing.T, destination string, golden alignedGolden) {
	t.Helper()
	canonical, err := json.Marshal(golden)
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
		t.Fatalf("record aligned fixture: write=%v close=%v", writeErr, closeErr)
	}
}
