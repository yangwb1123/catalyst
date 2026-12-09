package datalifecycleplan

import (
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const unresolvedMigrationName = "unresolved_in_selected_source"
const matchedMigrationName = "declared_in_selected_source"

// projectMigration only observes the selected Rust migration declaration.
// Even an exact match never says what schema is applied or what can be restored.
func projectMigration(req Request, capture *sourceevidence.Capture, decl *assetDeclaration) (*migrationEvidence, error) {
	if req.Migration == nil {
		return nil, nil
	}
	selected := *req.Migration
	if decl != nil && (selected.Path != decl.Migration.Path || selected.Constant != decl.Migration.Constant) {
		return nil, fmt.Errorf("migration selection differs from the bound asset declaration")
	}
	native, digest, err := rebuildMigration(req.ProjectProduction, selected, capture)
	if err != nil {
		return nil, err
	}
	evidence := &migrationEvidence{
		ArtifactSHA256: digest, Constant: selected.Constant, DeclarationsSHA256: native.DeclarationsSHA256,
		Columns: []columnEvidence{}, GapCount: len(native.Declarations.Gaps), Indexes: []indexEvidence{},
		Source: native.Source.proof(), Status: "asset_not_selected", UnmatchedClassifications: []string{},
	}
	if decl == nil {
		return evidence, nil
	}
	if err := populateSelectedMigration(evidence, native, selected.Source, *decl); err != nil {
		return nil, err
	}
	return evidence, nil
}

func populateSelectedMigration(out *migrationEvidence, native sqliteNativeReport, raw []byte, decl assetDeclaration) error {
	var table *sqliteNativeTable
	for i := range native.Declarations.Tables {
		candidate := &native.Declarations.Tables[i]
		if candidate.Name != decl.Migration.Table {
			continue
		}
		if table != nil {
			return fmt.Errorf("selected SQLite declaration has repeated table identity")
		}
		table = candidate
	}
	out.Status = "selected_table_not_observed"
	if table == nil {
		for _, classification := range decl.Columns {
			out.UnmatchedClassifications = append(out.UnmatchedClassifications, classification.Name)
		}
		return nil
	}
	if !migrationContains(native.SQLLiteralRange, table.SourceRange) ||
		!migrationNameMatches(raw, table.SourceRange, table.NameRange, table.Name) || len(table.Columns) == 0 {
		return fmt.Errorf("selected SQLite table lacks its exact source range")
	}
	out.Table = &tableEvidence{Name: table.Name, NameRange: table.NameRange, SourceRange: table.SourceRange}
	columns, err := selectMigrationColumns(raw, *table, decl.Columns)
	if err != nil {
		return err
	}
	indexes, err := selectMigrationIndexes(raw, native, table.Name)
	if err != nil {
		return err
	}
	out.Columns, out.Indexes = columns, indexes
	out.UnmatchedClassifications = unmatchedMigrationClassifications(columns, decl.Columns)
	out.Status = "declared_table_observed"
	return nil
}

func selectMigrationColumns(raw []byte, table sqliteNativeTable, classes []columnClassification) ([]columnEvidence, error) {
	declared := make(map[string]string, len(classes))
	for _, row := range classes {
		declared[row.Name] = row.Classification
	}
	result := make([]columnEvidence, 0, len(table.Columns))
	seen := make(map[string]bool, len(table.Columns))
	for _, column := range table.Columns {
		if seen[column.Name] || column.DeclaredType == "" || !migrationContains(table.SourceRange, column.SourceRange) ||
			!migrationNameMatches(raw, column.SourceRange, column.NameRange, column.Name) {
			return nil, fmt.Errorf("selected SQLite column lacks a unique exact source range")
		}
		seen[column.Name] = true
		classification, ok := declared[column.Name]
		if !ok {
			classification = "not_declared"
		}
		ref, err := selectedMigrationReference(raw, column)
		if err != nil {
			return nil, err
		}
		result = append(result, columnEvidence{Classification: classification, DeclaredType: column.DeclaredType,
			Name: column.Name, NameRange: column.NameRange, SourceRange: column.SourceRange, Reference: ref})
	}
	return result, nil
}

func selectedMigrationReference(raw []byte, column sqliteNativeColumn) (*referenceEvidence, error) {
	ref := column.Reference
	if ref == nil {
		return nil, nil
	}
	if (ref.Resolution != matchedMigrationName && ref.Resolution != unresolvedMigrationName) ||
		!migrationContains(column.SourceRange, ref.SourceRange) ||
		!migrationNameMatches(raw, ref.SourceRange, ref.ColumnRange, ref.Column) ||
		!migrationNameMatches(raw, ref.SourceRange, ref.TableRange, ref.Table) {
		return nil, fmt.Errorf("selected SQLite reference lacks its exact source range")
	}
	return &referenceEvidence{Column: ref.Column, Resolution: ref.Resolution, Table: ref.Table, SourceRange: ref.SourceRange}, nil
}

func unmatchedMigrationClassifications(columns []columnEvidence, classes []columnClassification) []string {
	result := []string{}
	seen := make(map[string]bool, len(columns))
	for _, column := range columns {
		seen[column.Name] = true
	}
	for _, class := range classes {
		if !seen[class.Name] {
			result = append(result, class.Name)
		}
	}
	return result
}

func selectMigrationIndexes(raw []byte, native sqliteNativeReport, table string) ([]indexEvidence, error) {
	result := []indexEvidence{}
	for _, index := range native.Declarations.Indexes {
		if index.Table != table {
			continue
		}
		// The outer index shape has no resolution field. Do not promote an
		// unresolved native index into a selected-scope index witness.
		if index.Resolution == unresolvedMigrationName {
			continue
		}
		if index.Resolution != matchedMigrationName ||
			!migrationContains(native.SQLLiteralRange, index.SourceRange) ||
			!migrationNameMatches(raw, index.SourceRange, index.NameRange, index.Name) ||
			!migrationNameMatches(raw, index.SourceRange, index.TableRange, index.Table) || len(index.Columns) == 0 {
			return nil, fmt.Errorf("selected SQLite index lacks its exact source range")
		}
		names := make([]string, 0, len(index.Columns))
		for _, column := range index.Columns {
			if !migrationNameMatches(raw, index.SourceRange, column.NameRange, column.Name) {
				return nil, fmt.Errorf("selected SQLite index column lacks its exact source range")
			}
			names = append(names, column.Name)
		}
		result = append(result, indexEvidence{Columns: names, Name: index.Name, SourceRange: index.SourceRange, Unique: index.Unique})
	}
	return result, nil
}

func migrationContains(outer, inner byteRange) bool {
	return outer.StartByte <= inner.StartByte && inner.StartByte < inner.EndByte && inner.EndByte <= outer.EndByte
}

func migrationNameMatches(raw []byte, outer, inner byteRange, name string) bool {
	return name != "" && migrationContains(outer, inner) && inner.StartByte >= 0 && inner.EndByte <= len(raw) &&
		string(raw[inner.StartByte:inner.EndByte]) == name
}
