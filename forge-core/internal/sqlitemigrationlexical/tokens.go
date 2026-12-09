package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxSQLSourceBytes = 256 << 10
	maxSQLTokens      = 16_384
	maxSQLStatements  = 256
	maxSQLDepth       = 64
)

type tokenKind uint8

const (
	wordToken tokenKind = iota + 1
	integerToken
	punctToken
	quotedToken
	otherToken
)

type sqlToken struct {
	text          string
	kind          tokenKind
	rangeInSource span
}

type sqlScanner struct {
	raw         []byte
	cursor, end int
}

type sqlFrames struct {
	statements [][]sqlToken
	pending    []sqlToken
	retained   int
	depth      int
}

// tokenizeSQL lexes the selected literal without rewriting or evaluating SQL.
// Every nonempty frame is explicitly terminated outside quotes and groups.
func tokenizeSQL(raw []byte, selected span) ([][]sqlToken, error) {
	if len(raw) > maxSQLSourceBytes || selected.start < 0 ||
		selected.end > len(raw) || selected.start >= selected.end {
		return nil, fmt.Errorf("SQL source range outside bounds")
	}
	segment := raw[selected.start:selected.end]
	if !utf8.Valid(raw) || !utf8.Valid(segment) || bytes.IndexByte(segment, 0) >= 0 ||
		bytes.Contains(segment, []byte("\uFEFF")) {
		return nil, fmt.Errorf("SQL source must be UTF-8 text without NUL or byte-order marker")
	}
	scan := sqlScanner{raw: raw, cursor: selected.start, end: selected.end}
	var frames sqlFrames
	for {
		token, err := scan.next()
		if err != nil {
			return nil, err
		}
		if token.kind == 0 {
			break
		}
		if err := frames.add(token); err != nil {
			return nil, err
		}
	}
	if len(frames.pending) != 0 || frames.depth != 0 {
		return nil, fmt.Errorf("SQL statement is not explicitly terminated")
	}
	if len(frames.statements) == 0 {
		return nil, fmt.Errorf("SQL literal contains no statements")
	}
	return frames.statements, nil
}

func (scan *sqlScanner) next() (sqlToken, error) {
	if err := scan.skipTrivia(); err != nil {
		return sqlToken{}, err
	}
	if scan.cursor == scan.end {
		return sqlToken{}, nil
	}
	start := scan.cursor
	first := scan.raw[start]
	scan.cursor++
	kind, err := scan.scanToken(first, start)
	if err != nil {
		return sqlToken{}, err
	}
	return sqlToken{string(scan.raw[start:scan.cursor]), kind, span{start, scan.cursor}}, nil
}

func (scan *sqlScanner) scanToken(first byte, start int) (tokenKind, error) {
	switch {
	case first == '\'' || first == '"' || first == '`' || first == '[':
		return quotedToken, scan.scanQuote(first, start)
	case (first == 'x' || first == 'X') && scan.startsWith("'"):
		scan.cursor++
		return quotedToken, scan.scanQuote('\'', start)
	case sqlWordStart(first):
		return scan.scanWord(), nil
	case sqlDigit(first):
		return scan.scanDigits(), nil
	case first >= utf8.RuneSelf:
		scan.scanWord()
		return otherToken, nil
	case strings.IndexByte("(),;=.+-*/%<>!~&|", first) >= 0:
		return punctToken, nil
	default:
		// In particular, parameter syntax is not framed as plain punctuation:
		// SQLite dollar names may include their own parentheses and semicolons.
		return 0, fmt.Errorf("unsupported SQL token at byte %d", start)
	}
}

func (scan *sqlScanner) startsWith(prefix string) bool {
	return bytes.HasPrefix(scan.raw[scan.cursor:scan.end], []byte(prefix))
}

func (scan *sqlScanner) skipTrivia() error {
	for scan.cursor < scan.end {
		switch {
		case sqlSpace(scan.raw[scan.cursor]):
			scan.cursor++
		case scan.startsWith("--"):
			nl := bytes.IndexByte(scan.raw[scan.cursor:scan.end], '\n')
			if nl < 0 {
				scan.cursor = scan.end
			} else {
				scan.cursor += nl + 1
			}
		case scan.startsWith("/*"):
			closeOffset := bytes.Index(scan.raw[scan.cursor+2:scan.end], []byte("*/"))
			if closeOffset < 0 {
				return fmt.Errorf("unterminated SQL block comment at byte %d", scan.cursor)
			}
			scan.cursor += closeOffset + 4
		default:
			return nil
		}
	}
	return nil
}

