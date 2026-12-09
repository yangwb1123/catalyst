package grantrequestsetcontract

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func requireDecodeError(t *testing.T, raw []byte, fragment string) {
	t.Helper()
	_, err := DecodeRequestSet(raw)
	if err == nil || fragment != "" && !strings.Contains(err.Error(), fragment) {
		t.Fatalf("decode error = %v, want fragment %q", err, fragment)
	}
}

func TestStrictDecoderRejectsCanonicalSyntaxAndTypedShapeDrift(t *testing.T) {
	_, goldenRaw := golden(t)
	object, err := rawObject(goldenRaw, "golden")
	if err != nil {
		t.Fatal(err)
	}
	object["unexpected"] = true
	unknown, err := CanonicalJSON(object)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name     string
		raw      []byte
		fragment string
	}{
		{"leading whitespace", append([]byte(" "), goldenRaw...), "exact compact canonical"},
		{"trailing whitespace", append(append([]byte(nil), goldenRaw...), '\n'), "exact compact canonical"},
		{"duplicate", append([]byte(`{"api_version":"duplicate",`), goldenRaw[1:]...), "duplicate JSON key"},
		{"unknown", unknown, "invalid typed JSON"},
		{"float", []byte(`{"a":1.0}`), "canonical signed int64"},
		{"int64 overflow", []byte(`{"a":9223372036854775808}`), "canonical signed int64"},
		{"non-canonical integer", []byte(`{"a":-0}`), "canonical signed int64"},
		{"key ordering", []byte(`{"b":0,"a":0}`), "exact compact canonical"},
		{"escaped scalar", []byte(`{"a":"\u0061"}`), "exact compact canonical"},
		{"invalid UTF-8", []byte{'{', '"', 'a', '"', ':', '"', 0xff, '"', '}'}, "valid UTF-8"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) { requireDecodeError(t, test.raw, test.fragment) })
	}
}

func TestStrictDecoderRejectsMissingExactField(t *testing.T) {
	_, raw := golden(t)
	object, err := rawObject(raw, "golden")
	if err != nil {
		t.Fatal(err)
	}
	delete(object, "persistence")
	candidate, err := CanonicalJSON(object)
	if err != nil {
		t.Fatal(err)
	}
	requireDecodeError(t, candidate, "omits or changes an exact typed field")
}

func wideObject(fields int) []byte {
	parts := make([]string, fields)
	for index := range parts {
		parts[index] = fmt.Sprintf(`"field_%03d":0`, index)
	}
	return []byte("{" + strings.Join(parts, ",") + "}")
}

func TestStrictDecoderRejectsDepthWidthArrayAndStringBombs(t *testing.T) {
	deep := []byte(strings.Repeat("[", maxDepth+1) + "0" + strings.Repeat("]", maxDepth+1))
	wide := wideObject(maxObjectFields + 1)
	array := []byte("[" + strings.Repeat("0,", maxArrayItems) + "0]")
	longString := []byte(`{"a":"` + strings.Repeat("a", maxStringBytes+1) + `"}`)
	cases := []struct {
		name, fragment string
		raw            []byte
	}{
		{"depth", "depth exceeds", deep},
		{"width", "field count exceeds", wide},
		{"array", "array item count exceeds", array},
		{"string", "string must be valid UTF-8", longString},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) { requireDecodeError(t, test.raw, test.fragment) })
	}
}

func TestStrictDecoderRejectsAggregateNodeBombBeforeMaterialization(t *testing.T) {
	bomb := []byte("[" + strings.Repeat("0,", maxJSONNodes) + "0]")
	requireDecodeError(t, bomb, "aggregate nodes")
}

func TestStrictDecoderRejectsSixtyFourMiBByteBomb(t *testing.T) {
	bomb := bytes.Repeat([]byte{'0'}, maxSetBytes+1)
	requireDecodeError(t, bomb, "JSON byte length")
}
