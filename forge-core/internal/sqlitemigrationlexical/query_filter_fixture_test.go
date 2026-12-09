package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	filterFixturePath      = "synthetic/hr/schema_v9.rs"
	filterFixtureConstant  = "MIGRATE_V8_TO_V9_SQL"
	filterFixtureTable     = "employee_account"
	filterFixtureStatement = "SELECT employee_id FROM employee_account WHERE deleted_at IS NULL"
)

type filterTestColumn struct {
	DeclarationName   declarationRange `json:"declaration_name_range"`
	DeclarationSource declarationRange `json:"declaration_source_range"`
	Name              string           `json:"name"`
	QueryName         declarationRange `json:"query_name_range"`
}

type filterTestReport struct {
	API                   string           `json:"api_version"`
	Atomic                bool             `json:"atomic"`
	Authorization         string           `json:"authorization"`
	Canonicalization      string           `json:"canonicalization"`
	Constant              string           `json:"constant"`
	CurrentSchema         string           `json:"current_schema_status"`
	DefaultCoverage       string           `json:"default_query_coverage"`
	Freshness             string           `json:"freshness_status"`
	MigrationExecution    string           `json:"migration_execution_status"`
	ProjectID             string           `json:"project_id"`
	QueryExecution        string           `json:"query_execution_status"`
	ReportSHA256          string           `json:"report_sha256"`
	RequiresInvestigation bool             `json:"requires_investigation"`
	RunID                 string           `json:"run_id"`
	SelectedStrategy      json.RawMessage  `json:"selected_strategy"`
	Source                sourceProof      `json:"source"`
	Literal               declarationRange `json:"sql_literal_range"`
	Status                string           `json:"status"`
	Table                 string           `json:"table"`
	Unknown               []string         `json:"unknown_reason_codes"`
	TableDeclaration      *struct {
		Name   declarationRange `json:"name_range"`
		Source declarationRange `json:"source_range"`
	} `json:"table_declaration"`
	Queries []struct {
		Predicate struct {
			Column   filterTestColumn `json:"column"`
			Operator string           `json:"operator"`
			Source   declarationRange `json:"source_range"`
		} `json:"predicate"`
		Projected filterTestColumn `json:"projected_column"`
		Source    declarationRange `json:"source_range"`
		Table     declarationRange `json:"table_range"`
	} `json:"queries"`
}

func TestQueryFilterEmployeeFrozenEvidence(t *testing.T) {
	input := loadFilterEmployeeFixture(t)
	t.Setenv("PATH", t.TempDir())
	if git, err := exec.LookPath("git"); err == nil {
		t.Fatalf("unexpected Git on isolated PATH: %s", git)
	}
	wire, report := buildFilterTestReport(t, input, filterFixtureTable)
	assertFilterEmployeeRanges(t, input.RustSource, report)
	assertFilterSourceCapture(t, input, report)
	assertFilterAuthorityLimits(t, report)
	assertFilterReportSeal(t, wire, report.ReportSHA256)
	if err := ReplayQueryFilter(wire, input, filterFixturePath, filterFixtureConstant, filterFixtureTable); err != nil {
		t.Fatalf("independently rebuilt frozen lexical report without Git: %v", err)
	}
	forged := bytes.Replace(wire, []byte(`"query_execution_status":"not_observed"`),
		[]byte(`"query_execution_status":"observed"`), 1)
	if bytes.Equal(wire, forged) || ReplayQueryFilter(forged, input, filterFixturePath, filterFixtureConstant, filterFixtureTable) == nil {
		t.Fatal("replay accepted a forged runtime query observation")
	}
}

func TestQueryFilterRejectsSameLengthDetachedPreimage(t *testing.T) {
	input := loadFilterEmployeeFixture(t)
	wire, _ := buildFilterTestReport(t, input, filterFixtureTable)
	tampered := input
	tampered.RustSource = bytes.Replace(input.RustSource, []byte("IS NULL;"), []byte("IS TRUE;"), 1)
	if bytes.Equal(tampered.RustSource, input.RustSource) || len(tampered.RustSource) != len(input.RustSource) {
		t.Fatal("expected distinct equal-length test bytes")
	}
	if got, err := BuildQueryFilter(tampered, filterFixturePath, filterFixtureConstant, filterFixtureTable); err == nil || len(got) != 0 {
		t.Fatal("accepted stale source bytes despite precise capture witness")
	}
	if err := ReplayQueryFilter(wire, tampered, filterFixturePath, filterFixtureConstant, filterFixtureTable); err == nil {
		t.Fatal("replay accepted a same-length stale preimage")
	}
}

