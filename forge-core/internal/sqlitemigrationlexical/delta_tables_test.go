package sqlitemigrationlexical

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDeltaTableAndColumnOrder(t *testing.T) {
	before := tableDeltaFacts(t, "", "CREATE TABLE z(id TEXT); CREATE TABLE b(id TEXT, kept BLOB);")
	after := tableDeltaFacts(t, "// offset drift\n", "CREATE TABLE a(id TEXT); CREATE TABLE b(kept BLOB, id INTEGER, new_col REAL);")
	tables, columns := readDeltaTableRows(t, before, after)
	checkDeltaTableRowKeys(t, tables, []string{
		"/a:" + deltaCandidateOnly, "/b:" + deltaChanged, "/z:" + deltaBaselineOnly,
	})
	checkDeltaTableRowKeys(t, columns, []string{
		"a/id:" + deltaCandidateOnly, "b/id:" + deltaChanged, "b/kept:" + deltaChanged,
		"b/new_col:" + deltaCandidateOnly, "z/id:" + deltaBaselineOnly,
	})
	changed := tables[1]
	checkDeltaTableFields(t, changed.ChangedFields, "column_order", "declaration_bytes")
	if !slices.Equal(changed.Baseline.ColumnOrder, []string{"id", "kept"}) ||
		!slices.Equal(changed.Candidate.ColumnOrder, []string{"kept", "id", "new_col"}) {
		t.Fatalf("wrong recognized table order: %+v", changed)
	}
	checkDeltaTableSource(t, before, changed.Baseline.Declaration, "CREATE TABLE b(id TEXT, kept BLOB)")
	checkDeltaTableSource(t, after, changed.Candidate.Declaration, "CREATE TABLE b(kept BLOB, id INTEGER, new_col REAL)")
	id, kept := columns[1], columns[2]
	checkDeltaTableFields(t, id.ChangedFields, "declaration_bytes", "declared_type", "ordinal")
	checkDeltaTableFields(t, kept.ChangedFields, "ordinal")
	if id.Baseline.Ordinal != 0 || id.Candidate.Ordinal != 1 ||
		id.Baseline.DeclaredType != "TEXT" || id.Candidate.DeclaredType != "INTEGER" ||
		id.Baseline.Reference != nil || id.Candidate.Reference != nil {
		t.Fatalf("wrong typed column witness: %+v", id)
	}
	checkDeltaTableSource(t, before, id.Baseline.Declaration, "id TEXT")
	checkDeltaTableSource(t, after, id.Candidate.Declaration, "id INTEGER")
}

func TestDeltaTableReferenceChanges(t *testing.T) {
	const targets = "CREATE TABLE old_target(id TEXT); CREATE TABLE new_target(id TEXT);"
	const baseRef = "REFERENCES old_target(id) ON DELETE RESTRICT"
	const changedRef = "REFERENCES new_target(id) ON DELETE CASCADE"
	const actionsOnly = "REFERENCES old_target(id) ON DELETE CASCADE"
	const retained = "CREATE TABLE holder(val TEXT " + baseRef + ");"
	for _, tc := range []struct {
		name, sql, ref, target, resolution string
		fields                             []string
	}{
		{"target", targets + "CREATE TABLE holder(val TEXT " + changedRef + ");", changedRef,
			"new_target", matchInSelectedSource, []string{"declaration_bytes", "reference_declaration_bytes", "reference_target"}},
		{"actions", targets + "CREATE TABLE holder(val TEXT " + actionsOnly + ");", actionsOnly,
			"old_target", matchInSelectedSource, []string{"declaration_bytes", "reference_declaration_bytes"}},
		{"resolution", "CREATE TABLE new_target(id TEXT);" + retained, baseRef,
			"old_target", unresolvedInSelection, []string{"reference_resolution"}},
		{"removed occurrence", targets + "CREATE TABLE holder(val TEXT);", "",
			"", "", []string{"declaration_bytes", "reference_target"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := tableDeltaFacts(t, "", targets+retained)
			after := tableDeltaFacts(t, "", tc.sql)
			_, columns := readDeltaTableRows(t, before, after)
			row := findDeltaColumnRow(t, columns, "holder", "val")
			checkDeltaTableFields(t, row.ChangedFields, tc.fields...)
			oldRef := row.Baseline.Reference
			if oldRef == nil || oldRef.Column != "id" || oldRef.Table != "old_target" || oldRef.Resolution != matchInSelectedSource {
				t.Fatalf("wrong baseline reference witness: %+v", oldRef)
			}
			checkDeltaTableSource(t, before, oldRef.Declaration, baseRef)
			checkDeltaTableReference(t, after, row.Candidate.Reference, tc.ref, tc.target, tc.resolution)
		})
	}
}

