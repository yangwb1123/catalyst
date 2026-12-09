package planningownergraphsnapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"unicode"
	"unicode/utf8"
)

type setPreimage[T any] struct {
	ItemCount int64 `json:"item_count"`
	Items     []T   `json:"items"`
}

func canonicalJSON(value any, maximum int) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode canonical JSON: %w", err)
	}
	encoded := buffer.Bytes()
	if len(encoded) == 0 || encoded[len(encoded)-1] != '\n' {
		return nil, fmt.Errorf("canonical JSON encoder did not terminate predictably")
	}
	encoded = encoded[:len(encoded)-1]
	if len(encoded) == 0 || len(encoded) > maximum {
		return nil, fmt.Errorf("canonical JSON exceeds %d bytes", maximum)
	}
	return append([]byte(nil), encoded...), nil
}

func domainDigest(domain string, encoded []byte) string {
	hasher := sha256.New()
	_, _ = hasher.Write([]byte(domain))
	_, _ = hasher.Write([]byte{0})
	_, _ = hasher.Write(encoded)
	return hex.EncodeToString(hasher.Sum(nil))
}

func digestValue(domain string, value any) (string, error) {
	return digestValueWithin(domain, value, maxSnapshotBytes)
}

func digestValueWithin(domain string, value any, maximum int) (string, error) {
	encoded, err := canonicalJSON(value, maximum)
	if err != nil {
		return "", err
	}
	return domainDigest(domain, encoded), nil
}

func setDigest[T any](domain string, values []T) (string, error) {
	return digestValue(domain, setPreimage[T]{ItemCount: int64(len(values)), Items: values})
}

type jsonShapeState struct {
	aggregateLocators int
}

