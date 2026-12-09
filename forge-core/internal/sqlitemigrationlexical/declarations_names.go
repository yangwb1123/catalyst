package sqlitemigrationlexical

import (
	"fmt"
	"strings"
)

// Unsupported declarations still reserve a directly spelled simple name for
// ambiguity detection. An apparent name never creates a declaration or joins
// a target. Be conservative across qualifiers: no databases are resolved.
func reserveApparentName(names map[string]bool, statement []sqlToken) error {
	name := apparentStatementName(statement)
	if name == "" {
		return nil
	}
	if names[name] {
		return fmt.Errorf("ambiguous duplicate SQLite declaration name %q", name)
	}
	names[name] = true
	return nil
}

func apparentStatementName(tokens []sqlToken) string {
	if !keywordPrefix(tokens, "CREATE") {
		return ""
	}
	tokens = tokens[1:]
	if keywordPrefix(tokens, "TEMP") || keywordPrefix(tokens, "TEMPORARY") {
		tokens = tokens[1:]
	}
	switch {
	case keywordPrefix(tokens, "TABLE"), keywordPrefix(tokens, "INDEX"), keywordPrefix(tokens, "VIEW"):
		tokens = tokens[1:]
	case keywordPrefix(tokens, "UNIQUE", "INDEX"), keywordPrefix(tokens, "VIRTUAL", "TABLE"):
		tokens = tokens[2:]
	default:
		return ""
	}
	if keywordPrefix(tokens, "IF", "NOT", "EXISTS") {
		tokens = tokens[3:]
	}
	if len(tokens) >= 3 && punctuation(tokens[1], ".") {
		tokens = tokens[2:]
	}
	if len(tokens) == 0 {
		return ""
	}
	return apparentIdentifier(tokens[0])
}

func apparentIdentifier(token sqlToken) string {
	raw := token.text
	switch token.kind {
	case wordToken:
	case quotedToken:
		if !simpleIdentifierQuote(raw) {
			return ""
		}
		raw = raw[1 : len(raw)-1]
	default:
		return ""
	}
	if !simpleIdentifier(raw) {
		return ""
	}
	// SQLite identifier matching folds ASCII case, not Unicode.
	return strings.ToLower(raw)
}

func simpleIdentifierQuote(raw string) bool {
	if len(raw) < 2 {
		return false
	}
	switch raw[0] {
	case '\'', '"', '`':
		return raw[len(raw)-1] == raw[0]
	case '[':
		return raw[len(raw)-1] == ']'
	}
	return false
}

func simpleIdentifier(value string) bool {
	if len(value) == 0 || len(value) > maxSQLNameBytes {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') &&
			(i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func tableConstraintHead(tokens []sqlToken) bool {
	return keywordPrefix(tokens, "CONSTRAINT") || keywordPrefix(tokens, "PRIMARY") ||
		keywordPrefix(tokens, "FOREIGN") || keywordPrefix(tokens, "UNIQUE") || keywordPrefix(tokens, "CHECK")
}
