package sqlitemigrationlexical

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	sqliteDeltaObserved             = "observed"
	sqliteDeltaNotObserved          = "not_observed"
	sqliteDeltaUnsupportedSelection = "unsupported_selection"
)

// SQLiteDeltaInput binds one side to exact caller-supplied capture and Rust
// bytes. Nil RustSource requests an absence observation, not an empty file.
type SQLiteDeltaInput struct {
	ProjectProduction []byte
	RustSource        []byte
}

type sqliteDeltaDocument struct {
	Evidence sqliteDeltaSideEvidence
	Facts    *lexicalFacts
}

type sqliteDeltaSideEvidence struct {
	ArtifactSHA256       string             `json:"artifact_sha256"`
	DeclarationsSHA256   string             `json:"declarations_sha256"`
	Gaps                 []deltaGapEvidence `json:"gaps"`
	Literal              *deltaByteWitness  `json:"literal"`
	ProjectID            string             `json:"project_id"`
	RunID                string             `json:"run_id"`
	Source               *sourceProof       `json:"source"`
	SourceEnvelopeSHA256 string             `json:"source_envelope_sha256"`
	SourceManifestSHA256 string             `json:"source_manifest_sha256"`
	SourceSnapshotSHA256 string             `json:"source_snapshot_sha256"`
	Statements           []deltaByteWitness `json:"statements"`
	Status               string             `json:"status"`
	UnresolvedReferences int                `json:"unresolved_references"`
}

type deltaGapEvidence struct {
	ReasonCode string           `json:"reason_code"`
	Witness    deltaByteWitness `json:"witness"`
}

func projectSQLiteDeltaSide(input SQLiteDeltaInput, path, constant string) (sqliteDeltaDocument, error) {
	if !validSQLiteDeltaPath(path) || !validCarrierName(constant) || len(input.RustSource) > maxSourceBytes {
		return sqliteDeltaDocument{}, fmt.Errorf("SQLite delta requires a bounded Rust source and constant selection")
	}
	production, err := projectsnapshot.Decode(input.ProjectProduction)
	if err != nil {
		return sqliteDeltaDocument{}, fmt.Errorf("SQLite delta source capture: %w", err)
	}
	envelope := production.Envelope()
	evidence := newSQLiteDeltaSideEvidence(envelope)
	for _, entry := range envelope.Snapshot.SourceManifest.Entries {
		if entry.Path != path {
			continue
		}
		if entry.Kind == "tracked_absent" && input.RustSource == nil {
			break
		}
		if input.RustSource == nil {
			return sqliteDeltaDocument{}, fmt.Errorf("SQLite delta requires the captured regular Rust source preimage")
		}
		bound, err := retainFile(input.RustSource, entry, envelope)
		if err != nil {
			return sqliteDeltaDocument{}, err
		}
		return projectBoundSQLiteDelta(bound, constant, evidence)
	}
	if input.RustSource != nil {
		return sqliteDeltaDocument{}, fmt.Errorf("SQLite delta preimage is not admitted by the source capture")
	}
	return sqliteDeltaDocument{Evidence: evidence}, nil
}

func newSQLiteDeltaSideEvidence(envelope projectsnapshot.Envelope) sqliteDeltaSideEvidence {
	snapshot := envelope.Snapshot
	return sqliteDeltaSideEvidence{
		Gaps: []deltaGapEvidence{}, ProjectID: snapshot.ProjectID, RunID: snapshot.RunID,
		SourceEnvelopeSHA256: envelope.EnvelopeSHA256, SourceManifestSHA256: snapshot.SourceManifestSHA256,
		SourceSnapshotSHA256: snapshot.SnapshotSHA256, Statements: []deltaByteWitness{}, Status: sqliteDeltaNotObserved,
	}
}

