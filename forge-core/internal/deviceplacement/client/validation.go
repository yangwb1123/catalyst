package client

import (
	"bytes"
	"encoding/json"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func hasFields(object map[string]json.RawMessage, names ...string) bool {
	for _, name := range names {
		if _, exists := object[name]; !exists {
			return false
		}
	}
	return true
}

func objectField(object map[string]json.RawMessage, name string) (map[string]json.RawMessage, bool) {
	var value map[string]json.RawMessage
	err := json.Unmarshal(object[name], &value)
	return value, err == nil && value != nil
}

func arrayField(object map[string]json.RawMessage, name string) ([]json.RawMessage, bool) {
	var value []json.RawMessage
	err := json.Unmarshal(object[name], &value)
	return value, err == nil && value != nil
}

func validToken(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._:+/-", char)) {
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

func ownerFromSnapshot(value inventorysnapshot.SnapshotOwner) placementowner.Owner {
	return placementowner.Owner{Issuer: value.Issuer, Subject: value.Subject, TenantID: value.TenantID}
}

func addSafeGPUBytes(total, available uint64) (uint64, bool) {
	max := uint64(maxSafeIntegerMS)
	if available > max || total > max-available {
		return 0, false
	}
	return total + available, true
}