func TestDeltaTableOpaqueAndUnrecognizedBodiesStayDistinct(t *testing.T) {
	const tableOld = "CREATE TABLE p(id TEXT CHECK(id <> 'REFERENCES fake(q)'), PRIMARY KEY(id));"
	const tableNew = "CREATE TABLE p(id TEXT CHECK(id <> 'REFERENCES decoy(q)'), UNIQUE(id));"
	oldFacts := tableDeltaFacts(t, "", tableOld)
	newFacts := tableDeltaFacts(t, "", tableNew)
	tables, columns := readDeltaTableRows(t, oldFacts, newFacts)
	checkDeltaTableRowKeys(t, tables, []string{"/p:" + deltaChanged})
	checkDeltaTableRowKeys(t, columns, []string{"p/id:" + deltaChanged})
	checkDeltaTableFields(t, tables[0].ChangedFields, "declaration_bytes")
	checkDeltaTableFields(t, columns[0].ChangedFields, "declaration_bytes")
	if columns[0].Baseline.Reference != nil || columns[0].Candidate.Reference != nil {
		t.Fatal("quoted decoy projected as a foreign key")
	}
	unrecognized := tableDeltaFacts(t, "", "CREATE TABLE p(id TEXT, vt VARCHAR(10));")
	tables, columns = readDeltaTableRows(t, oldFacts, unrecognized)
	checkDeltaTableRowKeys(t, tables, []string{"/p:" + deltaBaselineOnly})
	checkDeltaTableRowKeys(t, columns, []string{"p/id:" + deltaBaselineOnly})
}

func TestDeltaTableConstraintBytesDoNotCreateColumnDeltas(t *testing.T) {
	const body = "CREATE TABLE p(id TEXT, PRIMARY KEY(id))"
	const changedBody = "CREATE TABLE p(id TEXT, UNIQUE(id))"
	before := tableDeltaFacts(t, "", body+";")
	after := tableDeltaFacts(t, "", changedBody+";")
	tables, columns := readDeltaTableRows(t, before, after)
	checkDeltaTableRowKeys(t, tables, []string{"/p:" + deltaChanged})
	checkDeltaTableRowKeys(t, columns, []string{})
	checkDeltaTableFields(t, tables[0].ChangedFields, "declaration_bytes")
	checkDeltaTableSource(t, before, tables[0].Baseline.Declaration, body)
	checkDeltaTableSource(t, after, tables[0].Candidate.Declaration, changedBody)
}

func TestDeltaTablesAreSparseAcrossSourceRelocation(t *testing.T) {
	const p = "CREATE TABLE p(x INTEGER REFERENCES q(id));"
	const q = "CREATE TABLE q(id INTEGER);"
	oldFacts := tableDeltaFacts(t, "", p+q)
	newFacts := tableDeltaFacts(t, "// 移动源字节位置\n", q+"\n"+p)
	tables, columns := readDeltaTableRows(t, oldFacts, newFacts)
	if tables == nil || columns == nil || len(tables) != 0 || len(columns) != 0 {
		t.Fatalf("relocations must produce empty delta arrays: %+v, %+v", tables, columns)
	}
}

func TestDeltaTablesRejectInconsistentPrivateFacts(t *testing.T) {
	const selected = "CREATE TABLE p(id TEXT REFERENCES q(id)); CREATE TABLE q(id TEXT);"
	for _, tc := range []struct {
		name, message string
		mutate        func(*lexicalFacts)
	}{
		{"duplicate table", "duplicate table", func(f *lexicalFacts) {
			f.declarations.Tables = append(f.declarations.Tables, f.declarations.Tables[0])
		}},
		{"duplicate column", "duplicate column", func(f *lexicalFacts) {
			table := &f.declarations.Tables[0]
			table.Columns = append(table.Columns, table.Columns[0])
		}},
		{"table outside literal", "outside its parent range", func(f *lexicalFacts) {
			f.declarations.Tables[0].SourceRange.StartByte = f.selected.StartByte - 1
		}},
		{"column outside owning table", "outside its parent range", func(f *lexicalFacts) {
			f.declarations.Tables[0].Columns[0].SourceRange = f.declarations.Tables[1].Columns[0].SourceRange
		}},
		{"reference outside owning column", "outside its parent range", func(f *lexicalFacts) {
			f.declarations.Tables[0].Columns[0].Reference.SourceRange = f.declarations.Tables[1].Columns[0].SourceRange
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after := tableDeltaFacts(t, "", selected), tableDeltaFacts(t, "", selected)
			tc.mutate(after)
			tables, columns, err := compareDeltaTables(before, after)
			if err == nil || !strings.Contains(err.Error(), "candidate tables: ") || !strings.Contains(err.Error(), tc.message) ||
				tables != nil || columns != nil {
				t.Fatalf("inconsistent private facts did not fail closed: %+v, %+v, %v", tables, columns, err)
			}
		})
	}
}

