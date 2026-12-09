package sqlitemigrationlexical

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

const (
	sqliteDeltaRecordingPath  = "../../../docs/contracts/fixtures/source-bound-sqlite-declaration-delta-v1.json"
	sqliteDeltaRecordingAPI   = "forgeos.governance.sqlite-declaration-delta-fixture/v1"
	sqliteDeltaRecordingScope = "synthetic_same_head_v9_declaration_edits_not_applied_migration"
	sqliteDeltaRecordingSHA   = "1013ea60cf97effbbb90b371466832ba048d069b31c7b3f4fa3541c7d47eb163"
	sqliteDeltaReportSHA      = "52f8e0cd293d4d1028d76b964f42538d1997caacb9a608e88eb762be1d48dacb"
)

type sqliteDeltaRecording struct {
	APIVersion   string                  `json:"api_version"`
	Baseline     sqliteDeltaRecordedSide `json:"baseline"`
	Candidate    sqliteDeltaRecordedSide `json:"candidate"`
	Constant     string                  `json:"constant"`
	Expected     string                  `json:"expected_report_base64url"`
	FixtureScope string                  `json:"fixture_scope"`
	Path         string                  `json:"path"`
}

type sqliteDeltaRecordedSide struct {
	Capture    string `json:"capture_base64url"`
	RustSource string `json:"rust_source_base64url"`
}

func TestFrozenSQLiteDeclarationDeltaWithoutGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw, err := os.ReadFile(sqliteDeltaRecordingPath)
	if err != nil || len(raw) > 256<<10 || sqliteDeltaRawSHA(raw) != sqliteDeltaRecordingSHA {
		t.Fatalf("frozen SQLite declaration delta recording missing or changed: %v", err)
	}
	var saved sqliteDeltaRecording
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(saved)
	if err != nil || !bytes.Equal(canonical, raw) || saved.APIVersion != sqliteDeltaRecordingAPI ||
		saved.Constant != v9ConstName || saved.Path != v9RustSource || saved.FixtureScope != sqliteDeltaRecordingScope {
		t.Fatal("frozen SQLite declaration delta wrapper changed scope or selection")
	}
	expected := decodeFixtureBytes(t, saved.Expected)
	request := SQLiteDeclarationDeltaRequest{
		Baseline: saved.Baseline.input(t), Candidate: saved.Candidate.input(t),
		Path: saved.Path, Constant: saved.Constant,
	}
	if sqliteDeltaRawSHA(expected) != sqliteDeltaReportSHA || ReplaySQLiteDeclarationDelta(expected, request) != nil {
		t.Fatal("frozen delta did not survive exact offline replay")
	}
	_, report := mustSQLiteDelta(t, request)
	assertSQLiteDeltaSameHEAD(t, request, report)
	assertSQLiteTypedChanges(t, report)
	assertSQLiteNativeSide(t, request.Baseline, report.Baseline, request.Path, request.Constant)
	assertSQLiteNativeSide(t, request.Candidate, report.Candidate, request.Path, request.Constant)
}

func (side sqliteDeltaRecordedSide) input(t *testing.T) SQLiteDeltaInput {
	t.Helper()
	return SQLiteDeltaInput{ProjectProduction: decodeFixtureBytes(t, side.Capture), RustSource: decodeFixtureBytes(t, side.RustSource)}
}

// Explicit opt-in; records only to a previously nonexistent absolute path:
// FORGE_WRITE_SQLITE_DECLARATION_DELTA_FIXTURE=/abs/new.json go test ./internal/sqlitemigrationlexical -run '^TestGenerateSQLiteDeclarationDeltaFixture$' -count=1
func TestGenerateSQLiteDeclarationDeltaFixture(t *testing.T) {
	destination := os.Getenv("FORGE_WRITE_SQLITE_DECLARATION_DELTA_FIXTURE")
	if destination == "" {
		t.Skip("frozen SQLite delta recording is opt-in")
	}
	if !filepath.IsAbs(destination) || filepath.Clean(destination) != destination {
		t.Fatal("fixture destination must be a single clean absolute path")
	}
	request := newSQLiteDeltaCorpus(t).changedPair(t)
	report, view := mustSQLiteDelta(t, request)
	assertSQLiteTypedChanges(t, view)
	if err := ReplaySQLiteDeclarationDelta(report, request); err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	save := func(side SQLiteDeltaInput) sqliteDeltaRecordedSide {
		return sqliteDeltaRecordedSide{Capture: encode(side.ProjectProduction), RustSource: encode(side.RustSource)}
	}
	raw, err := json.Marshal(sqliteDeltaRecording{
		APIVersion: sqliteDeltaRecordingAPI, Baseline: save(request.Baseline), Candidate: save(request.Candidate), Constant: request.Constant,
		Expected: encode(report), FixtureScope: sqliteDeltaRecordingScope, Path: request.Path,
	})
	if err != nil {
		t.Fatal(err)
	}
	writeSQLiteDeltaRecording(t, destination, raw)
}

func writeSQLiteDeltaRecording(t *testing.T, destination string, raw []byte) {
	t.Helper()
	handle, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, writeErr := handle.Write(raw)
	closeErr := handle.Close()
	if writeErr != nil || closeErr != nil {
		t.Fatalf("write SQLite declaration delta fixture: write=%v close=%v", writeErr, closeErr)
	}
}
