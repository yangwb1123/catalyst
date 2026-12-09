package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
)

// BuildQueryFilter derives a sidecar for one selected table from one exact
// capture and original Rust source. It observes complete top-level null-filter
// statements, not applied schema, query execution, or default read behavior.
// Callers must not mutate the inputs during BuildQueryFilter or ReplayQueryFilter.
func BuildQueryFilter(input SQLiteDeltaInput, path, constant, table string) ([]byte, error) {
	if !validSQLiteDeltaPath(path) || !validCarrierName(constant) ||
		!bareDeclarationName(sqlToken{text: table, kind: wordToken}) {
		return nil, fmt.Errorf("query filter requires a bounded Rust path, constant, and exact bare table selector")
	}
	bound, err := bindFile(input.ProjectProduction, input.RustSource, path)
	if err != nil {
		return nil, fmt.Errorf("query filter source: %w", err)
	}
	selected, err := selectLiteral(bound.raw, constant)
	if err != nil {
		return nil, fmt.Errorf("query filter Rust literal: %w", err)
	}
	statements, err := tokenizeSQL(bound.raw, selected)
	if err != nil {
		return nil, fmt.Errorf("query filter SQL framing: %w", err)
	}
	declarations, err := parseDeclarations(statements)
	if err != nil {
		return nil, fmt.Errorf("query filter native declarations: %w", err)
	}
	report := newQueryFilterReport(bound, selected, constant, table)
	report.bindQueryFilters(statements, declarations.Tables)
	return sealQueryFilter(report)
}

// ReplayQueryFilter compares exact bytes against an independent rebuild. The
// expected report does not select a table or supply any evidence.
func ReplayQueryFilter(expected []byte, input SQLiteDeltaInput, path, constant, table string) error {
	if len(expected) == 0 || len(expected) > maxProjectionSize {
		return fmt.Errorf("query filter expected wire outside bounds")
	}
	actual, err := BuildQueryFilter(input, path, constant, table)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("query filter report does not match exact reconstruction")
	}
	return nil
}
