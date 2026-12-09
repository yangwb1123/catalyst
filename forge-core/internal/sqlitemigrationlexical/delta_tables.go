package sqlitemigrationlexical

import (
	"fmt"
	"maps"
	"slices"
)

type deltaTableWitness struct {
	ColumnOrder []string         `json:"column_order"`
	Declaration deltaByteWitness `json:"declaration"`
}

type deltaColumnWitness struct {
	Declaration  deltaByteWitness             `json:"declaration"`
	DeclaredType string                       `json:"declared_type"`
	Ordinal      int                          `json:"ordinal"`
	Reference    *deltaColumnReferenceWitness `json:"reference"`
}

type deltaColumnReferenceWitness struct {
	Column      string           `json:"column"`
	Declaration deltaByteWitness `json:"declaration"`
	Resolution  string           `json:"resolution"`
	Table       string           `json:"table"`
}

type deltaTableEntry struct {
	witness deltaTableWitness
	columns map[string]deltaColumnWitness
}

func compareDeltaTables(before, after *lexicalFacts) ([]deltaRow[deltaTableWitness], []deltaRow[deltaColumnWitness], error) {
	oldTables, err := indexDeltaTables(before)
	if err != nil {
		return nil, nil, fmt.Errorf("baseline tables: %w", err)
	}
	newTables, err := indexDeltaTables(after)
	if err != nil {
		return nil, nil, fmt.Errorf("candidate tables: %w", err)
	}
	tables := []deltaRow[deltaTableWitness]{}
	columns := []deltaRow[deltaColumnWitness]{}
	for _, name := range deltaTableNames(oldTables, newTables) {
		oldTable, oldOK := oldTables[name]
		newTable, newOK := newTables[name]
		row := deltaTableRow(name, "", oldTable.witness, newTable.witness, oldOK, newOK, changedDeltaTableFields)
		if row.Status != "" {
			tables = append(tables, row)
		}
		columns = appendDeltaColumns(columns, name, oldTable.columns, newTable.columns)
	}
	return tables, columns, nil
}

func indexDeltaTables(facts *lexicalFacts) (map[string]deltaTableEntry, error) {
	if facts == nil {
		return nil, fmt.Errorf("missing lexical facts")
	}
	tables := make(map[string]deltaTableEntry, len(facts.declarations.Tables))
	for _, table := range facts.declarations.Tables {
		if _, exists := tables[table.Name]; exists {
			return nil, fmt.Errorf("duplicate table %q", table.Name)
		}
		entry, err := makeDeltaTableEntry(facts, table)
		if err != nil {
			return nil, fmt.Errorf("table %q: %w", table.Name, err)
		}
		tables[table.Name] = entry
	}
	return tables, nil
}

func makeDeltaTableEntry(facts *lexicalFacts, table tableDeclaration) (deltaTableEntry, error) {
	raw, err := deltaNestedDeclaration(facts.raw, facts.selected, table.SourceRange)
	if err != nil {
		return deltaTableEntry{}, err
	}
	entry := deltaTableEntry{
		witness: deltaTableWitness{ColumnOrder: make([]string, 0, len(table.Columns)), Declaration: raw},
		columns: make(map[string]deltaColumnWitness, len(table.Columns)),
	}
	for ordinal, column := range table.Columns {
		if _, exists := entry.columns[column.Name]; exists {
			return deltaTableEntry{}, fmt.Errorf("duplicate column %q", column.Name)
		}
		witness, err := makeDeltaColumnWitness(facts.raw, table.SourceRange, column, ordinal)
		if err != nil {
			return deltaTableEntry{}, fmt.Errorf("column %q: %w", column.Name, err)
		}
		entry.witness.ColumnOrder = append(entry.witness.ColumnOrder, column.Name)
		entry.columns[column.Name] = witness
	}
	return entry, nil
}

