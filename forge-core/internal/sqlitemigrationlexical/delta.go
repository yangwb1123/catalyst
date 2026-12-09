package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
)

// SQLiteDeclarationDeltaRequest names two exact captures and the one common
// Rust path and constant to compare. Their roles state no verified ancestry.
// Callers must not mutate source or capture inputs during either operation.
type SQLiteDeclarationDeltaRequest struct {
	Baseline  SQLiteDeltaInput
	Candidate SQLiteDeltaInput
	Path      string
	Constant  string
}

// CompareSQLiteDeclarations reports only differences within the recognized
// selections. No path is read or migration executed; a missing declaration
// does not prove a live-schema removal or the safety of a migration.
func CompareSQLiteDeclarations(request SQLiteDeclarationDeltaRequest) ([]byte, error) {
	before, err := projectSQLiteDeltaSide(request.Baseline, request.Path, request.Constant)
	if err != nil {
		return nil, fmt.Errorf("SQLite declaration delta baseline: %w", err)
	}
	after, err := projectSQLiteDeltaSide(request.Candidate, request.Path, request.Constant)
	if err != nil {
		return nil, fmt.Errorf("SQLite declaration delta candidate: %w", err)
	}
	if before.Evidence.ProjectID != after.Evidence.ProjectID {
		return nil, fmt.Errorf("SQLite declaration delta requires the same declared project")
	}
	report := newSQLiteDeltaWire(request.Path, request.Constant, before.Evidence, after.Evidence)
	if before.Facts == nil || after.Facts == nil {
		report.Unknown = append(report.Unknown, absentDeltaReasons(before, after)...)
	} else if err := compareRecognizedSQLite(&report, before, after); err != nil {
		return nil, err
	}
	return sealSQLiteDeltaWire(report)
}

// ReplaySQLiteDeclarationDelta reconstructs both native source projections and
// the scoped comparison before matching exact bytes. Expected bytes cannot
// supply a recognized declaration or a deployment, rollback, or gate result.
func ReplaySQLiteDeclarationDelta(expected []byte, request SQLiteDeclarationDeltaRequest) error {
	if len(expected) == 0 || len(expected) > maxProjectionSize {
		return fmt.Errorf("SQLite declaration delta expected wire outside bounds")
	}
	actual, err := CompareSQLiteDeclarations(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("SQLite declaration delta does not match exact reconstruction")
	}
	return nil
}

func absentDeltaReasons(before, after sqliteDeltaDocument) []string {
	reasons := make([]string, 0, 2)
	if before.Facts == nil {
		reasons = append(reasons, "baseline_selection_"+before.Evidence.Status)
	}
	if after.Facts == nil {
		reasons = append(reasons, "candidate_selection_"+after.Evidence.Status)
	}
	return reasons
}

func compareRecognizedSQLite(report *sqliteDeltaWire, before, after sqliteDeltaDocument) error {
	var err error
	report.Tables, report.Columns, err = compareDeltaTables(before.Facts, after.Facts)
	if err != nil {
		return err
	}
	report.Indexes, report.UserVersions, err = compareDeltaIndexes(before.Facts, after.Facts)
	if err != nil {
		return err
	}
	report.LexicalDeltaStatus = "selected_literal_bytes_changed"
	if before.Evidence.Literal.ContentSHA256 == after.Evidence.Literal.ContentSHA256 {
		report.LexicalDeltaStatus = "no_selected_literal_byte_difference"
		if before.Evidence.Source.ContentSHA256 != after.Evidence.Source.ContentSHA256 {
			report.Unknown = append(report.Unknown, "rust_carrier_changed_outside_selected_literal")
		}
	}
	report.StatementOrderStatus = compareDeltaStatementOrder(before.Evidence.Statements, after.Evidence.Statements)
	report.Unknown = append(report.Unknown, observedDeltaLimitations(before.Evidence, after.Evidence)...)
	return nil
}

func observedDeltaLimitations(before, after sqliteDeltaSideEvidence) []string {
	reasons := []string{"opaque_column_and_reference_details_not_evaluated"}
	if len(before.Gaps) != 0 || len(after.Gaps) != 0 {
		reasons = append(reasons, "selected_syntax_has_uninterpreted_ranges")
	}
	if before.UnresolvedReferences > 0 || after.UnresolvedReferences > 0 {
		reasons = append(reasons, "references_unresolved_within_selected_declarations")
	}
	return reasons
}

func compareDeltaStatementOrder(before, after []deltaByteWitness) string {
	if len(before) != len(after) {
		return "statement_bytes_or_inventory_changed"
	}
	counts := make(map[string]int, len(before))
	same := true
	for i, old := range before {
		counts[old.ContentSHA256]++
		counts[after[i].ContentSHA256]--
		same = same && old.ContentSHA256 == after[i].ContentSHA256
	}
	if same {
		return "selected_statement_byte_sequence_equal"
	}
	for _, count := range counts {
		if count != 0 {
			return "statement_bytes_or_inventory_changed"
		}
	}
	return "selected_statement_byte_order_changed"
}
