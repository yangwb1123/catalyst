package sqlitemigrationlexical

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	sqliteDeltaFixtureProject = "sqlite-declaration-delta-fixture"
	sqliteDeltaPriorFixture   = "../../../docs/contracts/fixtures/sqlite-migration-declarations-v1.json"
)

type sqliteDeltaCorpus struct {
	root, git string
	baseline  SQLiteDeltaInput
}

func TestSQLiteDeltaRealV9DeclarationsAndUnresolvedRanges(t *testing.T) {
	corpus := newSQLiteDeltaCorpus(t)
	request := corpus.changedPair(t)
	raw, report := mustSQLiteDelta(t, request)
	if report.LexicalDeltaStatus != "selected_literal_bytes_changed" ||
		report.StatementOrderStatus != "statement_bytes_or_inventory_changed" ||
		len(report.Baseline.Statements) != 5 || len(report.Candidate.Statements) != 5 ||
		len(report.Baseline.Gaps) == 0 || len(report.Candidate.Gaps) == 0 ||
		!slices.Contains(report.Unknown, "selected_syntax_has_uninterpreted_ranges") {
		t.Fatal("changed literal or existing v9 partial grammar lost its exact witnesses")
	}
	assertSQLiteTypedChanges(t, report)
	assertSQLiteNativeSide(t, request.Baseline, report.Baseline, request.Path, request.Constant)
	assertSQLiteNativeSide(t, request.Candidate, report.Candidate, request.Path, request.Constant)
	assertSQLiteDeltaSameHEAD(t, request, report)
	assertSQLiteDeltaReplay(t, raw, report, request)
}

func TestSQLiteDeltaKeepsOpaqueConstraintAndOrderEvidence(t *testing.T) {
	corpus := newSQLiteDeltaCorpus(t)
	base := corpus.baseline.RustSource
	opaque := replaceSQLiteFixtureText(t, base, "AND seq = 1", "AND seq = 2")
	opaque = replaceSQLiteFixtureText(t, opaque, "REFERENCES group_agent_graph_runs(id) ON DELETE RESTRICT",
		"REFERENCES group_agent_graph_runs(id) ON DELETE CASCADE")
	_, report := mustSQLiteDelta(t, corpus.pair(t, opaque))
	if len(report.Columns) != 2 || report.Columns[0].Candidate.Reference == nil ||
		slices.Contains(report.Columns[0].ChangedFields, "reference_target") ||
		!slices.Contains(report.Columns[0].ChangedFields, "reference_declaration_bytes") ||
		!slices.Contains(report.Columns[1].ChangedFields, "declaration_bytes") ||
		len(report.Indexes) != 0 || len(report.UserVersions) != 0 {
		t.Fatal("CHECK or FK action bytes disappeared or became a fabricated typed target change")
	}
	_, baseline := mustSQLiteDelta(t, corpus.pair(t, base))
	reordered := swapSQLiteFixtureStatements(t, base, baseline.Baseline.Statements[2:4])
	_, report = mustSQLiteDelta(t, corpus.pair(t, reordered))
	if report.StatementOrderStatus != "selected_statement_byte_order_changed" ||
		len(report.Tables)+len(report.Columns)+len(report.Indexes)+len(report.UserVersions) != 0 {
		t.Fatal("pure statement reordering became invisible or fabricated typed change")
	}
	carrierOnly := append([]byte("// same selected SQL at a different source offset\n"), base...)
	_, report = mustSQLiteDelta(t, corpus.pair(t, carrierOnly))
	if report.LexicalDeltaStatus != "no_selected_literal_byte_difference" ||
		report.StatementOrderStatus != "selected_statement_byte_sequence_equal" ||
		!slices.Contains(report.Unknown, "rust_carrier_changed_outside_selected_literal") {
		t.Fatal("carrier-only byte or range change confused selected SQL equality")
	}
}

