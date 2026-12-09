package sqlitemigrationlexical

import "fmt"

func parseColumnDeclaration(tokens []sqlToken) (columnDeclaration, error) {
	if len(tokens) < 2 || !bareDeclarationName(tokens[0]) || !supportedType(tokens[1]) {
		return columnDeclaration{}, errOutsideDeclarationGrammar
	}
	column := columnDeclaration{
		DeclaredType: tokens[1].text, Name: tokens[0].text, SourceRange: declarationSource(tokens),
		NameRange: toDeclarationRange(tokens[0].rangeInSource),
	}
	tail := tokens[2:]
	for len(tail) > 0 {
		switch {
		case keywordPrefix(tail, "REFERENCES"):
			if column.Reference != nil {
				return columnDeclaration{}, fmt.Errorf("ambiguous repeated column REFERENCES clause")
			}
			reference, n, err := parseColumnReference(tail)
			if err != nil {
				return columnDeclaration{}, err
			}
			column.Reference = &reference
			tail = tail[n:]
		default:
			n, err := opaqueColumnConstraint(tail)
			if err != nil {
				return columnDeclaration{}, err
			}
			tail = tail[n:]
		}
	}
	return column, nil
}

func supportedType(token sqlToken) bool {
	tokens := []sqlToken{token}
	return keywordPrefix(tokens, "INTEGER") || keywordPrefix(tokens, "BLOB") ||
		keywordPrefix(tokens, "TEXT") || keywordPrefix(tokens, "REAL") || keywordPrefix(tokens, "NUMERIC")
}

// Accepted constraints delimit the column and protect name matches from
// decoy keywords. Their semantics (including CHECK expressions) are opaque.
func opaqueColumnConstraint(tokens []sqlToken) (int, error) {
	switch {
	case keywordPrefix(tokens, "NOT", "NULL"), keywordPrefix(tokens, "PRIMARY", "KEY"):
		return 2, nil
	case keywordPrefix(tokens, "NULL"), keywordPrefix(tokens, "UNIQUE"):
		return 1, nil
	case keywordPrefix(tokens, "CHECK"):
		return opaqueParenthesized(tokens)
	default:
		return 0, errOutsideDeclarationGrammar
	}
}

func opaqueParenthesized(tokens []sqlToken) (int, error) {
	if len(tokens) < 3 || !punctuation(tokens[1], "(") {
		return 0, fmt.Errorf("CHECK has no parenthesized expression")
	}
	depth := 1
	for i := 2; i < len(tokens); i++ {
		switch {
		case punctuation(tokens[i], "("):
			depth++
		case punctuation(tokens[i], ")"):
			depth--
			if depth == 0 {
				if i == 2 {
					return 0, fmt.Errorf("empty CHECK expression")
				}
				return i + 1, nil
			}
		}
	}
	return 0, fmt.Errorf("unclosed CHECK expression")
}

func parseColumnReference(tokens []sqlToken) (columnReference, int, error) {
	if len(tokens) < 5 || !bareDeclarationName(tokens[1]) || !punctuation(tokens[2], "(") ||
		!bareDeclarationName(tokens[3]) || !punctuation(tokens[4], ")") {
		return columnReference{}, 0, errOutsideDeclarationGrammar
	}
	n, err := skipReferenceActions(tokens)
	if err != nil {
		return columnReference{}, 0, err
	}
	return columnReference{
		Column: tokens[3].text, ColumnRange: toDeclarationRange(tokens[3].rangeInSource),
		Resolution: unresolvedInSelection, SourceRange: declarationSource(tokens[:n]),
		Table: tokens[1].text, TableRange: toDeclarationRange(tokens[1].rangeInSource),
	}, n, nil
}

func skipReferenceActions(tokens []sqlToken) (int, error) {
	n := 5
	var deleteSeen, updateSeen bool
	for keywordPrefix(tokens[n:], "ON") {
		switch {
		case keywordPrefix(tokens[n+1:], "DELETE") && !deleteSeen:
			deleteSeen = true
		case keywordPrefix(tokens[n+1:], "UPDATE") && !updateSeen:
			updateSeen = true
		default:
			return 0, errOutsideDeclarationGrammar
		}
		n += 2
		switch {
		case keywordPrefix(tokens[n:], "CASCADE"), keywordPrefix(tokens[n:], "RESTRICT"):
			n++
		case keywordPrefix(tokens[n:], "SET", "NULL"), keywordPrefix(tokens[n:], "SET", "DEFAULT"),
			keywordPrefix(tokens[n:], "NO", "ACTION"):
			n += 2
		default:
			return 0, errOutsideDeclarationGrammar
		}
	}
	return n, nil
}
