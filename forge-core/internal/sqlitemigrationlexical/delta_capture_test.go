package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
)

func TestSQLiteDeltaSideRetainsNativeProjectionAndRanges(t *testing.T) {
	const path, constant = "data/migration.rs", "MIGRATION"
	const table = `CREATE TABLE child (id TEXT, parent_id TEXT REFERENCES parent(id), UNIQUE(id)) /* before ; delimiter */ ;`
	const index = `CREATE INDEX lookup ON missing(id);`
	const opaque = `ALTER TABLE child ADD payload BLOB;`
	const version = `PRAGMA user_version = 9;`
	literal := "\n-- decoy;\n" + table + "\n" + index + "\n" + opaque + "\n" + version + "\n-- trailing\n"
	raw := []byte(`const MIGRATION: &str = "` + literal + `";`)
	production := captureFixture(t, path, raw)
	side, err := projectSQLiteDeltaSide(SQLiteDeltaInput{production, raw}, path, constant)
	if err != nil || side.Facts == nil || side.Evidence.Status != sqliteDeltaObserved || side.Evidence.Source == nil ||
		side.Evidence.Literal == nil || len(side.Evidence.Statements) != 4 || len(side.Evidence.Gaps) != 2 ||
		side.Evidence.UnresolvedReferences != 2 {
		t.Fatalf("unexpected bound evidence: %+v (%v)", side.Evidence, err)
	}
	assertSQLiteDeltaNativeSide(t, side.Evidence, production, raw, path, constant)
	assertSQLiteDeltaWitness(t, raw, *side.Evidence.Literal, literal)
	for i, expected := range []string{table, index, opaque, version} {
		assertSQLiteDeltaWitness(t, raw, side.Evidence.Statements[i], expected)
	}
	assertSQLiteDeltaWitness(t, raw, side.Evidence.Gaps[0].Witness, "UNIQUE(id)")
	assertSQLiteDeltaWitness(t, raw, side.Evidence.Gaps[1].Witness, opaque[:len(opaque)-1])
	if side.Evidence.Gaps[0].ReasonCode != uninterpretedTableKey || side.Evidence.Gaps[1].ReasonCode != unsupportedStatement {
		t.Fatal("expected exact constraint and statement reasons")
	}
	raw[0] ^= 1
	if bytes.Equal(raw, side.Facts.raw) {
		t.Fatal("selected lexical facts still alias caller bytes")
	}
}

func assertSQLiteDeltaNativeSide(t *testing.T, evidence sqliteDeltaSideEvidence, production, raw []byte, path, constant string) {
	t.Helper()
	p, err := Project(production, raw, path, constant)
	if err != nil {
		t.Fatal(err)
	}
	var native projectionWire
	if err := json.Unmarshal(p.JSON(), &native); err != nil {
		t.Fatal(err)
	}
	if evidence.ArtifactSHA256 != fmt.Sprintf("%x", sha256.Sum256(p.JSON())) ||
		evidence.DeclarationsSHA256 != native.DeclarationsSHA256 || *evidence.Source != native.Source ||
		evidence.Literal.Range != native.SQLLiteralRange || evidence.SourceEnvelopeSHA256 != native.Source.EnvelopeSHA256 ||
		evidence.SourceManifestSHA256 != native.Source.ManifestSHA256 || evidence.SourceSnapshotSHA256 != native.Source.SnapshotSHA256 ||
		evidence.ProjectID != native.ProjectID || evidence.RunID != native.RunID {
		t.Fatalf("native and delta source binding drifted: %+v", evidence)
	}
}

func assertSQLiteDeltaWitness(t *testing.T, raw []byte, witness deltaByteWitness, expected string) {
	t.Helper()
	if declarationText(raw, witness.Range) != expected || witness.ContentSHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(expected))) {
		t.Fatalf("delta byte witness lost exact source: %+v", witness)
	}
}

func TestSQLiteDeltaSideUnknownAndUnsupportedDoNotInventFacts(t *testing.T) {
	const path, constant = "data/migration.rs", "MIGRATION"
	const supported = `const MIGRATION: &str = "CREATE TABLE t (id TEXT);";`
	production := captureFixture(t, path, []byte(supported))
	for _, unobserved := range []string{"data/absent.rs", "data/untracked-or-unseen.rs", "secrets/excluded.rs"} {
		side, err := projectSQLiteDeltaSide(SQLiteDeltaInput{ProjectProduction: production}, unobserved, constant)
		if err != nil || side.Evidence.Status != sqliteDeltaNotObserved || side.Evidence.Source != nil {
			t.Fatalf("unobserved %q produced positive evidence: %+v (%v)", unobserved, side.Evidence, err)
		}
		assertSQLiteDeltaSideNoNative(t, side)
	}
	for _, badContent := range []string{"", `this is malformed Rust`, `const OTHER: &str = "CREATE TABLE t (id TEXT);";`,
		`const MIGRATION: &str = "CREATE TABLE t (id TEXT)";`} {
		raw := []byte(badContent)
		side, err := projectSQLiteDeltaSide(SQLiteDeltaInput{captureFixture(t, path, raw), raw}, path, constant)
		if err != nil || side.Evidence.Status != sqliteDeltaUnsupportedSelection || side.Evidence.Source == nil ||
			side.Evidence.Source.ContentSHA256 != fmt.Sprintf("%x", sha256.Sum256(raw)) {
			t.Fatalf("captured unsupported source lost evidence: %+v (%v)", side.Evidence, err)
		}
		assertSQLiteDeltaSideNoNative(t, side)
	}
}

func assertSQLiteDeltaSideNoNative(t *testing.T, side sqliteDeltaDocument) {
	t.Helper()
	e := side.Evidence
	if side.Facts != nil || e.ArtifactSHA256 != "" || e.DeclarationsSHA256 != "" || e.Literal != nil ||
		e.Statements == nil || len(e.Statements) != 0 || e.Gaps == nil || len(e.Gaps) != 0 || e.UnresolvedReferences != 0 ||
		e.SourceEnvelopeSHA256 == "" || e.SourceManifestSHA256 == "" || e.SourceSnapshotSHA256 == "" ||
		e.ProjectID != "example-data" || e.RunID != "migration-fixture" {
		t.Fatalf("indeterminate side does not preserve only capture identity and available raw proof: %+v", e)
	}
}

func TestSQLiteDeltaSideRejectsUnboundBytesAndInvalidSelectors(t *testing.T) {
	const path, constant = "data/migration.rs", "MIGRATION"
	raw := []byte(`const MIGRATION: &str = "CREATE TABLE t (id TEXT);";`)
	production := captureFixture(t, path, raw)
	edited := bytes.Clone(raw)
	edited[0] ^= 1
	for _, tc := range []struct {
		production, raw []byte
		path, constant  string
	}{
		{production, nil, path, constant},
		{production, edited, path, constant},
		{production, raw, "data/absent.rs", constant},
		{production, []byte{}, "data/unobserved.rs", constant},
		{append(bytes.Clone(production), '\n'), raw, path, constant},
		{production, nil, "data/../unsafe.rs", constant},
		{production, nil, "C:unsafe.rs", constant},
		{production, nil, "data/unsafe\u202e.rs", constant},
		{production, raw, path, "fn"},
	} {
		if side, err := projectSQLiteDeltaSide(SQLiteDeltaInput{tc.production, tc.raw}, tc.path, tc.constant); err == nil || side.Facts != nil {
			t.Fatalf("invalid capture/selector for %q produced an observation: %+v (%v)", tc.path, side.Evidence, err)
		}
	}
}