func loadFilterEmployeeFixture(t *testing.T) SQLiteDeltaInput {
	t.Helper()
	path := filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", "data-lifecycle-employee-synthetic", "fixture.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Migration         string `json:"migration_base64url"`
		MigrationPath     string `json:"migration_path"`
		MigrationConstant string `json:"migration_constant"`
		Semantics         string `json:"fixture_semantics"`
		Observed          struct {
			Capture string `json:"capture_base64url"`
		} `json:"observed"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.MigrationPath != filterFixturePath || fixture.MigrationConstant != filterFixtureConstant ||
		fixture.Semantics != "synthetic_static_declarations_no_personal_values_no_runtime_or_deletion" {
		t.Fatal("expected existing synthetic employee migration and its exact captured selection")
	}
	return SQLiteDeltaInput{
		ProjectProduction: decodeFixtureBytes(t, fixture.Observed.Capture),
		RustSource:        decodeFixtureBytes(t, fixture.Migration),
	}
}

func buildFilterTestReport(t *testing.T, input SQLiteDeltaInput, table string) ([]byte, filterTestReport) {
	t.Helper()
	wire, err := BuildQueryFilter(input, filterFixturePath, filterFixtureConstant, table)
	if err != nil {
		t.Fatal(err)
	}
	var report filterTestReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	return wire, report
}

func assertFilterEmployeeRanges(t *testing.T, raw []byte, got filterTestReport) {
	t.Helper()
	if got.Status != "selected_sql_null_filter_declared" || got.Table != filterFixtureTable ||
		got.TableDeclaration == nil || len(got.Queries) != 1 {
		t.Fatalf("expected one explicitly selected source-only filter, got status %q, reasons %v",
			got.Status, got.Unknown)
	}
	table, query := got.TableDeclaration, got.Queries[0]
	assertFilterRange(t, raw, table.Name, 166, 182, filterFixtureTable)
	const tableSQL = "CREATE TABLE employee_account (\n  employee_id INTEGER PRIMARY KEY,\n  display_name TEXT,\n  work_email TEXT NOT NULL,\n  team_id INTEGER NOT NULL REFERENCES team(id),\n  deleted_at INTEGER\n)"
	assertFilterRange(t, raw, table.Source, 153, 339, tableSQL)
	assertFilterRange(t, raw, query.Source, 415, 480, filterFixtureStatement)
	assertFilterRange(t, raw, query.Table, 439, 455, filterFixtureTable)
	assertFilterRange(t, raw, query.Predicate.Source, 456, 480, "WHERE deleted_at IS NULL")
	if query.Predicate.Operator != "is_null" || query.Projected.Name != "employee_id" ||
		query.Predicate.Column.Name != "deleted_at" {
		t.Fatalf("wrong selected predicate or columns: %+v", query)
	}
	assertFilterRange(t, raw, query.Projected.QueryName, 422, 433, "employee_id")
	assertFilterRange(t, raw, query.Projected.DeclarationName, 187, 198, "employee_id")
	assertFilterRange(t, raw, query.Projected.DeclarationSource, 187, 218, "employee_id INTEGER PRIMARY KEY")
	assertFilterRange(t, raw, query.Predicate.Column.QueryName, 462, 472, "deleted_at")
	assertFilterRange(t, raw, query.Predicate.Column.DeclarationName, 319, 329, "deleted_at")
	assertFilterRange(t, raw, query.Predicate.Column.DeclarationSource, 319, 337, "deleted_at INTEGER")
}

func assertFilterRange(t *testing.T, raw []byte, got declarationRange, start, end int, text string) {
	t.Helper()
	if got != (declarationRange{StartByte: start, EndByte: end}) || end > len(raw) || string(raw[start:end]) != text {
		t.Fatalf("expected exact %q range [%d,%d), got %+v", text, start, end, got)
	}
}

func assertFilterSourceCapture(t *testing.T, input SQLiteDeltaInput, got filterTestReport) {
	t.Helper()
	production, err := projectsnapshot.Decode(input.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	anchor := production.Envelope()
	for _, entry := range anchor.Snapshot.SourceManifest.Entries {
		if entry.Path != filterFixturePath {
			continue
		}
		digest := sha256.Sum256(input.RustSource)
		if got.Source != (sourceProof{
			Bytes: int64(len(input.RustSource)), ContentSHA256: hex.EncodeToString(digest[:]),
			EntrySHA256: entry.EntrySHA256, EnvelopeSHA256: anchor.EnvelopeSHA256,
			ManifestSHA256: anchor.Snapshot.SourceManifestSHA256, Path: filterFixturePath,
			PathSHA256: entry.PathSHA256, SnapshotSHA256: anchor.Snapshot.SnapshotSHA256,
		}) || got.ProjectID != anchor.Snapshot.ProjectID || got.RunID != anchor.Snapshot.RunID {
			t.Fatal("filter detached from its exact original capture/source witness")
		}
		if got.Literal.StartByte >= 153 || got.Literal.EndByte <= 480 ||
			got.Literal.EndByte > int(got.Source.Bytes) {
			t.Fatalf("filter or declaration escaped its selected SQL literal: %+v", got.Literal)
		}
		return
	}
	t.Fatal("observed employee Rust source absent from selected capture")
}

func assertFilterAuthorityLimits(t *testing.T, got filterTestReport) {
	t.Helper()
	if got.API != "forgeos.governance.source-bound-sqlite-query-filter/v1" ||
		got.Canonicalization != "forgeos.canonical-json/v1" || got.Constant != filterFixtureConstant ||
		got.Atomic || got.Authorization != "none" || !got.RequiresInvestigation ||
		got.CurrentSchema != "unknown" || got.DefaultCoverage != "unknown" || got.Freshness != "unknown" ||
		got.MigrationExecution != "not_observed" || got.QueryExecution != "not_observed" || string(got.SelectedStrategy) != "null" ||
		!slices.Contains(got.Unknown, "default_query_coverage_not_established") || !slices.Contains(got.Unknown, "query_execution_not_observed") {
		t.Fatal("lexical filter proof became a default query, deployed state, runtime result or strategy")
	}
}

func assertFilterReportSeal(t *testing.T, wire []byte, sum string) {
	t.Helper()
	preimage := bytes.Replace(wire, []byte(`"report_sha256":"`+sum+`"`), []byte(`"report_sha256":""`), 1)
	if len(sum) != 64 || bytes.Equal(wire, preimage) || strings.Contains(string(wire), "\n") {
		t.Fatal("expected an exact no-trailing-newline sealed report")
	}
	actual := sha256.Sum256(append([]byte("forgeos.governance.source-bound-sqlite-query-filter.v1\x00"), preimage...))
	if sum != hex.EncodeToString(actual[:]) {
		t.Fatal("report did not seal the full exact canonical bytes")
	}
}