func tableDeltaFacts(t *testing.T, prefix, sql string) *lexicalFacts {
	t.Helper()
	raw := []byte(prefix + "pub(super) const MIGRATE: &str = \"" + sql + "\";\n")
	facts, err := extractLexicalFacts(boundFile{raw: raw}, "MIGRATE")
	if err != nil {
		t.Fatalf("extract fixture lexical facts: %v", err)
	}
	return facts
}

func readDeltaTableRows(t *testing.T, before, after *lexicalFacts) ([]deltaRow[deltaTableWitness], []deltaRow[deltaColumnWitness]) {
	t.Helper()
	tables, columns, err := compareDeltaTables(before, after)
	if err != nil {
		t.Fatalf("compare fixture lexical facts: %v", err)
	}
	return tables, columns
}

func checkDeltaTableRowKeys[T any](t *testing.T, rows []deltaRow[T], want []string) {
	t.Helper()
	got := make([]string, 0, len(rows))
	for _, row := range rows {
		got = append(got, row.Parent+"/"+row.Name+":"+row.Status)
		switch row.Status {
		case deltaCandidateOnly:
			if row.Baseline != nil || row.Candidate == nil || row.ChangedFields == nil || len(row.ChangedFields) != 0 {
				t.Fatalf("invalid candidate-only witness: %+v", row)
			}
		case deltaBaselineOnly:
			if row.Baseline == nil || row.Candidate != nil || row.ChangedFields == nil || len(row.ChangedFields) != 0 {
				t.Fatalf("invalid baseline-only witness: %+v", row)
			}
		case deltaChanged:
			if row.Baseline == nil || row.Candidate == nil || len(row.ChangedFields) == 0 {
				t.Fatalf("invalid two-sided witness: %+v", row)
			}
		default:
			t.Fatalf("unknown row status: %q", row.Status)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("delta rows got %v; want %v", got, want)
	}
}

func checkDeltaTableFields(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("delta fields got %v; want %v", got, want)
	}
}

func checkDeltaTableSource(t *testing.T, facts *lexicalFacts, witness deltaByteWitness, want string) {
	t.Helper()
	start, end := witness.Range.StartByte, witness.Range.EndByte
	if start < facts.selected.StartByte || end > facts.selected.EndByte || start >= end {
		t.Fatalf("invalid witness range: %+v within %+v", witness.Range, facts.selected)
	}
	if got := string(facts.raw[start:end]); got != want {
		t.Fatalf("witness range selects %q; want %q", got, want)
	}
	if wantHash := fmt.Sprintf("%x", sha256.Sum256([]byte(want))); witness.ContentSHA256 != wantHash {
		t.Fatalf("witness digest got %q; want %q", witness.ContentSHA256, wantHash)
	}
}

func checkDeltaTableReference(t *testing.T, facts *lexicalFacts, got *deltaColumnReferenceWitness, ref, target, resolution string) {
	t.Helper()
	if ref == "" {
		if got != nil {
			t.Fatalf("unexpected candidate reference: %+v", got)
		}
		return
	}
	if got == nil || got.Table != target || got.Column != "id" || got.Resolution != resolution {
		t.Fatalf("wrong candidate reference witness: %+v", got)
	}
	checkDeltaTableSource(t, facts, got.Declaration, ref)
}

func findDeltaColumnRow(t *testing.T, rows []deltaRow[deltaColumnWitness], table, column string) deltaRow[deltaColumnWitness] {
	t.Helper()
	for _, row := range rows {
		if row.Parent == table && row.Name == column && row.Status == deltaChanged {
			return row
		}
	}
	t.Fatalf("did not find a changed row for %s.%s in %+v", table, column, rows)
	return deltaRow[deltaColumnWitness]{}
}
