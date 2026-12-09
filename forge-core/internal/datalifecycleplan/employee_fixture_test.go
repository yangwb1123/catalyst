package datalifecycleplan

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const employeeFixtureSHA = "f14b426e90a20ed35e29e660a9d382c4b3293aa4a00fe0e835b058f2fb3878ed"

type employeeFixtureCase struct {
	Asset   string `json:"asset_base64url"`
	Capture string `json:"capture_base64url"`
}

type employeeFixture struct {
	APIVersion        string              `json:"api_version"`
	AssetPath         string              `json:"asset_path"`
	FixtureSemantics  string              `json:"fixture_semantics"`
	Migration         string              `json:"migration_base64url"`
	MigrationConstant string              `json:"migration_constant"`
	MigrationPath     string              `json:"migration_path"`
	Observed          employeeFixtureCase `json:"observed"`
	UnobservedTable   employeeFixtureCase `json:"unobserved_table"`
}

func loadEmployeeFixture(t *testing.T) employeeFixture {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "data-lifecycle-employee-synthetic", "fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if employeeFixtureDigest(raw) != employeeFixtureSHA {
		t.Fatal("employee data-lifecycle fixture no longer matches the independent capture")
	}
	var value employeeFixture
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if value.APIVersion != "forgeos.governance.declared-data-lifecycle-fixture/v1" ||
		value.FixtureSemantics != "synthetic_static_declarations_no_personal_values_no_runtime_or_deletion" ||
		value.AssetPath != "synthetic/hr/lifecycle-asset.json" || value.MigrationPath != "synthetic/hr/schema_v9.rs" ||
		value.MigrationConstant != "MIGRATE_V8_TO_V9_SQL" {
		t.Fatalf("employee fixture changed its exact scope or source selection: %+v", value.APIVersion)
	}
	return value
}

func (f employeeFixture) inputs(t *testing.T, selected employeeFixtureCase) Request {
	t.Helper()
	return Request{
		ProjectProduction: employeeBase64URL(t, selected.Capture),
		Asset:             &DocumentInput{Path: f.AssetPath, Source: employeeBase64URL(t, selected.Asset)},
		Migration: &MigrationInput{
			Path: f.MigrationPath, Constant: f.MigrationConstant, Source: employeeBase64URL(t, f.Migration),
		},
	}
}

func employeeBase64URL(t *testing.T, encoded string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != encoded {
		t.Fatalf("invalid canonical fixture Base64URL: %v", err)
	}
	return raw
}

func employeeFixtureDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
