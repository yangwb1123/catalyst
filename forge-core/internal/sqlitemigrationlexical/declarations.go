package sqlitemigrationlexical

import (
	"errors"
	"fmt"
	"strconv"
)

const (
	matchInSelectedSource = "declared_in_selected_source"
	unresolvedInSelection = "unresolved_in_selected_source"
	unsupportedStatement  = "unsupported_sql_statement"
	uninterpretedTableKey = "table_constraint_not_interpreted"
	maxSQLNameBytes       = 128
)

var errOutsideDeclarationGrammar = errors.New("outside supported SQLite declaration grammar")

type declarationRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type declarationSet struct {
	Gaps           []declarationGap    `json:"gaps"`
	Indexes        []indexDeclaration  `json:"indexes"`
	Pragmas        []pragmaDeclaration `json:"pragmas"`
	StatementCount int                 `json:"statement_count"`
	Tables         []tableDeclaration  `json:"tables"`
}

type declarationGap struct {
	ReasonCode  string           `json:"reason_code"`
	SourceRange declarationRange `json:"source_range"`
}

type tableDeclaration struct {
	Columns     []columnDeclaration `json:"columns"`
	Name        string              `json:"name"`
	NameRange   declarationRange    `json:"name_range"`
	SourceRange declarationRange    `json:"source_range"`
}

type columnDeclaration struct {
	DeclaredType string           `json:"declared_type"`
	Name         string           `json:"name"`
	NameRange    declarationRange `json:"name_range"`
	Reference    *columnReference `json:"reference"`
	SourceRange  declarationRange `json:"source_range"`
}

type columnReference struct {
	Column      string           `json:"column"`
	ColumnRange declarationRange `json:"column_range"`
	Resolution  string           `json:"resolution"`
	SourceRange declarationRange `json:"source_range"`
	Table       string           `json:"table"`
	TableRange  declarationRange `json:"table_range"`
}

type indexDeclaration struct {
	Columns     []indexColumn    `json:"columns"`
	Name        string           `json:"name"`
	NameRange   declarationRange `json:"name_range"`
	Resolution  string           `json:"resolution"`
	SourceRange declarationRange `json:"source_range"`
	Table       string           `json:"table"`
	TableRange  declarationRange `json:"table_range"`
	Unique      bool             `json:"unique"`
}

type indexColumn struct {
	Direction string           `json:"direction"`
	Name      string           `json:"name"`
	NameRange declarationRange `json:"name_range"`
}

type pragmaDeclaration struct {
	NameRange   declarationRange `json:"name_range"`
	SourceRange declarationRange `json:"source_range"`
	Value       int64            `json:"value"`
	ValueRange  declarationRange `json:"value_range"`
}

// parseDeclarations records lexical spelling and occurrence ranges only. Names
// are joined within the selected declaration set, not through an applied schema.
func parseDeclarations(statements [][]sqlToken) (declarationSet, error) {
	if len(statements) == 0 {
		return declarationSet{}, fmt.Errorf("no SQL statements to classify")
	}
	set := declarationSet{
		StatementCount: len(statements), Gaps: []declarationGap{},
		Indexes: []indexDeclaration{}, Pragmas: []pragmaDeclaration{}, Tables: []tableDeclaration{},
	}
	names := make(map[string]bool)
	for i, statement := range statements {
		if len(statement) == 0 {
			return declarationSet{}, fmt.Errorf("empty SQL statement token slice at index %d", i)
		}
		err := set.addStatement(statement, names)
		if errors.Is(err, errOutsideDeclarationGrammar) {
			set.Gaps = append(set.Gaps, declarationGap{unsupportedStatement, declarationSource(statement)})
			continue
		}
		if err != nil {
			return declarationSet{}, fmt.Errorf("SQL statement %d: %w", i+1, err)
		}
	}
	set.resolveDeclaredTargets()
	return set, nil
}

