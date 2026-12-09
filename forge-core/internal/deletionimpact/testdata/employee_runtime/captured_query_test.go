package employee_runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	runtimeCapturedSchemaPath = "forge-core/internal/deletionimpact/testdata/employee_runtime/schema.rs"
	runtimeCapturedConstant   = "EMPLOYEE_RUNTIME_SQL"
	runtimeCapturedTable      = "employee_account"
)

type runtimeCapturedRange struct {
	Start int `json:"start_byte"`
	End   int `json:"end_byte"`
}

type runtimeCapturedQueryReport struct {
	API                   string          `json:"api_version"`
	Atomic                bool            `json:"atomic"`
	Authorization         string          `json:"authorization"`
	Constant              string          `json:"constant"`
	CurrentSchema         string          `json:"current_schema_status"`
	DefaultCoverage       string          `json:"default_query_coverage"`
	Freshness             string          `json:"freshness_status"`
	MigrationRun          string          `json:"migration_execution_status"`
	QueryRun              string          `json:"query_execution_status"`
	RequiresInvestigation bool            `json:"requires_investigation"`
	SelectedStrategy      json.RawMessage `json:"selected_strategy"`
	Status                string          `json:"status"`
	Table                 string          `json:"table"`
	Source                struct {
		Bytes          int    `json:"bytes"`
		ContentSHA256  string `json:"content_sha256"`
		EnvelopeSHA256 string `json:"envelope_sha256"`
		Path           string `json:"path"`
	} `json:"source"`
	Queries []struct {
		SourceRange runtimeCapturedRange `json:"source_range"`
		TableRange  runtimeCapturedRange `json:"table_range"`
	} `json:"queries"`
}

func TestRuntimeFixtureReadQueryMatchesCapturedLexicalSource(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 source capture requires Linux")
	}
	// Take the query from the same splitter used by visibleEmployees. Do
	// not execute the query or turn this source proof into a test receipt.
	_, query, err := splitFixtureSQL()
	if err != nil {
		t.Fatal(err)
	}
	checkedIn, err := os.ReadFile("schema.rs")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(checkedIn, []byte(fixtureSQL)) {
		t.Fatal("checked-in schema and executable fixture embed differ")
	}
	capture := captureRuntimeFixtureSchema(t, checkedIn)
	input := sqlitemigrationlexical.SQLiteDeltaInput{ProjectProduction: capture.JSON(), RustSource: []byte(fixtureSQL)}
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	wire, err := sqlitemigrationlexical.BuildQueryFilter(input, runtimeCapturedSchemaPath, runtimeCapturedConstant, runtimeCapturedTable)
	if err != nil {
		t.Fatal(err)
	}
	assertRuntimeCapturedQuery(t, wire, input.RustSource, query, capture.Envelope().EnvelopeSHA256)
	if err := sqlitemigrationlexical.ReplayQueryFilter(wire, input, runtimeCapturedSchemaPath, runtimeCapturedConstant, runtimeCapturedTable); err != nil {
		t.Fatalf("exact filter replay without Git: %v", err)
	}
	rejectStaleRuntimeQuerySource(t, wire, input, query)
}

func assertRuntimeCapturedQuery(t *testing.T, wire, raw []byte, runtimeQuery, envelope string) {
	t.Helper()
	var report runtimeCapturedQueryReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw)
	if report.API != "forgeos.governance.source-bound-sqlite-query-filter/v1" ||
		report.Status != "selected_sql_null_filter_declared" || len(report.Queries) != 1 ||
		report.Table != runtimeCapturedTable || report.Constant != runtimeCapturedConstant ||
		report.Source.Path != runtimeCapturedSchemaPath || report.Source.EnvelopeSHA256 != envelope ||
		report.Source.Bytes != len(raw) || report.Source.ContentSHA256 != hex.EncodeToString(digest[:]) {
		t.Fatal("native filter detached from captured executable fixture source")
	}
	if report.Atomic || report.Authorization != "none" || !report.RequiresInvestigation ||
		report.CurrentSchema != "unknown" || report.DefaultCoverage != "unknown" || report.Freshness != "unknown" ||
		report.MigrationRun != "not_observed" || report.QueryRun != "not_observed" || string(report.SelectedStrategy) != "null" {
		t.Fatal("source-only proof claimed deployment, runtime execution, default coverage, or approval")
	}
	queryStart := bytes.Index(raw, []byte(runtimeQuery))
	body, terminated := strings.CutSuffix(runtimeQuery, ";")
	querySpan := report.Queries[0].SourceRange
	if !terminated || queryStart < 0 || bytes.Count(raw, []byte(runtimeQuery)) != 1 ||
		querySpan != (runtimeCapturedRange{Start: queryStart, End: queryStart + len(body)}) ||
		querySpan.End >= len(raw) || raw[querySpan.End] != ';' ||
		!bytes.Equal(raw[querySpan.Start:querySpan.End], []byte(body)) {
		t.Fatalf("native range does not equal runtime splitter's exact read query before its semicolon: %+v", querySpan)
	}
	tableSpan := report.Queries[0].TableRange
	if tableSpan.Start < querySpan.Start || tableSpan.End <= tableSpan.Start || tableSpan.End > querySpan.End ||
		string(raw[tableSpan.Start:tableSpan.End]) != runtimeCapturedTable {
		t.Fatalf("native table token escaped the captured read query: %+v", tableSpan)
	}
}

func rejectStaleRuntimeQuerySource(t *testing.T, wire []byte, input sqlitemigrationlexical.SQLiteDeltaInput, query string) {
	t.Helper()
	altered := strings.Replace(query, " IS NULL;", " IS TRUE;", 1)
	stale := input
	stale.RustSource = bytes.Replace(input.RustSource, []byte(query), []byte(altered), 1)
	if bytes.Equal(stale.RustSource, input.RustSource) || len(stale.RustSource) != len(input.RustSource) {
		t.Fatal("stale case must use distinct source bytes of exactly the same length")
	}
	wrong, err := sqlitemigrationlexical.BuildQueryFilter(stale, runtimeCapturedSchemaPath, runtimeCapturedConstant, runtimeCapturedTable)
	if err == nil || len(wrong) != 0 || !strings.Contains(err.Error(), "content digest") ||
		sqlitemigrationlexical.ReplayQueryFilter(wire, stale, runtimeCapturedSchemaPath, runtimeCapturedConstant, runtimeCapturedTable) == nil {
		t.Fatal("same-size stale query bytes were not rejected at the captured-source boundary")
	}
}

func captureRuntimeFixtureSchema(t *testing.T, raw []byte) *projectsnapshot.Production {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(runtimeCapturedSchemaPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	runtimeFixtureGit(t, ctx, git, root, "init", "-q", "--object-format=sha1", "--template=")
	runtimeFixtureGit(t, ctx, git, root, "add", "--", runtimeCapturedSchemaPath)
	runtimeFixtureGit(t, ctx, git, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic employee runtime SQL source")
	capture, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)},
		"synthetic-employee-runtime-sql", "synthetic-employee-query-fixture")
	if err != nil {
		t.Fatal(err)
	}
	return capture
}

func runtimeFixtureGit(t *testing.T, ctx context.Context, git, root string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated runtime fixture Git preparation: %v: %s", err, output)
	}
}
