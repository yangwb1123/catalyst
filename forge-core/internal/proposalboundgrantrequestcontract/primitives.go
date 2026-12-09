package proposalboundgrantrequestcontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
)

var idempotencyPattern = regexp.MustCompile(`^[A-Za-z0-9._:@+\-]{16,128}$`)
var identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

func domainDigest(domain, raw []byte) string {
	digest := sha256.New()
	_, _ = digest.Write(domain)
	_, _ = digest.Write(raw)
	return hex.EncodeToString(digest.Sum(nil))
}

func lowerHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return false
		}
	}
	return true
}

func boundedText(value, label string, maximum int) error {
	if value == "" || len([]byte(value)) > maximum {
		return fmt.Errorf("%s must be non-empty text of at most %d bytes", label, maximum)
	}
	return validateString(value)
}

func canonicalEqual(left, right any) bool {
	leftRaw, leftErr := canonicalBytes(left, maxClosureBytes)
	rightRaw, rightErr := canonicalBytes(right, maxClosureBytes)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftRaw, rightRaw)
}

func rawFrom(value any, maximum int) (json.RawMessage, error) {
	raw, err := canonicalBytes(value, maximum)
	return append(json.RawMessage(nil), raw...), err
}

func untypedFrom(value any, maximum int) (any, error) {
	raw, err := canonicalBytes(value, maximum)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var result any
	if err := decoder.Decode(&result); err != nil {
		return nil, err
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	return normalizeNumbers(result)
}

func typedFrom[T any](value any, maximum int) (T, error) {
	var zero T
	raw, err := canonicalBytes(value, maximum)
	if err != nil {
		return zero, err
	}
	result, err := decodeExact[T](raw, maximum)
	if err != nil {
		return zero, err
	}
	return *result, nil
}

func decodeRawMap(raw json.RawMessage) (map[string]any, error) {
	canonical, err := canonicalizeEncodedJSON(raw, maxRequestBytes)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("raw value must be exact canonical JSON")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	value, err = normalizeNumbers(value)
	if err != nil {
		return nil, err
	}
	result, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("raw value must be an object")
	}
	return result, nil
}

func normalizeNumbers(value any) (any, error) {
	switch node := value.(type) {
	case json.Number:
		parsed, err := strconv.ParseInt(node.String(), 10, 64)
		if err != nil || strconv.FormatInt(parsed, 10) != node.String() {
			return nil, fmt.Errorf("number %q is not a canonical signed int64", node)
		}
		return parsed, nil
	case []any:
		for index, item := range node {
			parsed, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			node[index] = parsed
		}
	case map[string]any:
		for key, item := range node {
			parsed, err := normalizeNumbers(item)
			if err != nil {
				return nil, err
			}
			node[key] = parsed
		}
	}
	return value, nil
}

func exactKeys(value map[string]any, fields ...string) bool {
	if len(value) != len(fields) {
		return false
	}
	for _, field := range fields {
		if _, exists := value[field]; !exists {
			return false
		}
	}
	return true
}

func sortedUniqueStrings(values []string) bool {
	if !sort.StringsAreSorted(values) {
		return false
	}
	for index := 1; index < len(values); index++ {
		if values[index] == values[index-1] {
			return false
		}
	}
	return true
}