func validateJSONShape(raw []byte, maximum int) error {
	if len(raw) == 0 || len(raw) > maximum || !utf8.Valid(raw) {
		return fmt.Errorf("JSON is empty, oversized, or invalid UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	state := &jsonShapeState{}
	if err := consumeJSONValue(decoder, nil, 1, state); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("JSON has trailing data")
	}
	return nil
}

func consumeJSONValue(
	decoder *json.Decoder, path []string, depth int, state *jsonShapeState,
) error {
	if depth > 16 {
		return fmt.Errorf("JSON depth exceeds 16")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if delimiter, ok := token.(json.Delim); ok {
		switch delimiter {
		case '{':
			return consumeJSONObject(decoder, path, depth, state)
		case '[':
			return consumeJSONArray(decoder, path, depth, state)
		default:
			return fmt.Errorf("unexpected JSON closing delimiter")
		}
	}
	return validateJSONScalar(token, path)
}

func consumeJSONObject(
	decoder *json.Decoder, path []string, depth int, state *jsonShapeState,
) error {
	seen := map[string]struct{}{}
	for count := 0; decoder.More(); count++ {
		keyToken, err := decoder.Token()
		key, ok := keyToken.(string)
		if err != nil || !ok || count >= 64 || !validJSONKey(key) {
			return fmt.Errorf("invalid or excessive JSON object member")
		}
		if _, duplicate := seen[key]; duplicate {
			return fmt.Errorf("duplicate JSON object key %q", key)
		}
		seen[key] = struct{}{}
		if err := consumeJSONValue(decoder, appendPath(path, key), depth+1, state); err != nil {
			return err
		}
	}
	return requireDelimiter(decoder, '}')
}

func consumeJSONArray(
	decoder *json.Decoder, path []string, depth int, state *jsonShapeState,
) error {
	limit := arrayLimit(path)
	for count := 0; decoder.More(); count++ {
		if count >= limit {
			return fmt.Errorf("JSON array exceeds %d items", limit)
		}
		if isSourceLocatorPath(path) {
			state.aggregateLocators++
			if state.aggregateLocators > maxAggregateLocators {
				return fmt.Errorf("aggregate source locators exceed %d", maxAggregateLocators)
			}
		}
		if err := consumeJSONValue(decoder, path, depth+1, state); err != nil {
			return err
		}
	}
	return requireDelimiter(decoder, ']')
}

func validateJSONScalar(value any, path []string) error {
	switch typed := value.(type) {
	case nil, bool:
		return nil
	case string:
		if !validJSONString(typed, lastPath(path)) {
			return fmt.Errorf("JSON string violates bounded text profile")
		}
		return nil
	case json.Number:
		parsed, err := strconv.ParseInt(string(typed), 10, 64)
		if err != nil || strconv.FormatInt(parsed, 10) != string(typed) {
			return fmt.Errorf("JSON number is not a canonical signed int64")
		}
		return nil
	default:
		return fmt.Errorf("unsupported JSON scalar")
	}
}

func validJSONString(value, field string) bool {
	maximum := 1_024
	if field == "ownership_projection_base64url" {
		maximum = maxOwnershipBase64Bytes
	} else if field == "project_source_snapshot_production_base64url" {
		maximum = maxProjectBase64Bytes
	}
	if len(value) > maximum || containsForbiddenText(value) {
		return false
	}
	if field != "ownership_projection_base64url" &&
		field != "project_source_snapshot_production_base64url" {
		return true
	}
	if value == "" {
		return false
	}
	for _, character := range []byte(value) {
		letter := character >= 'A' && character <= 'Z' || character >= 'a' && character <= 'z'
		digit := character >= '0' && character <= '9'
		if !letter && !digit && character != '-' && character != '_' {
			return false
		}
	}
	return true
}

func containsForbiddenText(value string) bool {
	for _, character := range value {
		if unicode.Is(unicode.Cc, character) || forbiddenDirectional(character) {
			return true
		}
	}
	return false
}

func forbiddenDirectional(value rune) bool {
	return value == '\u061c' || value == '\u200e' || value == '\u200f' ||
		value >= '\u202a' && value <= '\u202e' || value >= '\u2066' && value <= '\u2069'
}

func validJSONKey(value string) bool {
	if value == "" || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, character := range []byte(value) {
		if character != '_' && (character < 'a' || character > 'z') &&
			(character < '0' || character > '9') {
			return false
		}
	}
	return true
}

func arrayLimit(path []string) int {
	if pathEquals(path, "snapshot", "nodes") {
		return maxNodes
	}
	if pathEquals(path, "snapshot", "edges") {
		return maxEdges
	}
	if len(path) == 0 {
		return maxCapabilities
	}
	switch lastPath(path) {
	case "adr_0062_node_crosswalk", "claim_record_ids", "evidence_record_ids",
		"owner_node_ids", "unresolved_edges", "unresolved_nodes":
		return 0
	case "category_axes", "extractor_sha256s":
		return 1
	case "extractors":
		return 1
	case "input_source_ids", "source_ids", "source_locators", "sources":
		return 2
	case "qualified_name_components":
		return 1
	case "reason_codes":
		return 16
	case "surfaces":
		return 11
	default:
		return maxCapabilities
	}
}

func isSourceLocatorPath(path []string) bool {
	return len(path) == 3 && path[0] == "snapshot" &&
		(path[1] == "nodes" || path[1] == "edges") && path[2] == "source_locators"
}

func appendPath(path []string, value string) []string {
	result := make([]string, len(path)+1)
	copy(result, path)
	result[len(path)] = value
	return result
}

func lastPath(path []string) string {
	if len(path) == 0 {
		return ""
	}
	return path[len(path)-1]
}

func pathEquals(path []string, values ...string) bool {
	if len(path) != len(values) {
		return false
	}
	for index := range path {
		if path[index] != values[index] {
			return false
		}
	}
	return true
}

func requireDelimiter(decoder *json.Decoder, expected json.Delim) error {
	token, err := decoder.Token()
	if err != nil || token != expected {
		return fmt.Errorf("JSON delimiter is malformed")
	}
	return nil
}
