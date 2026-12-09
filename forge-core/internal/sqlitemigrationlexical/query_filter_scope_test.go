package sqlitemigrationlexical

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestQueryFilterDoesNotPromoteUnsupportedScopes(t *testing.T) {
	raw := loadFilterEmployeeFixture(t).RustSource
	const alternateEmployee = "CREATE TABLE alternate_employee (employee_id INTEGER, deleted_at INTEGER);\n"
	changes := []struct {
		name, statement string
	}{
		{"SQL line comment", "-- " + filterFixtureStatement + ";"},
		{"SQL block comment", "/* " + filterFixtureStatement + "; */"},
		{"quoted string", "SELECT '" + filterFixtureStatement + ";';"},
		{"different declared table", alternateEmployee + strings.Replace(filterFixtureStatement, filterFixtureTable, "alternate_employee", 1) + ";"},
		{"missing predicate column", strings.Replace(filterFixtureStatement, "deleted_at", "not_declared", 1) + ";"},
		{"missing projected column", strings.Replace(filterFixtureStatement, "employee_id", "not_declared", 1) + ";"},
		{"OR widens predicate", filterFixtureStatement + " OR employee_id = 1;"},
		{"IS NOT NULL", strings.Replace(filterFixtureStatement, "IS NULL", "IS NOT NULL", 1) + ";"},
		{"EXPLAIN", "EXPLAIN " + filterFixtureStatement + ";"},
		{"EXPLAIN QUERY PLAN", "EXPLAIN QUERY PLAN " + filterFixtureStatement + ";"},
	}
	for _, change := range changes {
		t.Run(change.name, func(t *testing.T) {
			changed := changeFilterStatement(t, raw, change.statement)
			assertFilterUnknown(t, captureFilterSource(t, changed), true)
		})
	}
	t.Run("other Rust constant", func(t *testing.T) {
		other := []byte("const OTHER_SQL: &str = \"" + filterFixtureStatement + ";\";\n")
		changed := append(other, changeFilterStatement(t, raw, "SELECT 1;")...)
		assertFilterUnknown(t, captureFilterSource(t, changed), true)
	})
	t.Run("CREATE TEMP table is not a declaration", func(t *testing.T) {
		changed := bytes.Replace(raw, []byte("CREATE TABLE employee_account"),
			[]byte("CREATE TEMP TABLE employee_account"), 1)
		assertFilterUnknown(t, captureFilterSource(t, changed), false)
	})
}

func TestQueryFilterRejectsBareExpressionNamesEvenWithSameNamedColumns(t *testing.T) {
	raw := loadFilterEmployeeFixture(t).RustSource
	for _, name := range []string{"current_date", "current_time", "current_timestamp", "cast", "raise"} {
		rawWithColumn := bytes.Replace(raw, []byte("  deleted_at INTEGER\n);"),
			[]byte("  deleted_at INTEGER,\n  "+name+" INTEGER\n);"), 1)
		for _, position := range []struct{ label, old string }{
			{"projection", "employee_id"},
			{"predicate", "deleted_at"},
		} {
			t.Run(name+"/"+position.label, func(t *testing.T) {
				statement := strings.Replace(filterFixtureStatement, position.old, name, 1) + ";"
				input := captureFilterSource(t, changeFilterStatement(t, rawWithColumn, statement))
				assertFilterNativeColumn(t, input, name)
				assertFilterUnknown(t, input, true)
			})
		}
	}
}

func assertFilterNativeColumn(t *testing.T, input SQLiteDeltaInput, name string) {
	t.Helper()
	declarations, err := Project(input.ProjectProduction, input.RustSource, filterFixturePath, filterFixtureConstant)
	if err != nil {
		t.Fatal(err)
	}
	var native projectionWire
	if err := json.Unmarshal(declarations.JSON(), &native); err != nil {
		t.Fatal(err)
	}
	for _, table := range native.Declarations.Tables {
		if table.Name == filterFixtureTable && slices.ContainsFunc(table.Columns, func(column columnDeclaration) bool {
			return column.Name == name
		}) {
			return
		}
	}
	t.Fatalf("regression preimage does not actually declare a same-named column %q", name)
}

func TestQueryFilterRejectsCompoundTriggerFraming(t *testing.T) {
	raw := loadFilterEmployeeFixture(t).RustSource
	for _, prefix := range []string{"CREATE TRIGGER", "CREATE TEMP TRIGGER", "EXPLAIN QUERY PLAN CREATE TEMPORARY TRIGGER"} {
		t.Run(prefix, func(t *testing.T) {
			// The matching SELECT is the *second* body statement. A naive
			// semicolon-framer would misread it as a top-level query.
			trigger := prefix + " employee_read AFTER UPDATE ON employee_account BEGIN\n" +
				"SELECT 1;\n" + filterFixtureStatement + ";\nEND;"
			input := captureFilterSource(t, changeFilterStatement(t, raw, trigger))
			wire, err := BuildQueryFilter(input, filterFixturePath, filterFixtureConstant, filterFixtureTable)
			if err == nil || len(wire) != 0 || !strings.Contains(err.Error(), "compound") {
				t.Fatalf("trigger body framing admitted a partial query witness: %v", err)
			}
		})
	}
}

func changeFilterStatement(t *testing.T, raw []byte, replacement string) []byte {
	t.Helper()
	statement := []byte(filterFixtureStatement + ";")
	if bytes.Count(raw, statement) != 1 {
		t.Fatal("expected a single standalone employee null predicate in the frozen fixture")
	}
	return bytes.Replace(raw, statement, []byte(replacement), 1)
}

func assertFilterUnknown(t *testing.T, input SQLiteDeltaInput, tableObserved bool) {
	t.Helper()
	_, report := buildFilterTestReport(t, input, filterFixtureTable)
	reason := "selected_query_filter_not_observed"
	if !tableObserved {
		reason = "selected_table_declaration_not_observed"
	}
	if report.Status != "unknown" || report.Queries == nil || len(report.Queries) != 0 ||
		(report.TableDeclaration != nil) != tableObserved || !slices.Contains(report.Unknown, reason) {
		t.Fatalf("unproved query escaped its lexical scope: status %q, %d queries, reasons %v",
			report.Status, len(report.Queries), report.Unknown)
	}
	assertFilterAuthorityLimits(t, report)
}

func captureFilterSource(t *testing.T, raw []byte) SQLiteDeltaInput {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("fresh ADR-0070 capture requires Linux; frozen replay remains portable")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(filterFixturePath))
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
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runFilterFixtureGit(t, ctx, root, git, "init", "-q", "--object-format=sha1", "--template=")
	runFilterFixtureGit(t, ctx, root, git, "add", "--", filterFixturePath)
	runFilterFixtureGit(t, ctx, root, git, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic query filter source")
	production, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)},
		"synthetic-query-filter", "synthetic-query-filter-fixture")
	if err != nil {
		t.Fatal(err)
	}
	return SQLiteDeltaInput{ProjectProduction: production.JSON(), RustSource: raw}
}

func runFilterFixtureGit(t *testing.T, ctx context.Context, root, git string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = root
	cmd.Env = []string{
		"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z",
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic query filter Git step: %v: %s", err, out)
	}
}
