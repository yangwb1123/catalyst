package sqlitemigrationlexical

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"testing"
)

func TestDeltaIndexRetainsExactTermsResolutionAndVersionWitness(t *testing.T) {
	before := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER,b TEXT); "+
		"CREATE INDEX chosen ON t(a ASC,b DESC); PRAGMA user_version = 9;")
	after := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER,b TEXT); "+
		"CREATE UNIQUE INDEX chosen ON missing(b,a DESC); PRAGMA user_version = 10;")
	indexes, versions, err := compareDeltaIndexes(before, after)
	if err != nil || len(indexes) != 1 || len(versions) != 1 {
		t.Fatalf("unexpected index and version deltas: %v %v %v", indexes, versions, err)
	}
	row := indexes[0]
	if row.Name != "chosen" || row.Status != deltaChanged || !slices.Equal(row.ChangedFields,
		[]string{"columns", "resolution", "source_bytes", "table", "unique"}) {
		t.Fatalf("incorrect typed index field contrast: %+v", row)
	}
	b, a := row.Baseline, row.Candidate
	if b == nil || a == nil || b.Table != "t" || a.Table != "missing" || b.Unique || !a.Unique ||
		b.Resolution != matchInSelectedSource || a.Resolution != unresolvedInSelection ||
		b.Columns[0].Name != "a" || b.Columns[0].Direction != "asc" ||
		a.Columns[0].Name != "b" || a.Columns[1].Direction != "desc" {
		t.Fatalf("lost ordered terms or local resolution: %+v %+v", b, a)
	}
	assertDeltaIndexedSource(t, before.raw, b.Source, "CREATE INDEX chosen ON t(a ASC,b DESC)")
	assertDeltaIndexedSource(t, after.raw, a.Source, "CREATE UNIQUE INDEX chosen ON missing(b,a DESC)")
	v := versions[0]
	if v.Name != "user_version" || v.Status != deltaChanged ||
		!slices.Equal(v.ChangedFields, []string{"source_bytes", "value"}) ||
		v.Baseline == nil || v.Candidate == nil || v.Baseline.Value != 9 || v.Candidate.Value != 10 ||
		declarationText(after.raw, v.Candidate.ValueRange) != "10" {
		t.Fatalf("lost declared version witness: %+v", v)
	}
	assertDeltaIndexedSource(t, after.raw, v.Candidate.Source, "PRAGMA user_version = 10")
}

func TestDeltaIndexLeavesOffsetOnlyChangesSparseButReportsRawDrift(t *testing.T) {
	const exact = "CREATE TABLE t(a INTEGER); CREATE INDEX idx ON t(a); PRAGMA user_version = 9;"
	before := makeDeltaIndexTestFacts(t, exact)
	shifted := makeDeltaIndexTestFacts(t, "-- moved SQL statements newline\n"+exact)
	indexes, versions, err := compareDeltaIndexes(before, shifted)
	if err != nil || indexes == nil || len(indexes) != 0 || versions == nil || len(versions) != 0 {
		t.Fatalf("offset shifts must leave both empty arrays: %v %v %v", indexes, versions, err)
	}
	after := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER); CREATE   INDEX idx ON t(a); PRAGMA user_version = 009;")
	indexes, versions, err = compareDeltaIndexes(before, after)
	if err != nil || len(indexes) != 1 || len(versions) != 1 ||
		!slices.Equal(indexes[0].ChangedFields, []string{"source_bytes"}) ||
		!slices.Equal(versions[0].ChangedFields, []string{"source_bytes"}) {
		t.Fatalf("expected exact byte drift only: %v %v %v", indexes, versions, err)
	}
}

func TestDeltaIndexRecognizedPresenceDoesNotInferRenamesOrDeletions(t *testing.T) {
	before := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER); CREATE INDEX zz ON t(a); PRAGMA user_version = 9;")
	after := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER); CREATE INDEX IF NOT EXISTS zz ON t(a); CREATE INDEX aa ON t(a);")
	indexes, versions, err := compareDeltaIndexes(before, after)
	if err != nil || len(indexes) != 2 || len(versions) != 1 {
		t.Fatalf("unexpected presence deltas: %v %v %v", indexes, versions, err)
	}
	added, notRecognized := indexes[0], indexes[1]
	if added.Name != "aa" || added.Status != deltaCandidateOnly || added.Baseline != nil || added.Candidate == nil ||
		notRecognized.Name != "zz" || notRecognized.Status != deltaBaselineOnly ||
		notRecognized.Baseline == nil || notRecognized.Candidate != nil ||
		len(after.declarations.Gaps) != 1 || added.ChangedFields == nil || notRecognized.ChangedFields == nil ||
		len(added.ChangedFields) != 0 || len(notRecognized.ChangedFields) != 0 ||
		versions[0].Status != deltaBaselineOnly || versions[0].Candidate != nil {
		t.Fatal("unsupported and missing recognized declarations cannot prove deletions or renames")
	}
	reversedIndexes, reversedVersions, err := compareDeltaIndexes(after, before)
	if err != nil || len(reversedIndexes) != 2 || len(reversedVersions) != 1 ||
		reversedIndexes[0].Status != deltaBaselineOnly || reversedIndexes[1].Status != deltaCandidateOnly ||
		reversedVersions[0].Status != deltaCandidateOnly || reversedVersions[0].Baseline != nil {
		t.Fatal("witness statuses must preserve selected comparison direction")
	}
}

func TestDeltaIndexRejectsMalformedFactsWithoutPartialRows(t *testing.T) {
	before := makeDeltaIndexTestFacts(t, "CREATE TABLE t(a INTEGER); CREATE INDEX idx ON t(a); PRAGMA user_version = 9;")
	check := func(after *lexicalFacts) {
		t.Helper()
		indexes, versions, err := compareDeltaIndexes(before, after)
		if err == nil || indexes != nil || versions != nil {
			t.Fatal("invalid facts should fail closed; no partial deltas allowed")
		}
	}
	check(nil)
	badIndex := *before
	badIndex.declarations.Indexes = append(slices.Clone(before.declarations.Indexes), before.declarations.Indexes[0])
	check(&badIndex)
	badVersion := *before
	badVersion.declarations.Pragmas = append(slices.Clone(before.declarations.Pragmas), before.declarations.Pragmas[0])
	check(&badVersion)
	badRange := *before
	badRange.raw = before.raw[:1]
	check(&badRange)
}

func makeDeltaIndexTestFacts(t *testing.T, input string) *lexicalFacts {
	t.Helper()
	raw, declarations, err := declarationsFromBody(input)
	if err != nil {
		t.Fatal(err)
	}
	return &lexicalFacts{raw: raw, declarations: declarations}
}

func assertDeltaIndexedSource(t *testing.T, raw []byte, proof deltaByteWitness, expected string) {
	t.Helper()
	actual := declarationText(raw, proof.Range)
	hash := sha256.Sum256([]byte(expected))
	if actual != expected || proof.ContentSHA256 != hex.EncodeToString(hash[:]) {
		t.Fatalf("index or version proof differs from its exact independently hashed source range: %q", actual)
	}
}