func (set *declarationSet) addStatement(statement []sqlToken, names map[string]bool) error {
	if err := reserveApparentName(names, statement); err != nil {
		return err
	}
	switch {
	case keywordPrefix(statement, "CREATE", "TABLE"):
		table, gaps, err := parseTableDeclaration(statement)
		if err != nil {
			return err
		}
		set.Tables = append(set.Tables, table)
		set.Gaps = append(set.Gaps, gaps...)
	case keywordPrefix(statement, "CREATE", "INDEX") || keywordPrefix(statement, "CREATE", "UNIQUE", "INDEX"):
		unique := keywordPrefix(statement, "CREATE", "UNIQUE", "INDEX")
		index, err := parseIndexDeclaration(statement, unique)
		if err != nil {
			return err
		}
		set.Indexes = append(set.Indexes, index)
	case keywordPrefix(statement, "PRAGMA", "USER_VERSION"):
		pragma, err := parseVersionAssignment(statement)
		if err != nil {
			return err
		}
		if len(set.Pragmas) != 0 {
			return fmt.Errorf("duplicate selected user_version assignment")
		}
		set.Pragmas = append(set.Pragmas, pragma)
	default:
		return errOutsideDeclarationGrammar
	}
	return nil
}

func (set *declarationSet) resolveDeclaredTargets() {
	tables := make(map[string]map[string]bool, len(set.Tables))
	for _, table := range set.Tables {
		names := make(map[string]bool, len(table.Columns))
		for _, column := range table.Columns {
			names[column.Name] = true
		}
		tables[table.Name] = names
	}
	for _, table := range set.Tables {
		for _, column := range table.Columns {
			if target := column.Reference; target != nil && tables[target.Table][target.Column] {
				target.Resolution = matchInSelectedSource
			}
		}
	}
	for i := range set.Indexes {
		index := &set.Indexes[i]
		if indexColumnsDeclared(tables[index.Table], index.Columns) {
			index.Resolution = matchInSelectedSource
		}
	}
}

func indexColumnsDeclared(names map[string]bool, columns []indexColumn) bool {
	for _, column := range columns {
		if !names[column.Name] {
			return false
		}
	}
	return len(columns) != 0
}

func parseVersionAssignment(tokens []sqlToken) (pragmaDeclaration, error) {
	if len(tokens) != 4 || !punctuation(tokens[2], "=") || tokens[3].kind != integerToken {
		return pragmaDeclaration{}, errOutsideDeclarationGrammar
	}
	value, err := strconv.ParseInt(tokens[3].text, 10, 64)
	if err != nil {
		return pragmaDeclaration{}, fmt.Errorf("user_version declaration exceeds canonical integer range")
	}
	return pragmaDeclaration{
		NameRange: toDeclarationRange(tokens[1].rangeInSource), SourceRange: declarationSource(tokens),
		Value: value, ValueRange: toDeclarationRange(tokens[3].rangeInSource),
	}, nil
}

func toDeclarationRange(value span) declarationRange {
	return declarationRange{EndByte: value.end, StartByte: value.start}
}

func declarationSource(tokens []sqlToken) declarationRange {
	return declarationRange{
		StartByte: tokens[0].rangeInSource.start,
		EndByte:   tokens[len(tokens)-1].rangeInSource.end,
	}
}

func keywordPrefix(tokens []sqlToken, words ...string) bool {
	if len(tokens) < len(words) {
		return false
	}
	for i, word := range words {
		if !sqlWordAt(tokens, i, word) {
			return false
		}
	}
	return true
}

func punctuation(token sqlToken, text string) bool {
	return token.kind == punctToken && token.text == text
}

func bareDeclarationName(token sqlToken) bool {
	if token.kind != wordToken || token.text == "" || apparentIdentifier(token) != token.text {
		return false
	}
	switch token.text {
	case "alter", "as", "check", "collate", "constraint", "create", "default", "delete",
		"drop", "exists", "foreign", "if", "index", "insert", "key", "not", "null", "on",
		"pragma", "primary", "references", "select", "table", "temporary", "trigger", "unique",
		"update", "view", "where", "without":
		return false
	}
	return true
}