func makeDeltaColumnWitness(raw []byte, parent declarationRange, column columnDeclaration, ordinal int) (deltaColumnWitness, error) {
	declaration, err := deltaNestedDeclaration(raw, parent, column.SourceRange)
	if err != nil {
		return deltaColumnWitness{}, err
	}
	witness := deltaColumnWitness{Declaration: declaration, DeclaredType: column.DeclaredType, Ordinal: ordinal}
	if ref := column.Reference; ref != nil {
		refDeclaration, err := deltaNestedDeclaration(raw, column.SourceRange, ref.SourceRange)
		if err != nil {
			return deltaColumnWitness{}, fmt.Errorf("reference: %w", err)
		}
		witness.Reference = &deltaColumnReferenceWitness{
			Column: ref.Column, Declaration: refDeclaration, Resolution: ref.Resolution, Table: ref.Table,
		}
	}
	return witness, nil
}

func deltaNestedDeclaration(raw []byte, outer, inner declarationRange) (deltaByteWitness, error) {
	if inner.StartByte < outer.StartByte || inner.EndByte > outer.EndByte {
		return deltaByteWitness{}, fmt.Errorf("declaration range is outside its parent range")
	}
	return makeDeltaByteWitness(raw, inner)
}

func appendDeltaColumns(rows []deltaRow[deltaColumnWitness], table string, before, after map[string]deltaColumnWitness) []deltaRow[deltaColumnWitness] {
	for _, name := range deltaTableNames(before, after) {
		oldColumn, oldOK := before[name]
		newColumn, newOK := after[name]
		row := deltaTableRow(name, table, oldColumn, newColumn, oldOK, newOK, changedDeltaColumnFields)
		if row.Status != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

func deltaTableNames[T any](before, after map[string]T) []string {
	names := make([]string, 0, len(before)+len(after))
	names = slices.AppendSeq(names, maps.Keys(before))
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func deltaTableRow[T any](name, parent string, before, after T, oldOK, newOK bool, compare func(T, T) []string) deltaRow[T] {
	row := deltaRow[T]{ChangedFields: []string{}, Name: name, Parent: parent}
	switch {
	case !oldOK:
		row.Candidate, row.Status = &after, deltaCandidateOnly
	case !newOK:
		row.Baseline, row.Status = &before, deltaBaselineOnly
	default:
		row.ChangedFields = compare(before, after)
		if len(row.ChangedFields) != 0 {
			row.Baseline, row.Candidate, row.Status = &before, &after, deltaChanged
		}
	}
	return row
}

func changedDeltaTableFields(a, b deltaTableWitness) []string {
	var fields []string
	if !slices.Equal(a.ColumnOrder, b.ColumnOrder) {
		fields = append(fields, "column_order")
	}
	if a.Declaration.ContentSHA256 != b.Declaration.ContentSHA256 {
		fields = append(fields, "declaration_bytes")
	}
	return fields
}

func changedDeltaColumnFields(a, b deltaColumnWitness) []string {
	var fields []string
	if a.Declaration.ContentSHA256 != b.Declaration.ContentSHA256 {
		fields = append(fields, "declaration_bytes")
	}
	if a.DeclaredType != b.DeclaredType {
		fields = append(fields, "declared_type")
	}
	if a.Ordinal != b.Ordinal {
		fields = append(fields, "ordinal")
	}
	return appendDeltaReferenceFields(fields, a.Reference, b.Reference)
}

func appendDeltaReferenceFields(fields []string, a, b *deltaColumnReferenceWitness) []string {
	if a == nil && b == nil {
		return fields
	}
	if a == nil || b == nil {
		return append(fields, "reference_target")
	}
	if a.Declaration.ContentSHA256 != b.Declaration.ContentSHA256 {
		fields = append(fields, "reference_declaration_bytes")
	}
	if a.Resolution != b.Resolution {
		fields = append(fields, "reference_resolution")
	}
	if a.Table != b.Table || a.Column != b.Column {
		fields = append(fields, "reference_target")
	}
	return fields
}
