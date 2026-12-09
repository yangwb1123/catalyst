package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestSelectLiteralIgnoresTextDecoysAndPreservesByteOffsets(t *testing.T) {
	const want = "CREATE TABLE rows (a TEXT DEFAULT '字;/* not a Rust comment */');\n" +
		"PRAGMA user_version = 9;"
	raw := []byte(`// const TARGET: &str = "not SQL";
/* 注释 /* const TARGET: &str = "not SQL"; */ */
const OTHER: &str = "const TARGET: &str = decoy; CREATE TABLE elsewhere (id TEXT);";
pub /* ordinary comment */ (super) const TARGET: &str = "` + want + `";
// const TARGET: &str = "not SQL";
`)
	actual, err := selectLiteral(raw, "TARGET")
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(raw, []byte(want))
	if actual != (span{start: start, end: start + len(want)}) ||
		string(raw[actual.start:actual.end]) != want || raw[actual.start-1] != '"' || raw[actual.end] != '"' {
		t.Fatalf("non-exact literal interval: got %+v, byte start %d", actual, start)
	}
}

func TestSelectLiteralRejectsUnprovedRustContexts(t *testing.T) {
	const declared = `const TARGET: &str = "SELECT 1;";`
	cases := map[string]string{
		"no selected item":    `const OTHER: &str = "const TARGET: &str = decoy;";`,
		"comment only":        "// " + declared + "\n/* " + declared + " */",
		"duplicate":           declared + declared,
		"unrelated duplicate": declared + `const A: &str = ""; const A: &str = "";`,
		"nested":              "mod decoy { " + declared + " }",
		"trailing context":    declared + " fn ignore() {}",
		"configured":          "#[cfg(any())]\n" + declared,
		"doc attribute":       "/// docs\n" + declared,
		"raw":                 `const TARGET: &str = r"SELECT 1;";`,
		"escape":              `const TARGET: &str = "SELECT\x20 1;";`,
		"concatenation":       `const TARGET: &str = "SELECT " "1;";`,
		"macro":               `const TARGET: &str = include_str!("other.sql");`,
		"alias":               `const TARGET: &str = OTHER;`,
		"literal suffix":      `const TARGET: &str = "SELECT 1;"suffix;`,
		"byte string":         `const TARGET: &str = b"SELECT 1;";`,
		"public context":      "pub(crate) " + declared,
		"raw identifier":      `const r#TARGET: &str = "SELECT 1;";`,
		"wrong type":          `const TARGET: &'static str = "SELECT 1;";`,
		"empty":               `const TARGET: &str = "";`,
		"unterminated":        `const TARGET: &str = "SELECT 1;`,
		"open comment":        declared + " /* missing closer",
		"invalid UTF-8":       declared + " // \xff",
		"utf-8 BOM":           "\ufeff" + declared,
		"CRLF":                declared + "\r\n",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := selectLiteral([]byte(raw), "TARGET"); err == nil || got != (span{}) {
				t.Fatalf("unproved carrier returned %+v, %v", got, err)
			}
		})
	}
}

func TestSelectLiteralEnforcesSourceAndSelectorBounds(t *testing.T) {
	const prefix = `const TARGET: &str = "SELECT 1;"; //`
	raw := []byte(prefix + strings.Repeat("a", maxSourceBytes-len(prefix)))
	if _, err := selectLiteral(raw, "TARGET"); err != nil {
		t.Fatalf("maximal carrier rejected: %v", err)
	}
	if _, err := selectLiteral(append(raw, 'a'), "TARGET"); err == nil {
		t.Fatal("oversized carrier accepted")
	}
	for _, name := range []string{"", "_", "TARGET ", "const", "ターゲット", strings.Repeat("A", carrierMaxNameBytes+1)} {
		if _, err := selectLiteral(raw, name); err == nil {
			t.Errorf("noncanonical selector %q accepted", name)
		}
	}
}

func TestSelectLiteralEnforcesItemAndCommentNestingBounds(t *testing.T) {
	const declaration = `const TARGET: &str = "SELECT 1;";`
	var many strings.Builder
	many.WriteString(declaration)
	for i := 1; i < carrierMaxItems; i++ {
		fmt.Fprintf(&many, "const OTHER_%d: &str = \"\";", i)
	}
	deep := func(depth int) string {
		return strings.Repeat("/* ", depth) + strings.Repeat(" */", depth) + declaration
	}
	for _, raw := range []string{many.String(), deep(carrierMaxComment)} {
		if _, err := selectLiteral([]byte(raw), "TARGET"); err != nil {
			t.Fatalf("carrier at bound rejected: %v", err)
		}
	}
	for _, raw := range []string{many.String() + `const LAST: &str = "";`, deep(carrierMaxComment + 1)} {
		if _, err := selectLiteral([]byte(raw), "TARGET"); err == nil {
			t.Fatal("carrier over bound accepted")
		}
	}
}
