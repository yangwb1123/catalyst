package grantrequestsetcontract

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

var (
	hashPattern = regexp.MustCompile(`\A[0-9a-f]{64}\z`)
	keyPattern  = regexp.MustCompile(`\A[A-Za-z0-9._:@+\-]{16,128}\z`)
)

func validateHash(value, label string) error {
	if !hashPattern.MatchString(value) {
		return fmt.Errorf("%s must be 64 lowercase hexadecimal characters", label)
	}
	return nil
}

func validateAttestations(value kd.DecisionAttestations) error {
	if value != (kd.DecisionAttestations{}) {
		return fmt.Errorf("all twenty-two attestations must remain false")
	}
	return nil
}

func canonicalEqual(left, right any) bool {
	a, errA := canonicalBytes(left, maxSetBytes)
	b, errB := canonicalBytes(right, maxSetBytes)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

func rawObject(raw json.RawMessage, label string) (map[string]any, error) {
	canonical, err := canonicalizeEncodedJSON(raw, maxActionBytes)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nil, fmt.Errorf("%s must be exact canonical JSON", label)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}
	if err := requireEOF(decoder); err != nil {
		return nil, err
	}
	normalized, err := normalizeNumbers(value)
	if err != nil {
		return nil, err
	}
	result, ok := normalized.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s root must be an object", label)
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

func sameTaskScope(left, right any) bool {
	return reflect.DeepEqual(left, right)
}
