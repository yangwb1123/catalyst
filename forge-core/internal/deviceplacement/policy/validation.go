package policy

import (
	"bytes"
	"encoding/json"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func validDeviceID(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for index, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			index > 0 && (char == '.' || char == '_' || char == ':' || char == '-')) {
			return false
		}
	}
	return true
}

func rejectDuplicateFields(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := scanValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func validZone(value string) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._-", char)) {
			return false
		}
	}
	return true
}

func scanValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	if depth > maxJSONDepth {
		return placementerror.ErrInvalidRequest
	}
	if delimiter == '{' {
		return scanObject(decoder, depth)
	}
	if delimiter == '[' {
		return scanArray(decoder, depth)
	}
	return placementerror.ErrInvalidRequest
}

func validUniqueTokens(values []string, maximum int, valid func(string) bool) bool {
	if len(values) > maximum {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !valid(value) {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func rejectNullValues(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := scanNonNullValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func validTrustZone(value string) bool {
	switch value {
	case "untrusted", "low", "standard", "high", "restricted":
		return true
	default:
		return false
	}
}

func scanNonNullValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return placementerror.ErrInvalidRequest
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	if depth > maxJSONDepth {
		return placementerror.ErrInvalidRequest
	}
	switch delimiter {
	case '{':
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return placementerror.ErrInvalidRequest
			}
			if err := scanNonNullValue(decoder, depth+1); err != nil {
				return err
			}
		}
		return consumeClosingDelimiter(decoder, '}')
	case '[':
		for decoder.More() {
			if err := scanNonNullValue(decoder, depth+1); err != nil {
				return err
			}
		}
		return consumeClosingDelimiter(decoder, ']')
	default:
		return placementerror.ErrInvalidRequest
	}
}

func validSandboxLevel(value string) bool {
	switch value {
	case "process", "container", "microvm":
		return true
	default:
		return false
	}
}

func scanObject(decoder *json.Decoder, depth int) error {
	seen := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		key, valid := token.(string)
		if err != nil || !valid {
			return placementerror.ErrInvalidRequest
		}
		if _, exists := seen[key]; exists {
			return placementerror.ErrInvalidRequest
		}
		seen[key] = struct{}{}
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, '}')
}

func scanArray(decoder *json.Decoder, depth int) error {
	for decoder.More() {
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, ']')
}

func consumeClosingDelimiter(decoder *json.Decoder, expected json.Delim) error {
	token, err := decoder.Token()
	if err != nil || token != expected {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func validSessionIdentifier(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for index, char := range value {
		if index == 0 {
			if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
				return false
			}
			continue
		}
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._:+/-", char)) {
			return false
		}
	}
	return true
}