func TestSQLiteDeltaUnavailableAndNewUninterpretedSyntaxDoNotAssertRemoval(t *testing.T) {
	corpus := newSQLiteDeltaCorpus(t)
	badSelection := corpus.pair(t, []byte("fn outside_carrier_grammar() {}"))
	_, unsupported := mustSQLiteDelta(t, badSelection)
	if unsupported.Candidate.Status != "unsupported_selection" || unsupported.Candidate.Source == nil ||
		len(unsupported.Tables)+len(unsupported.Columns)+len(unsupported.Indexes) != 0 {
		t.Fatal("unsupported captured source yielded apparent declaration removal")
	}
	_, absent := mustSQLiteDelta(t, corpus.pair(t, nil))
	if absent.Candidate.Status != "not_observed" || absent.Candidate.Source != nil ||
		absent.LexicalDeltaStatus != "not_comparable" || len(absent.Tables) != 0 {
		t.Fatal("unobserved source became an empty schema")
	}
	gap := replaceSQLiteFixtureText(t, corpus.baseline.RustSource, "CREATE TABLE group_agent_graph_run_events",
		"CREATE TABLE IF NOT EXISTS group_agent_graph_run_events")
	_, report := mustSQLiteDelta(t, corpus.pair(t, gap))
	table, ok := findSQLiteDeltaRow(report.Tables, "", "group_agent_graph_run_events")
	if !ok || table.Status != deltaBaselineOnly || table.Candidate != nil ||
		!slices.Contains(report.Unknown, "selected_syntax_has_uninterpreted_ranges") {
		t.Fatal("new lexical gap failed to retain recognized-only status")
	}
	badSelection.Candidate.RustSource = corpus.baseline.RustSource
	if _, err := CompareSQLiteDeclarations(badSelection); err == nil {
		t.Fatal("old source bytes were accepted against a changed capture")
	}
	foreign := requestSQLiteDelta(corpus.baseline, corpus.capture(t, corpus.baseline.RustSource, "other-project", "foreign"))
	if _, err := CompareSQLiteDeclarations(foreign); err == nil {
		t.Fatal("cross-project SQLite declaration comparison accepted")
	}
}

func newSQLiteDeltaCorpus(t *testing.T) sqliteDeltaCorpus {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	frozen, err := os.ReadFile(sqliteDeltaPriorFixture)
	if err != nil {
		t.Fatal(err)
	}
	old := decodeFixture(t, frozen)
	original := decodeFixtureBytes(t, old.RawRustSourceBase64URL)
	if old.Path != v9RustSource || old.Constant != v9ConstName ||
		sqliteDeltaRawSHA(original) != "5363bb66589daf5b5ff05c5856f56a597bd820bafc8435a5db4a597e65f473e7" {
		t.Fatal("missing exact v9 native frozen preimage")
	}
	corpus := sqliteDeltaCorpus{root: t.TempDir(), git: git}
	filename := corpus.filename()
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, original, 0o644); err != nil {
		t.Fatal(err)
	}
	runFixtureGit(t, git, corpus.root, "init", "-q", "--object-format=sha1")
	runFixtureGit(t, git, corpus.root, "add", "--", v9RustSource)
	runFixtureGit(t, git, corpus.root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic capture of v9 migration declarations")
	corpus.baseline = corpus.capture(t, original, sqliteDeltaFixtureProject, "baseline")
	return corpus
}

func (corpus sqliteDeltaCorpus) filename() string {
	return filepath.Join(corpus.root, filepath.FromSlash(v9RustSource))
}

