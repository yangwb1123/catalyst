//go:build unix

package adrreferenceindex

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	frozenExtendedFixturePath = "../../../docs/contracts/fixtures/source-aligned-partial-observation-index-refresh-v2.json"
	frozenExtendedFixtureSHA  = "e511aacfe6ee00ede99708066d18a32e6be26e70eedfd4d76a9226e44ea12481"
)

// Decode only the original baseline preimages needed by the ADR tests; neither
// the recorded v2 outputs nor the next capture seed a build or replay.
type frozenExtendedInputs struct {
	APIVersion       string `json:"api_version"`
	FixtureSemantics string `json:"fixture_semantics"`
	Base             struct {
		HTTPSourceBase64URL              string `json:"http_source_base64url"`
		ProjectSourceProductionBase64URL string `json:"project_source_production_base64url"`
	} `json:"base"`
	Common frozenExtendedCommon `json:"common"`
}

type frozenExtendedCommon struct {
	EventPath                       string `json:"event_path"`
	EventSourceBase64URL            string `json:"event_source_base64url"`
	GoDependencyProductionBase64URL string `json:"go_dependency_production_base64url"`
	GoSelectedFiles                 []struct {
		ContentBase64URL string `json:"content_base64url"`
		Path             string `json:"path"`
	} `json:"go_selected_files"`
	HTTPPath              string `json:"http_path"`
	SQLiteConstIdentifier string `json:"sqlite_const_identifier"`
	SQLitePath            string `json:"sqlite_path"`
	SQLiteSourceBase64URL string `json:"sqlite_source_base64url"`
}

func loadFrozenExtendedInputs(t *testing.T) sourcealignedindex.ExtendedRequest {
	t.Helper()
	raw := readPinnedADRReferenceAsset(t, frozenExtendedFixturePath, frozenExtendedFixtureSHA)
	var recorded frozenExtendedInputs
	if err := json.Unmarshal(raw, &recorded); err != nil {
		t.Fatal(err)
	}
	common := recorded.Common
	if recorded.APIVersion != "forgeos.governance.source-aligned-partial-observation-index-refresh-fixture/v2" ||
		recorded.FixtureSemantics != "frozen_synthetic_same_head_capture_with_one_http_declaration_edit_not_current" ||
		common.EventPath != "docs/contracts/forge-prompt-accepted-audit-v1.schema.json" ||
		common.HTTPPath != "docs/contracts/fixtures/openapi-taskd-contract-source.json" ||
		common.SQLitePath != "forge-runtime/crates/infrastructure/src/sqlite_hub/schema_v9_sql.rs" ||
		common.SQLiteConstIdentifier != "MIGRATE_V8_TO_V9_SQL" || len(common.GoSelectedFiles) < 2 {
		t.Fatal("unexpected pinned v2 fixture preimage selection")
	}
	return sourcealignedindex.ExtendedRequest{
		ProjectProduction: decodeAlignedBase64(t, recorded.Base.ProjectSourceProductionBase64URL),
		GoProduction:      decodeAlignedBase64(t, common.GoDependencyProductionBase64URL),
		GoFiles:           common.goFiles(t),
		SQLitePath:        common.SQLitePath,
		SQLiteConstant:    common.SQLiteConstIdentifier,
		SQLiteSource:      decodeAlignedBase64(t, common.SQLiteSourceBase64URL),
		Event: sourcealignedindex.ContractSource{
			Path: common.EventPath, Source: decodeAlignedBase64(t, common.EventSourceBase64URL),
		},
		HTTP: sourcealignedindex.ContractSource{
			Path: common.HTTPPath, Source: decodeAlignedBase64(t, recorded.Base.HTTPSourceBase64URL),
		},
	}
}

func (common frozenExtendedCommon) goFiles(t *testing.T) []golexicalhttp.SourceFile {
	t.Helper()
	files := make([]golexicalhttp.SourceFile, len(common.GoSelectedFiles))
	for i, file := range common.GoSelectedFiles {
		if i > 0 && common.GoSelectedFiles[i-1].Path >= file.Path {
			t.Fatal("frozen v2 fixture Go paths are not strictly sorted")
		}
		files[i] = golexicalhttp.SourceFile{Path: file.Path, Content: decodeAlignedBase64(t, file.ContentBase64URL)}
	}
	return files
}

func decodeAlignedBase64(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if value == "" || err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		t.Fatal("expected non-empty exact unpadded base64url bytes")
	}
	return raw
}
