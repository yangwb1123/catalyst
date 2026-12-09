package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSelectedRealMigrationReplayAndPartialCoverage(t *testing.T) {
	const migration = "forge-runtime/crates/infrastructure/src/sqlite_hub/schema_v9_sql.rs"
	const constant = "MIGRATE_V8_TO_V9_SQL"
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(migration)))
	if err != nil {
		t.Fatal(err)
	}
	production := captureFixture(t, migration, raw)
	value, err := Project(production, raw, migration, constant)
	if err != nil {
		t.Fatal(err)
	}
	wire := value.JSON()
	assertMigrationWire(t, wire)
	if replay, err := Replay(wire, production, raw, migration, constant); err != nil ||
		!bytes.Equal(wire, replay.JSON()) {
		t.Fatalf("exact migration replay failed: %v", err)
	}
	wrong := bytes.Replace(wire, []byte(`"partial"`), []byte(`"complete"`), 1)
	if result, err := Replay(wrong, production, raw, migration, constant); err == nil || result != nil {
		t.Fatal("asserted coverage promotion survived replay")
	}
}

func assertMigrationWire(t *testing.T, wire []byte) {
	t.Helper()
	var decoded projectionWire
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Atomic || decoded.DataMigrationStatus != "partial" ||
		decoded.CurrentSchemaStatus != "unknown" || decoded.FreshnessStatus != "unknown" ||
		decoded.SystemCompleteness != "unknown" || decoded.MigrationExecutionStatus != "not_observed" ||
		decoded.OtherSurfacesStatus != "not_observed" {
		t.Fatalf("overstated coverage or currentness: %+v", decoded)
	}
	if decoded.Source.Bytes != 3627 || decoded.SQLLiteralRange != (declarationRange{EndByte: 3624, StartByte: 47}) {
		t.Fatal("migration proof did not retain the exact selected Rust literal range")
	}
	declarations := decoded.Declarations
	if declarations.StatementCount != 5 || len(declarations.Tables) != 2 ||
		len(declarations.Indexes) != 2 || len(declarations.Pragmas) != 1 ||
		len(declarations.Tables[0].Columns)+len(declarations.Tables[1].Columns) != 26 {
		t.Fatalf("unexpected migration declaration counts: %+v", declarations)
	}
	assertMigrationReferences(t, declarations)
	got := decoded.DeclarationsSHA256
	token := []byte(`"declarations_sha256":"` + got + `"`)
	preimage := bytes.Replace(wire, token, []byte(`"declarations_sha256":""`), 1)
	sum := sha256.Sum256(append([]byte("forgeos.governance.sqlite-migration-declarations.v1\x00"), preimage...))
	if got != hex.EncodeToString(sum[:]) {
		t.Fatal("sealed migration does not match independently reconstructed preimage")
	}
}

func assertMigrationReferences(t *testing.T, declarations declarationSet) {
	t.Helper()
	runs, events := declarations.Tables[0], declarations.Tables[1]
	notInFile, inFile := runs.Columns[1].Reference, events.Columns[0].Reference
	if runs.Name != "group_agent_graph_runs" || events.Name != "group_agent_graph_run_events" ||
		notInFile == nil || notInFile.Resolution != "unresolved_in_selected_source" ||
		notInFile.Table != "group_agent_graphs" || notInFile.Column != "id" ||
		inFile == nil || inFile.Resolution != "declared_in_selected_source" ||
		inFile.Table != runs.Name || inFile.Column != "id" || declarations.Pragmas[0].Value != 9 {
		t.Fatal("lost or overstated exact migration declaration references")
	}
}
