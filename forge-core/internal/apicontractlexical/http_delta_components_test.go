package apicontractlexical

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestHTTPComponentDeltaUsesExactBodyBytesNotRanges(t *testing.T) {
	before := componentDeltaDocument(`"Same":true,"Drop":false,"Format":{"type":"string"},"Unused":{"const":1}`)
	after := componentDeltaDocument(`"Unused":{"const":2},"Format":{"type": "string"},"Add":false,"Same":true`)
	baseline := componentDeltaSchemas(t, before)
	candidate := componentDeltaSchemas(t, after)
	if baseline[2].Range == candidate[2].Range || baseline[2].Name != "Same" || candidate[2].Name != "Same" {
		t.Fatal("test requires an unchanged body at a shifted source offset")
	}
	deltas, err := compareHTTPComponents(baseline, before, candidate, after)
	if err != nil {
		t.Fatal(err)
	}
	if len(deltas) != 4 {
		t.Fatalf("want four exact byte changes, got %#v", deltas)
	}
	expected := []struct{ name, status, before, after string }{
		{"Add", "added", "", "false"},
		{"Drop", "removed", "false", ""},
		{"Format", "changed_bytes", `{"type":"string"}`, `{"type": "string"}`},
		{"Unused", "changed_bytes", `{"const":1}`, `{"const":2}`},
	}
	for i, want := range expected {
		delta := deltas[i]
		if delta.Name != want.name || delta.Status != want.status {
			t.Fatalf("row %d: got %#v, want %v", i, delta, want)
		}
		assertHTTPComponentWitness(t, delta.Baseline, before, want.before)
		assertHTTPComponentWitness(t, delta.Candidate, after, want.after)
	}
	slices.Reverse(baseline)
	slices.Reverse(candidate)
	permuted, err := compareHTTPComponents(baseline, before, candidate, after)
	if err != nil || !bytes.Equal(componentDeltaWire(t, deltas), componentDeltaWire(t, permuted)) {
		t.Fatalf("native row order changed canonical delta: %v", err)
	}
}

func TestHTTPComponentDeltaPreservesEmptyArray(t *testing.T) {
	before := componentDeltaDocument(`"Anchor":true`)
	after := componentDeltaDocument(`    "Anchor":true`)
	deltas, err := compareHTTPComponents(componentDeltaSchemas(t, before), before, componentDeltaSchemas(t, after), after)
	if err != nil || string(componentDeltaWire(t, deltas)) != "[]" {
		t.Fatalf("identical bodies with shifted ranges must produce a non-null empty array: %#v, %v", deltas, err)
	}
}

func TestHTTPComponentDeltaRejectsInvalidWitnesses(t *testing.T) {
	schema := func(name string, start, end int) httpSchema {
		return httpSchema{Name: name, Range: sourceRange{StartByte: start, EndByte: end}}
	}
	for _, check := range []struct {
		name    string
		raw     string
		schemas []httpSchema
	}{
		{"negative_start", "true", []httpSchema{schema("X", -1, 4)}},
		{"empty_range", "true", []httpSchema{schema("X", 4, 4)}},
		{"outside_document", "true", []httpSchema{schema("X", 0, 5)}},
		{"invalid_name", "true", []httpSchema{schema("", 0, 4)}},
		{"duplicate_name", "truefalse", []httpSchema{schema("X", 0, 4), schema("X", 4, 9)}},
		{"overlapping_ranges", `{"x":true}`, []httpSchema{schema("X", 0, 10), schema("Y", 5, 9)}},
		{"malformed_body", "{x}", []httpSchema{schema("X", 0, 3)}},
		{"other_json_scalar", "null", []httpSchema{schema("X", 0, 4)}},
		{"widened_range", " true", []httpSchema{schema("X", 0, 5)}},
		{"oversized_document", strings.Repeat(" ", maxDocumentBytes+1), nil},
		{"too_many_components", "true", make([]httpSchema, maxHTTPSchemas+1)},
	} {
		t.Run(check.name, func(t *testing.T) {
			if _, err := compareHTTPComponents(check.schemas, []byte(check.raw), nil, nil); err == nil || !strings.Contains(err.Error(), "baseline components") {
				t.Fatalf("invalid baseline witness accepted: %v", err)
			}
			if _, err := compareHTTPComponents(nil, nil, check.schemas, []byte(check.raw)); err == nil || !strings.Contains(err.Error(), "candidate components") {
				t.Fatalf("invalid candidate witness accepted: %v", err)
			}
		})
	}
}

func componentDeltaDocument(schemas string) []byte {
	return []byte(`{"openapi":"3.1.0","info":{"title":"Test","version":"1"},"paths":{"/things":{"get":{"operationId":"get","responses":{"204":{"description":"ok"}}}}},"components":{"schemas":{` + schemas + `}}}`)
}

func componentDeltaSchemas(t *testing.T, raw []byte) []httpSchema {
	t.Helper()
	root, err := parseDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := extractHTTP(root)
	if err != nil {
		t.Fatal(err)
	}
	return doc.Schemas
}

func assertHTTPComponentWitness(t *testing.T, witness *httpComponentWitness, raw []byte, body string) {
	t.Helper()
	if body == "" {
		if witness != nil {
			t.Fatalf("absent component got a witness: %#v", witness)
		}
		return
	}
	if witness == nil || witness.BodySHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(body))) ||
		string(raw[witness.Range.StartByte:witness.Range.EndByte]) != body {
		t.Fatalf("unbound component witness for %q: %#v", body, witness)
	}
}

func componentDeltaWire(t *testing.T, deltas []httpComponentDelta) []byte {
	t.Helper()
	data, err := encodeContractWire(deltas)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
