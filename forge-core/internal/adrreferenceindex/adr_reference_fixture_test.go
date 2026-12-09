//go:build unix

package adrreferenceindex

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	adrReferenceGoldenPath       = "../../../docs/contracts/fixtures/source-aligned-adr-reference-index-v1.json"
	adrReferenceGoldenAPI        = "forgeos.governance.source-aligned-adr-reference-index-fixture/v1"
	adrReferenceGoldenSemantics  = "frozen_synthetic_exact_source_declarations_no_resolution"
	adrReferenceGoldenADR        = "docs/contracts/fixtures/ADR-9001-proposed-boundary.md"
	adrReferenceGoldenADRSHA     = "b37dba8cc6d2750bb0ed73c7ee5b3ae61ad25551ec258584ed14618f1cb5c194"
	adrReferenceGoldenSHA        = "4b65c4a54c9ee81f983eafe95b4814e9eb555d2f5118c44aac04895776d2681a"
	adrReferenceGoldenCaptureSHA = "3fb42538651d0065f5717a3071afaeb92303371435e2094718d38d033fb168ce"
	adrReferenceGoldenBaseSHA    = "f8670681eac8ec90177e8dfbfea53b7b786faf3e37e8a256ef53751fe509894c"
	adrReferenceGoldenIndexSHA   = "3926abe180c54cfbf0195d46045fec97ccaec1813b3f0bd063627afd58494750"
)

type adrReferenceGolden struct {
	ADRPath                          string `json:"adr_path"`
	ADRSourceSHA256                  string `json:"adr_source_sha256"`
	APIVersion                       string `json:"api_version"`
	BaseRefreshFixtureSHA256         string `json:"base_refresh_fixture_sha256"`
	ExpectedIndexBase64URL           string `json:"expected_index_base64url"`
	FixtureSemantics                 string `json:"fixture_semantics"`
	ProjectSourceProductionBase64URL string `json:"project_source_production_base64url"`
}

func TestADRReferenceFrozenReplayWithoutGit(t *testing.T) {
	golden := readADRReferenceGolden(t)
	request := golden.request(t)
	expected := decodeAlignedBase64(t, golden.ExpectedIndexBase64URL)
	if rawDigest(expected) != adrReferenceGoldenIndexSHA {
		t.Fatal("frozen ADR reference index bytes drifted")
	}
	t.Setenv("PATH", "")
	t.Chdir(t.TempDir())
	if err := ReplayADRReferenceIndex(expected, request); err != nil {
		t.Fatalf("frozen ADR reference replay: %v", err)
	}
	built, err := BuildADRReferenceIndex(request)
	if err != nil {
		t.Fatalf("cold ADR reference build: %v", err)
	}
	if rawDigest(built.base.JSON()) != adrReferenceGoldenBaseSHA || !bytes.Equal(built.JSON(), expected) {
		t.Fatal("cold build differs from the frozen v2 base artifact or expected sidecar")
	}
}

func readADRReferenceGolden(t *testing.T) adrReferenceGolden {
	t.Helper()
	raw := readPinnedADRReferenceAsset(t, adrReferenceGoldenPath, adrReferenceGoldenSHA)
	var result adrReferenceGolden
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(result)
	if err != nil || !bytes.Equal(raw, append(canonical, '\n')) ||
		result.APIVersion != adrReferenceGoldenAPI || result.FixtureSemantics != adrReferenceGoldenSemantics ||
		result.ADRPath != adrReferenceGoldenADR || result.ADRSourceSHA256 != adrReferenceGoldenADRSHA ||
		result.BaseRefreshFixtureSHA256 != frozenExtendedFixtureSHA {
		t.Fatal("ADR reference fixture is not the pinned canonical synthetic recording")
	}
	return result
}

func (golden adrReferenceGolden) request(t *testing.T) ADRReferenceIndexRequest {
	t.Helper()
	base := loadFrozenExtendedInputs(t)
	base.ProjectProduction = decodeAlignedBase64(t, golden.ProjectSourceProductionBase64URL)
	if rawDigest(base.ProjectProduction) != adrReferenceGoldenCaptureSHA {
		t.Fatal("frozen ADR reference capture bytes drifted")
	}
	source := readPinnedADRReferenceAsset(t, filepath.Join("..", "..", "..", adrReferenceGoldenADR), adrReferenceGoldenADRSHA)
	return ADRReferenceIndexRequest{Base: base, ADRs: []ContractSource{{Path: adrReferenceGoldenADR, Source: source}}}
}

func readPinnedADRReferenceAsset(t *testing.T, path, hash string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if rawDigest(raw) != hash {
		t.Fatalf("frozen ADR reference asset drifted: %s", path)
	}
	return raw
}
