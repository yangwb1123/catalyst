package sqlitemigrationlexical

import (
	"slices"
	"strings"
	"testing"
)

func TestSQLiteDeclarationsBindNamedOccurrences(t *testing.T) {
	const selected = `-- CREATE TABLE decoy (id TEXT);
create TABLE runs (
 id TEXT NOT NULL PRIMARY KEY,
 parent_id TEXT REFERENCES graphs(id) ON DELETE RESTRICT
   CHECK(instr('REFERENCES phantom(id);,', ',') > 0),
 occurred INTEGER NOT NULL
);
CREATE TABLE events (
 run_id TEXT REFERENCES runs(id),
 seq INTEGER,
 PRIMARY KEY(run_id, seq)
);
CREATE UNIQUE INDEX events_lookup ON events(run_id, seq DESC);
CREATE INDEX events_mismatch ON events(run_id, absent);
PRAGMA user_version = 9;
ALTER TABLE runs ADD payload BLOB;`
	raw, set, err := declarationsFromBody(selected)
	if err != nil || set.StatementCount != 6 || len(set.Tables) != 2 ||
		len(set.Indexes) != 2 || len(set.Pragmas) != 1 || len(set.Gaps) != 2 {
		t.Fatalf("unexpected declaration shape: %+v (%v)", set, err)
	}
	runs, events := set.Tables[0], set.Tables[1]
	if runs.Name != "runs" || len(runs.Columns) != 3 || events.Name != "events" || len(events.Columns) != 2 {
		t.Fatal("table and column membership drifted")
	}
	resolved, unresolved := events.Columns[0].Reference, runs.Columns[1].Reference
	if resolved == nil || unresolved == nil || resolved.Resolution != matchInSelectedSource ||
		unresolved.Resolution != unresolvedInSelection || resolved.Table != "runs" || unresolved.Table != "graphs" ||
		declarationText(raw, unresolved.SourceRange) != "REFERENCES graphs(id) ON DELETE RESTRICT" ||
		declarationText(raw, resolved.TableRange) != "runs" || declarationText(raw, resolved.ColumnRange) != "id" {
		t.Fatalf("FK lexical evidence or local matching drifted: %+v, %+v", resolved, unresolved)
	}
	known, missing := set.Indexes[0], set.Indexes[1]
	if !known.Unique || known.Resolution != matchInSelectedSource || missing.Resolution != unresolvedInSelection ||
		len(known.Columns) != 2 || known.Columns[1].Direction != "desc" ||
		declarationText(raw, known.Columns[1].NameRange) != "seq" || set.Pragmas[0].Value != 9 ||
		declarationText(raw, set.Pragmas[0].NameRange) != "user_version" {
		t.Fatalf("index or pragma lexical evidence drifted: %+v, %+v", known, set.Pragmas)
	}
	if set.Gaps[0].ReasonCode != uninterpretedTableKey || set.Gaps[1].ReasonCode != unsupportedStatement ||
		declarationText(raw, set.Gaps[0].SourceRange) != "PRIMARY KEY(run_id, seq)" ||
		declarationText(raw, set.Gaps[1].SourceRange) != "ALTER TABLE runs ADD payload BLOB" {
		t.Fatalf("expected exact constraint and unsupported statement gaps: %+v", set.Gaps)
	}
}

func TestSQLiteDeclarationsDoNotPartiallyAdmitUnsupportedStatements(t *testing.T) {
	statements := []string{
		`CREATE TABLE iffy (id TEXT, qty VARCHAR(10));`,
		`CREATE TABLE strict_suffix (id INTEGER) STRICT;`,
		`CREATE TABLE named_index_constraint (id INTEGER, CONSTRAINT "named" PRIMARY KEY(id));`,
		`CREATE TABLE generated (id INTEGER, symbol GENERATED ALWAYS AS (id));`,
		`CREATE TABLE qualified (id TEXT REFERENCES main.other(id));`,
		`CREATE TABLE disordered (id TEXT, PRIMARY KEY(id), late INTEGER);`,
		`CREATE INDEX partial ON known(id) WHERE id > 0;`,
		`CREATE INDEX expression ON known(lower(id));`,
		`PRAGMA user_version = -1;`,
	}
	selected := strings.Join(statements, "\n") + "\nCREATE TABLE known(id TEXT);"
	raw, set, err := declarationsFromBody(selected)
	if err != nil || set.StatementCount != len(statements)+1 || len(set.Tables) != 1 ||
		set.Tables[0].Name != "known" || len(set.Indexes) != 0 || len(set.Pragmas) != 0 ||
		len(set.Gaps) != len(statements) {
		t.Fatalf("unsupported grammar leaked parsed rows: %+v (%v)", set, err)
	}
	for i, gap := range set.Gaps {
		if gap.ReasonCode != unsupportedStatement || declarationText(raw, gap.SourceRange)+";" != statements[i] {
			t.Fatalf("gap %d does not preserve exact original span: %+v", i, gap)
		}
	}
}

