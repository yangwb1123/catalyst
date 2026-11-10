package localrunner

import (
	"bytes"
	"encoding/json"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
)

// Existing fixture builders retained locally after the capability split.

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