func projectBoundSQLiteDelta(bound boundFile, constant string, evidence sqliteDeltaSideEvidence) (sqliteDeltaDocument, error) {
	evidence.Source, evidence.Status = &bound.proof, sqliteDeltaUnsupportedSelection
	facts, err := extractLexicalFacts(bound, constant)
	if err != nil {
		return sqliteDeltaDocument{Evidence: evidence}, nil
	}
	literal, err := makeDeltaByteWitness(facts.raw, facts.selected)
	if err != nil {
		return sqliteDeltaDocument{}, err
	}
	evidence.Statements, err = sqliteDeltaStatementWitnesses(facts)
	if err != nil {
		return sqliteDeltaDocument{}, err
	}
	evidence.Gaps, err = sqliteDeltaGapWitnesses(facts)
	if err != nil {
		return sqliteDeltaDocument{}, err
	}
	evidence.ArtifactSHA256, evidence.DeclarationsSHA256, err = sealSQLiteDeltaNative(facts, bound)
	if err != nil {
		return sqliteDeltaDocument{}, err
	}
	evidence.Literal, evidence.Status = &literal, sqliteDeltaObserved
	evidence.UnresolvedReferences = countSQLiteDeltaUnresolved(facts.declarations)
	return sqliteDeltaDocument{Evidence: evidence, Facts: facts}, nil
}

func sqliteDeltaStatementWitnesses(facts *lexicalFacts) ([]deltaByteWitness, error) {
	selected := span{start: facts.selected.StartByte, end: facts.selected.EndByte}
	frames, err := tokenizeSQL(facts.raw, selected)
	if err != nil {
		return nil, err
	}
	witnesses := make([]deltaByteWitness, 0, len(frames))
	for _, frame := range frames {
		declared := declarationSource(frame)
		// Native v1 ranges exclude separators. Extend the witnessed frame to
		// its exact delimiter; the literal separately covers outer trivia.
		scanner := sqlScanner{raw: facts.raw, cursor: declared.EndByte, end: selected.end}
		delimiter, err := scanner.next()
		if err != nil || !punctuation(delimiter, ";") {
			return nil, fmt.Errorf("SQLite delta statement delimiter is outside the selected frame")
		}
		declared.EndByte = delimiter.rangeInSource.end
		witness, err := makeDeltaByteWitness(facts.raw, declared)
		if err != nil {
			return nil, err
		}
		witnesses = append(witnesses, witness)
	}
	return witnesses, nil
}

func sqliteDeltaGapWitnesses(facts *lexicalFacts) ([]deltaGapEvidence, error) {
	gaps := make([]deltaGapEvidence, 0, len(facts.declarations.Gaps))
	for _, gap := range facts.declarations.Gaps {
		witness, err := makeDeltaByteWitness(facts.raw, gap.SourceRange)
		if err != nil {
			return nil, err
		}
		gaps = append(gaps, deltaGapEvidence{ReasonCode: gap.ReasonCode, Witness: witness})
	}
	return gaps, nil
}

func sealSQLiteDeltaNative(facts *lexicalFacts, bound boundFile) (string, string, error) {
	wire, err := sealProjection(facts.project(bound))
	if err != nil {
		return "", "", err
	}
	var identity struct {
		DeclarationsSHA256 string `json:"declarations_sha256"`
	}
	if err := json.Unmarshal(wire, &identity); err != nil {
		return "", "", err
	}
	return sqliteDeltaRawSHA(wire), identity.DeclarationsSHA256, nil
}

func countSQLiteDeltaUnresolved(declarations declarationSet) int {
	count := 0
	for _, table := range declarations.Tables {
		for _, column := range table.Columns {
			if column.Reference != nil && column.Reference.Resolution == unresolvedInSelection {
				count++
			}
		}
	}
	for _, index := range declarations.Indexes {
		if index.Resolution == unresolvedInSelection {
			count++
		}
	}
	return count
}

func validSQLiteDeltaPath(path string) bool {
	if len(path) > maxSelectedPathBytes || !strings.HasSuffix(path, ".rs") || strings.Contains(path, "\\") ||
		!utf8.ValidString(path) || utf8.RuneCountInString(path) > 4096 {
		return false
	}
	if path[1] == ':' && (path[0] >= 'a' && path[0] <= 'z' || path[0] >= 'A' && path[0] <= 'Z') {
		return false
	}
	parts := strings.Split(path, "/")
	if len(parts) > 256 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	for _, r := range path {
		if unicode.IsControl(r) || r == 0xfeff || r == 0x061c || r == 0x200e || r == 0x200f ||
			r >= 0x2028 && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return false
		}
	}
	return true
}
