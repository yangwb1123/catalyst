package sqlitemigrationlexical

import (
	"slices"
	"strings"
	"testing"
)

func TestSQLTokenFramesKeepQuotesAndAbsoluteRanges(t *testing.T) {
	const sql = "-- ; ignored\n" +
		"CREATE TABLE tasks (id TEXT CHECK(id IN ('a,b', 'c'';d'))," +
		" name TEXT CHECK(name = \"x\"\";f\")); /* CREATE TABLE ignored; */\n" +
		"CREATE INDEX ix ON tasks([name;example]);\n" +
		"PRAGMA user_version = 9; -- end with no LF"
	const prefix = "not part of the selection: "
	raw := []byte(prefix + sql + " also outside")
	selected := span{len(prefix), len(prefix) + len(sql)}
	statements, err := tokenizeSQL(raw, selected)
	if err != nil || len(statements) != 3 {
		t.Fatalf("unexpected SQL statement framing (count %d): %v", len(statements), err)
	}
	assertSQLSourceRanges(t, raw, selected, statements)
	want := []string{"'a,b'", "'c'';d'", "\"x\"\";f\"", "[name;example]"}
	var quotes []string
	for _, statement := range statements {
		for _, token := range statement {
			if token.kind == quotedToken {
				quotes = append(quotes, token.text)
			}
			if token.text == "ignored" || token.text == ";" {
				t.Fatalf("unexpected non-structural token: %+v", token)
			}
		}
	}
	if !slices.Equal(quotes, want) {
		t.Fatalf("quoted tokens = %q, want %q", quotes, want)
	}
	last := statements[2]
	if len(last) != 4 || last[2].kind != punctToken || last[3].kind != integerToken ||
		strings.Join([]string{last[0].text, last[1].text, last[2].text, last[3].text}, " ") != "PRAGMA user_version = 9" {
		t.Fatalf("incorrect pragma lexical tokens: %+v", last)
	}
}

func assertSQLSourceRanges(t *testing.T, raw []byte, selected span, statements [][]sqlToken) {
	t.Helper()
	last := selected.start
	for _, statement := range statements {
		for _, token := range statement {
			source := token.rangeInSource
			if source.start < last || source.end <= source.start || source.end > selected.end ||
				string(raw[source.start:source.end]) != token.text {
				t.Fatalf("token range is not exact selected source evidence: %+v", token)
			}
			last = source.end
		}
	}
}

func TestSQLTokenizerDoesNotSplitUnsupportedNamesIntoBareWords(t *testing.T) {
	const sql = "; SELECT café, price$net, 42nope, x'A123', 35, nested( ; ); ;"
	result, err := tokenizeSQL([]byte(sql), span{0, len(sql)})
	if err != nil || len(result) != 1 || len(result[0]) != 15 {
		t.Fatalf("unexpected tokenization: %+v, %v", result, err)
	}
	tokens := result[0]
	for _, index := range [...]int{1, 3, 5} {
		if tokens[index].kind != otherToken {
			t.Fatalf("unsupported name split or promoted: %+v", tokens[index])
		}
	}
	if tokens[7].kind != quotedToken || tokens[7].text != "x'A123'" ||
		tokens[9].kind != integerToken || tokens[9].text != "35" ||
		tokens[13].kind != punctToken || tokens[13].text != ";" {
		t.Fatalf("unexpected quoted/numeric/nested punctuation tokens: %+v", tokens)
	}
}

func TestSQLTokenizerKeepsBacktickIdentifierAndUnicodeOpaque(t *testing.T) {
	const sql = "SELECT \x60a\x60\x60; DROP TABLE fake;\x60, élan;"
	frames, err := tokenizeSQL([]byte(sql), span{0, len(sql)})
	if err != nil || len(frames) != 1 || len(frames[0]) != 4 {
		t.Fatalf("opaque identifier changed statement framing: %+v, %v", frames, err)
	}
	result := frames[0]
	if result[1].kind != quotedToken || result[1].text != "\x60a\x60\x60; DROP TABLE fake;\x60" ||
		result[3].kind != otherToken || result[3].text != "élan" {
		t.Fatalf("unexpected opaque token lexemes: %+v", result)
	}
}

func TestSQLTokenizerRejectsAmbiguousFraming(t *testing.T) {
	cases := []string{
		"; -- no statements", "CREATE TABLE a (id TEXT)", "PRAGMA user_version = 9; trailing",
		"CREATE TABLE a (id TEXT;", "CREATE TABLE a id);", "CREATE TABLE a (id TEXT); /* truncated",
		"SELECT 'unfinished;", "SELECT \"unfinished;", "SELECT [unfinished;", "SELECT " + string(byte(96)) + "unfinished;",
		"SELECT 'with\x00null';", "SELECT invalid\xff;", "SELECT $parameter(foo;);",
		"CREATE TRIGGER tg UPDATE ON a BEGIN SELECT 1; END;",
		"PRAGMA user_version = 1; CrEaTe/**/TEMPORARY TRIGGER tg UPDATE ON a BEGIN SELECT 1; END;",
		"EXPLAIN QUERY PLAN CREATE TEMP TRIGGER tg UPDATE ON a BEGIN SELECT 1; END;",
		"\ufeffCREATE TRIGGER tg UPDATE ON a BEGIN SELECT 1; END;",
	}
	for _, input := range cases {
		if frames, err := tokenizeSQL([]byte(input), span{0, len(input)}); err == nil || frames != nil {
			t.Errorf("ambiguous source returned partial SQL tokens: %q: %+v, %v", input, frames, err)
		}
	}
	valid := []byte("á;")
	for _, selected := range [...]span{{-1, 2}, {0, len(valid) + 1}, {2, 2}, {1, len(valid)}} {
		if _, err := tokenizeSQL(valid, selected); err == nil {
			t.Errorf("invalid or split UTF-8 source range accepted: %+v", selected)
		}
	}
}

func TestSQLTokenizerBudgetBoundaries(t *testing.T) {
	type budget struct {
		name, at, above string
	}
	budgets := []budget{
		{"source size", "x;" + strings.Repeat(" ", maxSQLSourceBytes-2),
			"x;" + strings.Repeat(" ", maxSQLSourceBytes-1)},
		{"retained tokens", strings.Repeat("x ", maxSQLTokens) + ";",
			strings.Repeat("x ", maxSQLTokens+1) + ";"},
		{"statements", strings.Repeat("VACUUM;", maxSQLStatements), strings.Repeat("VACUUM;", maxSQLStatements+1)},
		{"parentheses", strings.Repeat("(", maxSQLDepth) + "x" + strings.Repeat(")", maxSQLDepth) + ";",
			strings.Repeat("(", maxSQLDepth+1) + "x" + strings.Repeat(")", maxSQLDepth+1) + ";"},
	}
	for _, row := range budgets {
		t.Run(row.name, func(t *testing.T) {
			if _, err := tokenizeSQL([]byte(row.at), span{0, len(row.at)}); err != nil {
				t.Fatalf("exact bound rejected: %v", err)
			}
			if frames, err := tokenizeSQL([]byte(row.above), span{0, len(row.above)}); err == nil || frames != nil {
				t.Fatal("out-of-bounds source emitted SQL tokens")
			}
		})
	}
}
