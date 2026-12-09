package apicontractlexical

import (
	"slices"
	"strings"
	"testing"
)

func TestJSONContractPreservesOriginalTokenRanges(t *testing.T) {
	raw := []byte(" \n{ \"z\" : [ null, true, -1.25e-2 ],\"a\":\"\\u003c&>\" } \n")
	root, err := parseDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	seg := func(n *jsonNode) string { return string(raw[n.rangeInSource.StartByte:n.rangeInSource.EndByte]) }
	array := root.at("z")
	if !slices.Equal(root.keys(), []string{"a", "z"}) || !root.only("z", "a") || root.only("a") ||
		seg(root) != "{ \"z\" : [ null, true, -1.25e-2 ],\"a\":\"\\u003c&>\" }" ||
		root.at("a").text != "<&>" || seg(root.at("a")) != `"\u003c&>"` ||
		!array.is(arrayJSON) || seg(array) != "[ null, true, -1.25e-2 ]" {
		t.Fatal("JSON document lost exact source order, decoding, or byte offsets")
	}
	if !array.array[0].is(nullJSON) || seg(array.array[0]) != "null" ||
		!array.array[1].is(boolJSON) || !array.array[1].truth || seg(array.array[1]) != "true" ||
		!array.array[2].is(numberJSON) || array.array[2].text != "-1.25e-2" ||
		seg(array.array[2]) != "-1.25e-2" {
		t.Fatal("JSON token type, numeric spelling or source range changed")
	}
}

func TestJSONContractRejectsMalformedOrAmbiguousSource(t *testing.T) {
	for _, raw := range []string{
		`{"a":1,"\u0061":2}`, `{"x":{"y":0,"y":1}}`, `{"x":[{},]}`,
		`{"x" 1}`, `{} null`, `[]`, `{"x":`, `{"a":"\ud800"}`, `{"a":"\u202e"}`,
		`{"a":"\ufffd"}`, `{"a":"\n"}`, "{\"x\":\"" + string([]byte{0xff}) + "\"}",
	} {
		if parsed, err := parseDocument([]byte(raw)); err == nil || parsed != nil {
			t.Fatalf("invalid standalone selected document accepted: %q", raw)
		}
	}
}

func TestJSONContractStructuralBounds(t *testing.T) {
	exactDepth := func(n int) string { return `{"x":` + strings.Repeat("[", n) + "0" + strings.Repeat("]", n) + "}" }
	tokens := func(n int) string { return `{"x":[` + strings.Repeat("0,", n-1) + "0]}" }
	for _, raw := range []string{
		exactDepth(maxDepth - 2), tokens(maxTokens - 5),
		`{"x":"` + strings.Repeat("z", maxStringBytes) + `"}`,
	} {
		if _, err := parseDocument([]byte(raw)); err != nil {
			t.Fatalf("exact in-bound input rejected: %v", err)
		}
	}
	for _, raw := range []string{
		exactDepth(maxDepth - 1), tokens(maxTokens - 4),
		`{"x":"` + strings.Repeat("z", maxStringBytes+1) + `"}`,
		`{"x":` + strings.Repeat("1", maxNumberBytes+1) + "}",
		"{}" + strings.Repeat(" ", maxDocumentBytes-1),
	} {
		if _, err := parseDocument([]byte(raw)); err == nil {
			t.Fatal("source outside selected document resource profile accepted")
		}
	}
}