func (corpus sqliteDeltaCorpus) capture(t *testing.T, raw []byte, projectID, run string) SQLiteDeltaInput {
	t.Helper()
	var err error
	if raw == nil {
		err = os.Remove(corpus.filename())
	} else {
		err = os.WriteFile(corpus.filename(), raw, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	captured, err := projectsnapshot.Capture(t.Context(), corpus.root,
		[]string{"PATH=" + filepath.Dir(corpus.git)}, projectID, "sqlite-delta-"+run)
	if err != nil {
		t.Fatal(err)
	}
	return SQLiteDeltaInput{ProjectProduction: captured.JSON(), RustSource: bytes.Clone(raw)}
}

func (corpus sqliteDeltaCorpus) pair(t *testing.T, raw []byte) SQLiteDeclarationDeltaRequest {
	t.Helper()
	return requestSQLiteDelta(corpus.baseline, corpus.capture(t, raw, sqliteDeltaFixtureProject, "candidate"))
}

func requestSQLiteDelta(before, after SQLiteDeltaInput) SQLiteDeclarationDeltaRequest {
	return SQLiteDeclarationDeltaRequest{Baseline: before, Candidate: after, Path: v9RustSource, Constant: v9ConstName}
}

func (corpus sqliteDeltaCorpus) changedPair(t *testing.T) SQLiteDeclarationDeltaRequest {
	t.Helper()
	raw := corpus.baseline.RustSource
	for _, replacement := range [][2]string{
		{"event_blob BLOB NOT NULL", "event_blob TEXT NOT NULL"},
		{"REFERENCES group_agent_graphs(id) ON DELETE RESTRICT", "REFERENCES group_agent_graph_runs(id) ON DELETE RESTRICT"},
		{"CREATE INDEX group_agent_graph_runs_graph", "CREATE UNIQUE INDEX group_agent_graph_runs_graph"},
		{"(graph_id, created_at_ms DESC, id DESC);", "(id DESC, graph_id, created_at_ms ASC);"},
		{"PRAGMA user_version = 9;", "PRAGMA user_version = 10;"},
	} {
		raw = replaceSQLiteFixtureText(t, raw, replacement[0], replacement[1])
	}
	return corpus.pair(t, raw)
}

func replaceSQLiteFixtureText(t *testing.T, raw []byte, old, new string) []byte {
	t.Helper()
	if bytes.Count(raw, []byte(old)) != 1 {
		t.Fatalf("expected exactly one synthetic edit target: %s", old)
	}
	return bytes.Replace(raw, []byte(old), []byte(new), 1)
}

func swapSQLiteFixtureStatements(t *testing.T, raw []byte, pair []deltaByteWitness) []byte {
	t.Helper()
	first, next := pair[0].Range, pair[1].Range
	result := append(bytes.Clone(raw[:first.StartByte]), raw[next.StartByte:next.EndByte]...)
	result = append(result, raw[first.EndByte:next.StartByte]...)
	result = append(result, raw[first.StartByte:first.EndByte]...)
	return append(result, raw[next.EndByte:]...)
}

func TestSQLiteDeltaStatementOrderDistinguishesMultiplicityAndOffsets(t *testing.T) {
	one := deltaByteWitness{ContentSHA256: sqliteDeltaRawSHA([]byte("first;"))}
	two := deltaByteWitness{ContentSHA256: sqliteDeltaRawSHA([]byte("second;"))}
	shifted := one
	shifted.Range = declarationRange{StartByte: 100, EndByte: 106}
	before := []deltaByteWitness{one, one, two}
	cases := []struct {
		after []deltaByteWitness
		want  string
	}{
		{[]deltaByteWitness{shifted, one, two}, "selected_statement_byte_sequence_equal"},
		{[]deltaByteWitness{one, two, shifted}, "selected_statement_byte_order_changed"},
		{[]deltaByteWitness{one, two, two}, "statement_bytes_or_inventory_changed"},
		{[]deltaByteWitness{one, two}, "statement_bytes_or_inventory_changed"},
	}
	for _, test := range cases {
		if got := compareDeltaStatementOrder(before, test.after); got != test.want {
			t.Fatalf("statement order got %q, want %q", got, test.want)
		}
	}
}

func mustSQLiteDelta(t *testing.T, request SQLiteDeclarationDeltaRequest) ([]byte, sqliteDeltaWire) {
	t.Helper()
	raw, err := CompareSQLiteDeclarations(request)
	if err != nil {
		t.Fatal(err)
	}
	var report sqliteDeltaWire
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.SystemImpactStatus != "unknown" || report.DataLossStatus != "unknown" ||
		report.ReversibilityStatus != "unknown" || report.RollbackStatus != "not_evaluated" ||
		report.Authority != "none" || report.MigrationExecutionStatus != "not_observed" ||
		report.CurrentSchemaStatus != "unknown" || report.Atomic || report.G3Eligible || !report.RequiresInvestigation {
		t.Fatal("SQLite lexical report was promoted to an actual outcome")
	}
	return raw, report
}

func assertSQLiteTypedChanges(t *testing.T, report sqliteDeltaWire) {
	t.Helper()
	column, ok := findSQLiteDeltaRow(report.Columns, "group_agent_graph_run_events", "event_blob")
	if !ok || column.Baseline.DeclaredType != "BLOB" || column.Candidate.DeclaredType != "TEXT" {
		t.Fatal("declared column type drift not proved")
	}
	fk, ok := findSQLiteDeltaRow(report.Columns, "group_agent_graph_runs", "graph_id")
	if !ok || fk.Baseline.Reference.Resolution != unresolvedInSelection || fk.Candidate.Reference.Resolution != matchInSelectedSource ||
		!slices.Contains(fk.ChangedFields, "reference_target") {
		t.Fatal("declared FK target or scoped resolution not retained")
	}
	index, ok := findSQLiteDeltaRow(report.Indexes, "", "group_agent_graph_runs_graph")
	if !ok || index.Baseline.Unique || !index.Candidate.Unique || index.Candidate.Columns[0].Name != "id" {
		t.Fatal("index uniqueness or ordered columns not retained")
	}
	if len(report.UserVersions) != 1 || report.UserVersions[0].Baseline.Value != 9 || report.UserVersions[0].Candidate.Value != 10 {
		t.Fatal("explicit user_version assignment evidence lost")
	}
}

func findSQLiteDeltaRow[T any](rows []deltaRow[T], parent, name string) (deltaRow[T], bool) {
	for _, row := range rows {
		if row.Name == name && row.Parent == parent {
			return row, true
		}
	}
	return deltaRow[T]{}, false
}

func assertSQLiteNativeSide(t *testing.T, input SQLiteDeltaInput, side sqliteDeltaSideEvidence, path, constant string) {
	t.Helper()
	native := mustProject(t, input.ProjectProduction, input.RustSource, path, constant)
	var view projectionWire
	if err := json.Unmarshal(native.JSON(), &view); err != nil {
		t.Fatal(err)
	}
	if side.ArtifactSHA256 != sqliteDeltaRawSHA(native.JSON()) || side.DeclarationsSHA256 != view.DeclarationsSHA256 ||
		side.Source == nil || *side.Source != view.Source || side.Literal == nil || side.Literal.Range != view.SQLLiteralRange {
		t.Fatal("delta side detached from native v1 bytes or exact source")
	}
}

func assertSQLiteDeltaSameHEAD(t *testing.T, request SQLiteDeclarationDeltaRequest, report sqliteDeltaWire) {
	t.Helper()
	before, err := projectsnapshot.Decode(request.Baseline.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	after, err := projectsnapshot.Decode(request.Candidate.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	if before.Envelope().Snapshot.SourceManifest.SourceRevision != after.Envelope().Snapshot.SourceManifest.SourceRevision ||
		report.Baseline.SourceManifestSHA256 == report.Candidate.SourceManifestSHA256 {
		t.Fatal("fixture did not capture a difference under the same Git HEAD")
	}
}

func assertSQLiteDeltaReplay(t *testing.T, raw []byte, report sqliteDeltaWire, request SQLiteDeclarationDeltaRequest) {
	t.Helper()
	reversed := requestSQLiteDelta(request.Candidate, request.Baseline)
	if ReplaySQLiteDeclarationDelta(raw, request) != nil || ReplaySQLiteDeclarationDelta(raw, reversed) == nil ||
		ReplaySQLiteDeclarationDelta(append(bytes.Clone(raw), '\n'), request) == nil {
		t.Fatal("SQLite replay lost exact ordered pair or canonical bytes")
	}
	report.G3Eligible, report.RollbackStatus = true, "passed"
	forged, err := sealSQLiteDeltaWire(report)
	if err != nil || ReplaySQLiteDeclarationDelta(forged, request) == nil {
		t.Fatal("resealed claim promoted a migration verdict or approval")
	}
}
