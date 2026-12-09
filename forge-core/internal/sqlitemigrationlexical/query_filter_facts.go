package sqlitemigrationlexical

import "slices"

// bindQueryFilters joins only typed declarations and full frames from the
// same selected literal. The owning v1 migration report still treats these
// statements as unsupported SQL; the sidecar does not mutate its gaps.
func (report *queryFilterReport) bindQueryFilters(statements [][]sqlToken, tables []tableDeclaration) {
	index := slices.IndexFunc(tables, func(value tableDeclaration) bool { return value.Name == report.Table })
	if index < 0 {
		report.UnknownReasonCodes = append(report.UnknownReasonCodes, "selected_table_declaration_not_observed")
		return
	}
	table := tables[index]
	report.TableDeclaration = &queryFilterTable{NameRange: table.NameRange, SourceRange: table.SourceRange}
	columns := make(map[string]columnDeclaration, len(table.Columns))
	for _, column := range table.Columns {
		columns[column.Name] = column
	}
	for _, statement := range statements {
		if evidence, ok := matchQueryFilter(statement, table.Name, columns); ok {
			report.Queries = append(report.Queries, evidence)
		}
	}
	if len(report.Queries) == 0 {
		report.UnknownReasonCodes = append(report.UnknownReasonCodes, "selected_query_filter_not_observed")
		return
	}
	report.Status = "selected_sql_null_filter_declared"
}

func matchQueryFilter(tokens []sqlToken, table string, columns map[string]columnDeclaration) (queryFilterEvidence, bool) {
	if len(tokens) != 8 || !sqlWordAt(tokens, 0, "SELECT") || !sqlWordAt(tokens, 2, "FROM") ||
		!sqlWordAt(tokens, 4, "WHERE") || !keywordPrefix(tokens[6:], "IS", "NULL") ||
		!bareDeclarationName(tokens[3]) || tokens[3].text != table {
		return queryFilterEvidence{}, false
	}
	projected, projectedOK := bindQueryColumn(tokens[1], columns)
	filtered, filteredOK := bindQueryColumn(tokens[5], columns)
	if !projectedOK || !filteredOK {
		return queryFilterEvidence{}, false
	}
	return queryFilterEvidence{
		Predicate:       queryFilterPredicate{Column: filtered, Operator: "is_null", SourceRange: declarationSource(tokens[4:])},
		ProjectedColumn: projected, SourceRange: declarationSource(tokens), TableRange: toDeclarationRange(tokens[3].rangeInSource),
	}, true
}

func bindQueryColumn(token sqlToken, columns map[string]columnDeclaration) (queryFilterColumn, bool) {
	// Names accepted by the declaration grammar can still be special syntax
	// in an expression position rather than bare column references.
	switch token.text {
	case "cast", "current_date", "current_time", "current_timestamp", "raise":
		return queryFilterColumn{}, false
	}
	column, found := columns[token.text]
	if !found || !bareDeclarationName(token) {
		return queryFilterColumn{}, false
	}
	return queryFilterColumn{
		DeclarationNameRange: column.NameRange, DeclarationSourceRange: column.SourceRange,
		Name: column.Name, QueryNameRange: toDeclarationRange(token.rangeInSource),
	}, true
}