func TestSQLiteDeclarationsFailClosedBeforePublishingRows(t *testing.T) {
	for _, tc := range []struct{ sql, message string }{
		{`CREATE TABLE x(id INTEGER); CREATE TABLE x(other BLOB);`, "duplicate SQLite declaration"},
		{`CREATE TABLE x(id INTEGER) STRICT; CREATE TABLE x(other BLOB);`, "duplicate SQLite declaration"},
		{`CREATE TABLE x(id INTEGER); CREATE INDEX x ON x(id);`, "duplicate SQLite declaration"},
		{`CREATE TABLE x(id INTEGER, id BLOB);`, "duplicate selected column"},
		{`CREATE TABLE x(id VARCHAR(10), id BLOB);`, "duplicate selected column"},
		{`CREATE TABLE x(id INTEGER REFERENCES a(id) REFERENCES b(id));`, "repeated column REFERENCES"},
		{`CREATE TABLE x(id INTEGER,);`, "empty SQLite declaration list item"},
		{`CREATE TABLE x(id INTEGER CHECK(id;));`, "ambiguous statement delimiter"},
		{`CREATE TABLE x(id INTEGER CHECK());`, "empty CHECK"},
		{`PRAGMA user_version = 9; PRAGMA user_version = 10;`, "duplicate selected user_version"},
		{`PRAGMA user_version = 9223372036854775808;`, "integer range"},
	} {
		_, set, err := declarationsFromBody(tc.sql)
		if err == nil || !strings.Contains(err.Error(), tc.message) ||
			set.StatementCount != 0 || len(set.Tables) != 0 || len(set.Gaps) != 0 {
			t.Fatalf("expected full rejection of %q containing %q, got %+v (%v)", tc.sql, tc.message, set, err)
		}
	}
}

func TestSQLiteDeclarationsDoNotInterpretTableConstraintsOrGuessReferences(t *testing.T) {
	const selected = `CREATE TABLE t (id REAL, foreign_id TEXT,
 CONSTRAINT ref FOREIGN KEY(foreign_id) REFERENCES missing(id),
 UNIQUE(id));
CREATE INDEX named ON external_table(id);
CREATE TABLE child (id TEXT REFERENCES t(absent) ON UPDATE SET NULL ON DELETE NO ACTION);`
	raw, set, err := declarationsFromBody(selected)
	if err != nil || len(set.Tables) != 2 || len(set.Indexes) != 1 || len(set.Gaps) != 2 {
		t.Fatalf("unexpected table-level limits: %+v (%v)", set, err)
	}
	for _, column := range set.Tables[0].Columns {
		if column.Reference != nil {
			t.Fatal("a table constraint was guessed as a column-level reference")
		}
	}
	target := set.Tables[1].Columns[0].Reference
	if target == nil || target.Resolution != unresolvedInSelection || set.Indexes[0].Resolution != unresolvedInSelection {
		t.Fatal("the literal names do not identify complete declared endpoints")
	}
	if !slices.EqualFunc(set.Gaps, []string{
		"CONSTRAINT ref FOREIGN KEY(foreign_id) REFERENCES missing(id)", "UNIQUE(id)",
	}, func(gap declarationGap, expected string) bool {
		return gap.ReasonCode == uninterpretedTableKey && declarationText(raw, gap.SourceRange) == expected
	}) {
		t.Fatal("uninterpreted table constraints lack exact ranges")
	}
}

func TestSQLiteDeclarationsRejectApparentAliasesWithoutAdmittingThem(t *testing.T) {
	aliases := []string{
		`CREATE TABLE ITEM (id INTEGER);`,
		`CREATE TABLE [item] (id INTEGER);`,
		`CREATE TABLE 'Item' (id INTEGER);`,
		`CREATE TABLE "item" (id INTEGER);`,
		"CREATE TABLE `ITEM` (id INTEGER);",
		`CREATE TABLE IF NOT EXISTS item (id INTEGER);`,
		`CREATE TABLE IF NOT EXISTS [ITEM] (id INTEGER);`,
		`CREATE TEMP TABLE [Item] (id INTEGER);`,
		`CREATE VIEW [Item] AS SELECT 1;`,
		`CREATE TABLE main.[Item] (id INTEGER);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS [Item] ON another(id);`,
	}
	const supported = `CREATE TABLE item (id INTEGER); CREATE INDEX item_lookup ON item(id);`
	for _, alias := range aliases {
		_, single, err := declarationsFromBody(alias)
		if err != nil || len(single.Tables) != 0 || len(single.Indexes) != 0 || len(single.Gaps) != 1 {
			t.Fatalf("unsupported spelling created a declaration: %s (%v)", alias, err)
		}
		for _, selected := range []string{alias + " " + supported, supported + " " + alias} {
			_, set, err := declarationsFromBody(selected)
			if err == nil || !strings.Contains(err.Error(), "duplicate SQLite declaration") || set.StatementCount != 0 {
				t.Fatalf("ambiguous declaration was not rejected: %s (%v)", selected, err)
			}
		}
	}
	for _, column := range []string{"ID", "[id]", `"Id"`} {
		_, _, err := declarationsFromBody("CREATE TABLE item (id INTEGER, " + column + " TEXT);")
		if err == nil || !strings.Contains(err.Error(), "duplicate selected column") {
			t.Fatalf("ambiguous column alias %s was not rejected: %v", column, err)
		}
	}
}

func declarationsFromBody(selected string) ([]byte, declarationSet, error) {
	const prefix = `pub(super) const DECLARATIONS: &str = "`
	raw := []byte(prefix + selected + `";`)
	statements, err := tokenizeSQL(raw, span{len(prefix), len(prefix) + len(selected)})
	if err != nil {
		return raw, declarationSet{}, err
	}
	set, err := parseDeclarations(statements)
	return raw, set, err
}

func declarationText(raw []byte, selected declarationRange) string {
	if selected.StartByte < 0 || selected.EndByte > len(raw) || selected.StartByte >= selected.EndByte {
		return ""
	}
	return string(raw[selected.StartByte:selected.EndByte])
}
