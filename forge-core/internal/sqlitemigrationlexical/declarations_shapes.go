package sqlitemigrationlexical

import "fmt"

func parseTableDeclaration(tokens []sqlToken) (tableDeclaration, []declarationGap, error) {
	if len(tokens) < 3 {
		return tableDeclaration{}, nil, fmt.Errorf("missing CREATE TABLE name")
	}
	if !bareDeclarationName(tokens[2]) {
		return tableDeclaration{}, nil, errOutsideDeclarationGrammar
	}
	parts, err := declarationList(tokens[3:])
	if err != nil {
		return tableDeclaration{}, nil, err
	}
	if err := requireUniqueColumnNames(parts); err != nil {
		return tableDeclaration{}, nil, err
	}
	table := tableDeclaration{
		Columns: []columnDeclaration{}, Name: tokens[2].text,
		NameRange: toDeclarationRange(tokens[2].rangeInSource), SourceRange: declarationSource(tokens),
	}
	gaps := []declarationGap{}
	for _, part := range parts {
		if tableConstraint(part) {
			gaps = append(gaps, declarationGap{uninterpretedTableKey, declarationSource(part)})
			continue
		}
		if len(gaps) != 0 {
			return tableDeclaration{}, nil, errOutsideDeclarationGrammar
		}
		column, err := parseColumnDeclaration(part)
		if err != nil {
			return tableDeclaration{}, nil, err
		}
		table.Columns = append(table.Columns, column)
	}
	if len(table.Columns) == 0 {
		return tableDeclaration{}, nil, errOutsideDeclarationGrammar
	}
	return table, gaps, nil
}

func requireUniqueColumnNames(parts [][]sqlToken) error {
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		if tableConstraintHead(part) {
			continue
		}
		name := apparentIdentifier(part[0])
		if name == "" {
			continue
		}
		if seen[name] {
			return fmt.Errorf("duplicate selected column name %q", name)
		}
		seen[name] = true
	}
	return nil
}

func tableConstraint(tokens []sqlToken) bool {
	if keywordPrefix(tokens, "CONSTRAINT") {
		if len(tokens) < 3 || !bareDeclarationName(tokens[1]) {
			return false
		}
		tokens = tokens[2:]
	}
	start := 1
	switch {
	case keywordPrefix(tokens, "PRIMARY", "KEY"), keywordPrefix(tokens, "FOREIGN", "KEY"):
		start = 2
	case keywordPrefix(tokens, "UNIQUE"), keywordPrefix(tokens, "CHECK"):
	default:
		return false
	}
	return len(tokens) > start+2 && punctuation(tokens[start], "(")
}

func parseIndexDeclaration(tokens []sqlToken, unique bool) (indexDeclaration, error) {
	name := 2
	if unique {
		name++
	}
	if len(tokens) < name+3 || !bareDeclarationName(tokens[name]) ||
		!keywordPrefix(tokens[name+1:], "ON") || !bareDeclarationName(tokens[name+2]) {
		return indexDeclaration{}, errOutsideDeclarationGrammar
	}
	parts, err := declarationList(tokens[name+3:])
	if err != nil {
		return indexDeclaration{}, err
	}
	result := indexDeclaration{
		Columns: []indexColumn{}, Name: tokens[name].text,
		NameRange: toDeclarationRange(tokens[name].rangeInSource), Resolution: unresolvedInSelection,
		SourceRange: declarationSource(tokens), Table: tokens[name+2].text,
		TableRange: toDeclarationRange(tokens[name+2].rangeInSource), Unique: unique,
	}
	for _, part := range parts {
		column, err := parseIndexColumn(part)
		if err != nil {
			return indexDeclaration{}, err
		}
		result.Columns = append(result.Columns, column)
	}
	return result, nil
}

func parseIndexColumn(tokens []sqlToken) (indexColumn, error) {
	if !bareDeclarationName(tokens[0]) || len(tokens) > 2 {
		return indexColumn{}, errOutsideDeclarationGrammar
	}
	column := indexColumn{Name: tokens[0].text, NameRange: toDeclarationRange(tokens[0].rangeInSource)}
	if len(tokens) == 2 {
		switch {
		case keywordPrefix(tokens[1:], "ASC"):
			column.Direction = "asc"
		case keywordPrefix(tokens[1:], "DESC"):
			column.Direction = "desc"
		default:
			return indexColumn{}, errOutsideDeclarationGrammar
		}
	}
	return column, nil
}

// declarationList splits only at the outer list's nesting depth. Quoted
// punctuation is never structure; any interior bare terminator is ambiguous.
func declarationList(tokens []sqlToken) ([][]sqlToken, error) {
	if len(tokens) == 0 {
		return nil, fmt.Errorf("missing SQLite declaration list")
	}
	if !punctuation(tokens[0], "(") {
		return nil, errOutsideDeclarationGrammar
	}
	parts := make([][]sqlToken, 0)
	depth, start := 1, 1
	for i := 1; i < len(tokens); i++ {
		switch {
		case punctuation(tokens[i], "("):
			depth++
		case punctuation(tokens[i], ")"):
			depth--
			if depth == 0 {
				if i+1 != len(tokens) {
					return nil, errOutsideDeclarationGrammar
				}
				if start == i {
					return nil, fmt.Errorf("empty SQLite declaration list item")
				}
				return append(parts, tokens[start:i]), nil
			}
		case punctuation(tokens[i], ",") && depth == 1:
			if start == i {
				return nil, fmt.Errorf("empty SQLite declaration list item")
			}
			parts = append(parts, tokens[start:i])
			start = i + 1
		case punctuation(tokens[i], ";"):
			return nil, fmt.Errorf("ambiguous statement delimiter inside SQLite declaration list")
		}
	}
	return nil, fmt.Errorf("unclosed SQLite declaration list")
}