func (scan *sqlScanner) scanQuote(open byte, start int) error {
	closeQuote := open
	if open == '[' {
		closeQuote = ']'
	}
	for scan.cursor < scan.end {
		current := scan.raw[scan.cursor]
		scan.cursor++
		if current != closeQuote {
			continue
		}
		if open != '[' && scan.cursor < scan.end && scan.raw[scan.cursor] == closeQuote {
			scan.cursor++
			continue
		}
		return nil
	}
	return fmt.Errorf("unterminated SQL quote at byte %d", start)
}

func (scan *sqlScanner) scanWord() tokenKind {
	kind := wordToken
	for scan.cursor < scan.end {
		current := scan.raw[scan.cursor]
		if !sqlWordStart(current) && !sqlDigit(current) {
			if current != '$' && current < utf8.RuneSelf {
				break
			}
			kind = otherToken
		}
		scan.cursor++
	}
	return kind
}

func (scan *sqlScanner) scanDigits() tokenKind {
	for scan.cursor < scan.end && sqlDigit(scan.raw[scan.cursor]) {
		scan.cursor++
	}
	if scan.cursor < scan.end {
		next := scan.raw[scan.cursor]
		if sqlWordStart(next) || next == '$' || next >= utf8.RuneSelf {
			scan.scanWord()
			return otherToken
		}
	}
	return integerToken
}

func sqlWordStart(value byte) bool {
	return value == '_' || value >= 'a' && value <= 'z' || value >= 'A' && value <= 'Z'
}

func sqlDigit(value byte) bool {
	return value >= '0' && value <= '9'
}

func sqlSpace(value byte) bool {
	return value == ' ' || value >= '\t' && value <= '\r'
}

func (frames *sqlFrames) add(token sqlToken) error {
	if token.kind == punctToken {
		switch token.text {
		case "(":
			frames.depth++
		case ")":
			frames.depth--
		case ";":
			if frames.depth == 0 {
				return frames.finish()
			}
		}
		if frames.depth < 0 || frames.depth > maxSQLDepth {
			return fmt.Errorf("SQL parenthesis framing outside bounds at byte %d", token.rangeInSource.start)
		}
	}
	if frames.retained == maxSQLTokens {
		return fmt.Errorf("SQL token limit exceeded")
	}
	frames.retained++
	frames.pending = append(frames.pending, token)
	if len(frames.pending) <= 6 && ambiguousCompoundSQL(frames.pending) {
		return fmt.Errorf("compound SQL statement has unsupported framing")
	}
	return nil
}

func (frames *sqlFrames) finish() error {
	if len(frames.pending) == 0 {
		return nil
	}
	if len(frames.statements) == maxSQLStatements {
		return fmt.Errorf("SQL statement limit exceeded")
	}
	frames.statements = append(frames.statements, frames.pending)
	frames.pending = nil
	return nil
}

// CREATE TRIGGER body semicolons are not statement boundaries. Reject the
// complete literal rather than reporting one of its body statements as DDL.
func ambiguousCompoundSQL(tokens []sqlToken) bool {
	if sqlWordAt(tokens, 0, "EXPLAIN") {
		tokens = tokens[1:]
		if sqlWordAt(tokens, 0, "QUERY") && sqlWordAt(tokens, 1, "PLAN") {
			tokens = tokens[2:]
		}
	}
	if !sqlWordAt(tokens, 0, "CREATE") {
		return false
	}
	head := 1
	if sqlWordAt(tokens, head, "TEMP") || sqlWordAt(tokens, head, "TEMPORARY") {
		head++
	}
	return sqlWordAt(tokens, head, "TRIGGER")
}

func sqlWordAt(tokens []sqlToken, index int, expected string) bool {
	return index < len(tokens) && tokens[index].kind == wordToken &&
		strings.EqualFold(tokens[index].text, expected)
}
