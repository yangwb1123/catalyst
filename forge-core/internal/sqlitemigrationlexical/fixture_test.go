package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	v9RustSource = "forge-runtime/crates/infrastructure/src/sqlite_hub/schema_v9_sql.rs"
	v9ConstName  = "MIGRATE_V8_TO_V9_SQL"
	fixtureAPI   = "forgeos.governance.sqlite-migration-declarations-fixture/v1"
)

type migrationFixture struct {
	APIVersion             string `json:"api_version"`
	Constant               string `json:"constant"`
	ExpectedWireBase64URL  string `json:"expected_wire_base64url"`
	FixtureSemantics       string `json:"fixture_semantics"`
	Path                   string `json:"path"`
	ProductionBase64URL    string `json:"project_source_production_base64url"`
	RawRustSourceBase64URL string `json:"raw_rust_source_base64url"`
}

func TestMigrationGolden(t *testing.T) {
	filename := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "sqlite-migration-declarations-v1.json")
	exact, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	fixture := decodeFixture(t, exact)
	if fixture.APIVersion != fixtureAPI || fixture.Path != v9RustSource || fixture.Constant != v9ConstName ||
		fixture.FixtureSemantics != "frozen_synthetic_git_capture_of_exact_checked_in_source_not_current" {
		t.Fatal("unexpected declared fixture type or selection")
	}
	raw := decodeFixtureBytes(t, fixture.RawRustSourceBase64URL)
	want := decodeFixtureBytes(t, fixture.ExpectedWireBase64URL)
	production := decodeFixtureBytes(t, fixture.ProductionBase64URL)
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != "5363bb66589daf5b5ff05c5856f56a597bd820bafc8435a5db4a597e65f473e7" {
		t.Fatal("fixture no longer includes the exact selected original Rust source")
	}
	got, err := Replay(want, production, raw, fixture.Path, fixture.Constant)
	if err != nil || !bytes.Equal(got.JSON(), want) {
		t.Fatalf("standalone migration fixture replay failed: %v", err)
	}
	assertMigrationWire(t, want)
}

func decodeFixture(t *testing.T, exact []byte) migrationFixture {
	t.Helper()
	var fixture migrationFixture
	if err := json.Unmarshal(exact, &fixture); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil || !bytes.Equal(exact, append(canonical, '\n')) {
		t.Fatal("fixture wrapper was not exact or included extra fields")
	}
	return fixture
}

func decodeFixtureBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	result, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || base64.RawURLEncoding.EncodeToString(result) != encoded {
		t.Fatal("fixture embeds noncanonical Base64URL")
	}
	return result
}

func TestRecordMigrationGolden(t *testing.T) {
	output := os.Getenv("FORGE_RECORD_SQLITE_LEXICAL_FIXTURE")
	if output == "" {
		t.Skip("explicit scratch fixture path not requested")
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(v9RustSource)))
	if err != nil {
		t.Fatal(err)
	}
	production := captureFixture(t, v9RustSource, raw)
	projected, err := Project(production, raw, v9RustSource, v9ConstName)
	if err != nil {
		t.Fatal(err)
	}
	assertMigrationWire(t, projected.JSON())
	encode := base64.RawURLEncoding.EncodeToString
	fixture := migrationFixture{
		APIVersion: fixtureAPI, Constant: v9ConstName, Path: v9RustSource,
		FixtureSemantics:      "frozen_synthetic_git_capture_of_exact_checked_in_source_not_current",
		ExpectedWireBase64URL: encode(projected.JSON()), ProductionBase64URL: encode(production),
		RawRustSourceBase64URL: encode(raw),
	}
	wire, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output, append(wire, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
