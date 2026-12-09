package apicontractlexical

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFixedEventContractActualAuditDeclaration(t *testing.T) {
	path := filepath.Join("..", "..", "..", "docs", "contracts", "forge-prompt-accepted-audit-v1.schema.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	value, err := readEventDeclaration(raw)
	if err != nil {
		t.Fatal(err)
	}
	const identity = "forge.prompt.accepted.v1"
	const schemaURI = "https://forgeos.dev/contracts/forge-prompt-accepted-audit-v1.schema.json"
	if value.EventType != identity || value.SchemaID != identity || value.SchemaURI != schemaURI ||
		value.SchemaVersion != 1 || !bytes.Equal(eventBytes(t, raw, value.Range), bytes.TrimSpace(raw)) {
		t.Fatalf("incorrect actual audit declaration identity: %+v", value)
	}
	assertEventToken(t, raw, value.EventTypeRange, `"`+identity+`"`)
	assertEventToken(t, raw, value.SchemaIDRange, `"`+identity+`"`)
	assertEventToken(t, raw, value.SchemaURIRange, `"`+schemaURI+`"`)
	assertEventToken(t, raw, value.SchemaVersionRange, "1")
	assertAuditEventFields(t, raw, value.Fields)
}

func assertAuditEventFields(t *testing.T, raw []byte, fields []eventField) {
	t.Helper()
	expected := strings.Fields("action actor aggregate_id aggregate_type aggregate_version data_classification " +
		"event_id event_type idempotency_key occurred_at operation_id outcome payload retention_class " +
		"schema_id schema_version source_system tenant_id")
	var names []string
	for _, field := range fields {
		names = append(names, field.Name)
		if !field.Required || field.RequiredRange == nil {
			t.Fatalf("actual audit field %q lost its required witness", field.Name)
		}
		assertEventToken(t, raw, *field.RequiredRange, `"`+field.Name+`"`)
		body := eventBytes(t, raw, field.PropertyRange)
		prefix := bytes.TrimSpace(raw[:field.PropertyRange.StartByte])
		if !json.Valid(body) || body[0] != '{' || body[len(body)-1] != '}' ||
			!bytes.HasSuffix(prefix, []byte(":")) ||
			!bytes.HasSuffix(bytes.TrimSpace(prefix[:len(prefix)-1]), []byte(`"`+field.Name+`"`)) ||
			field.RequiredRange.EndByte >= bytes.Index(raw, []byte(`"properties"`)) {
			t.Fatalf("invalid direct property definition evidence for %q: %s", field.Name, body)
		}
	}
	if !slices.Equal(names, expected) {
		t.Fatalf("unexpected sorted declared field set: %v", names)
	}
}

const syntheticEventDeclaration = `{
  "$schema":"https://json-schema.org/draft/2020-12/schema",
  "$id":"https://fixture.invalid/events/sample-v1.schema.json",
  "type":"object","additionalProperties":false,
  "required":["schema_version","event_type","schema_id"],
  "properties":{
    "event_type":{"const":"example.order.v1"},
    "payload":{"$ref":"https://opaque.invalid/not-retrieved"},
    "schema_id":{"const":"example.order.v1"},
    "schema_version":{"const":1}
  }
}`

func TestFixedEventContractPreservesOpaqueOptionalProperty(t *testing.T) {
	raw := []byte(syntheticEventDeclaration)
	got, err := readEventDeclaration(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Fields) != 4 {
		t.Fatalf("expected four syntactic declarations, got %+v", got.Fields)
	}
	payload := got.Fields[1]
	if payload.Name != "payload" || payload.Required || payload.RequiredRange != nil {
		t.Fatalf("optional opaque property was promoted: %+v", payload)
	}
	assertEventToken(t, raw, payload.PropertyRange, `{"$ref":"https://opaque.invalid/not-retrieved"}`)
}

func TestFixedEventContractRejectsUnsupportedAndAmbiguousRoots(t *testing.T) {
	cases := [][2]string{
		{"draft/2020-12/schema", "draft/2019-09/schema"},
		{`"type":"object"`, `"type":["object","null"]`},
		{`"additionalProperties":false`, `"additionalProperties":true`},
		{`"type":"object"`, `"type":"object","allOf":[false]`},
		{`"type":"object"`, `"type":"object","$ref":"https://opaque.invalid/ref"`},
		{`"type":"object"`, `"type":"object","$dynamicRef":"#anchor"`},
		{`"type":"object"`, `"type":"object","if":{},"then":false`},
		{`"type":"object"`, `"type":"object","patternProperties":{"^a":false}`},
		{`"type":"object"`, `"type":"object","required":[]`},
		{"fixture.invalid/events/", "fixture.invalid/%2e/"},
		{"fixture.invalid/events/", "fixture.invalid/../"},
		{"fixture.invalid/events/", "account@fixture.invalid/events/"},
		{".schema.json", ".schema.json#definition"},
	}
	assertRejectedEventVariants(t, cases)
}

func TestFixedEventContractRejectsMalformedDiscriminatorsAndFields(t *testing.T) {
	cases := [][2]string{
		{`"event_type":{"const":"example.order.v1"}`, `"event_type":{"enum":["example.order.v1"]}`},
		{`"event_type":{"const":"example.order.v1"}`, `"event_type":{"const":"example.order.v1","allOf":[false]}`},
		{`"schema_id":{"const":"example.order.v1"}`, `"schema_id":{"const":"example.other.v1"}`},
		{`"schema_id":{"const":"example.order.v1"}`, `"schema_id":{"const":"example.order.v1","$dynamicRef":"#x"}`},
		{`"schema_id":{"const":"example.order.v1"}`, `"schema_id":{"const":null}`},
		{`"schema_version":{"const":1}`, `"schema_version":{"const":1e0}`},
		{`"schema_version":{"const":1}`, `"schema_version":{"const":1.0}`},
		{`"schema_version":{"const":1}`, `"schema_version":{"const":-1}`},
		{`"schema_version":{"const":1}`, `"schema_version":{"const":0}`},
		{`"schema_version":{"const":1}`, `"schema_version":{"const":4294967296}`},
		{`"schema_version","event_type","schema_id"`, `"schema_version","event_type","payload"`},
		{`"schema_version","event_type","schema_id"`, `"schema_version","event_type","missing"`},
		{`"schema_version","event_type","schema_id"`, `"schema_version","event_type","schema_id","schema_id"`},
		{`"payload":{"$ref":"https://opaque.invalid/not-retrieved"}`, `"payload":false`},
		{`"payload":{"$ref":"https://opaque.invalid/not-retrieved"}`, `"a/b":{}`},
	}
	assertRejectedEventVariants(t, cases)
}

func assertRejectedEventVariants(t *testing.T, cases [][2]string) {
	t.Helper()
	for _, pair := range cases {
		raw := strings.Replace(syntheticEventDeclaration, pair[0], pair[1], 1)
		if raw == syntheticEventDeclaration {
			t.Fatalf("unexercised fixture mutation %q", pair[0])
		}
		if _, err := readEventDeclaration([]byte(raw)); err == nil {
			t.Fatalf("unsupported declaration accepted: %s", pair[1])
		}
	}
}

func readEventDeclaration(raw []byte) (eventContract, error) {
	root, err := parseDocument(raw)
	if err != nil {
		return eventContract{}, err
	}
	return extractEvent(root)
}

func assertEventToken(t *testing.T, raw []byte, r sourceRange, expected string) {
	t.Helper()
	if got := string(eventBytes(t, raw, r)); got != expected {
		t.Fatalf("exact source token got %q, want %q", got, expected)
	}
}

func eventBytes(t *testing.T, raw []byte, r sourceRange) []byte {
	t.Helper()
	if r.StartByte < 0 || r.EndByte <= r.StartByte || r.EndByte > len(raw) {
		t.Fatalf("invalid recorded exact source span: %+v", r)
	}
	return raw[r.StartByte:r.EndByte]
}
