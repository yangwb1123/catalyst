package adrdecisionheadauthority

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"

	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
)

// The owning service bounds its canonical signed state to 80 MiB before
// authentication. Apply the same ceiling again to its detached copy.
const maxDecisionState = 80 * 1024 * 1024

var (
	codeInputRejected = errors.New("INPUT_REJECTED")
	codeTimeRejected  = errors.New("TIME_REJECTED")
	codeStateRejected = errors.New("STATE_REJECTED")
)

type decisionSnapshot struct {
	state, ledger, view map[string]any
}

// This is private and takes only the sealed result of the owning replay API,
// never bytes from a caller, an on-disk path or a historical ResultJSON event.
func observedDecisionSnapshot(stored *lifecycle.StoredTransition) (*decisionSnapshot, error) {
	if stored == nil || stored.Disposition() != "exact_replay" {
		return nil, coded(codeStateRejected, errors.New("exact authenticated replay result absent"))
	}
	state, err := decodeObject(stored.StateJSON(), maxDecisionState)
	if err != nil {
		return nil, coded(codeStateRejected, err)
	}
	ledger, err := objectField(state, "ledger")
	if err != nil {
		return nil, coded(codeStateRejected, err)
	}
	view, err := objectField(state, "materialized_view")
	if err != nil {
		return nil, coded(codeStateRejected, err)
	}
	return &decisionSnapshot{state: state, ledger: ledger, view: view}, nil
}

// The owning service has already checked canonical bytes, signatures, the
// full state schema and the identity of this image under the replay lock.
// Decode only private data for selection, preserving integral identity.
func decodeObject(raw []byte, limit int) (map[string]any, error) {
	if len(raw) == 0 || len(raw) > limit || !utf8.Valid(raw) {
		return nil, errors.New("replay image is not bounded UTF-8")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var node map[string]any
	if err := decoder.Decode(&node); err != nil || node == nil {
		return nil, errors.New("replay image object invalid")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("replay image has trailing content")
	}
	return node, nil
}

func objectValue(value any, label string) (map[string]any, error) {
	node, ok := value.(map[string]any)
	if !ok || node == nil {
		return nil, fmt.Errorf("%s must be an object", label)
	}
	return node, nil
}

func objectField(node map[string]any, key string) (map[string]any, error) {
	return objectValue(node[key], key)
}

func arrayField(node map[string]any, key string) ([]any, error) {
	values, ok := node[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%s must be an array", key)
	}
	return values, nil
}

func stringField(node map[string]any, key string) (string, error) {
	value, ok := node[key].(string)
	if !ok || value == "" {
		return "", fmt.Errorf("%s must be a nonempty string", key)
	}
	return value, nil
}

func intField(node map[string]any, key string) (int64, error) {
	number, ok := node[key].(json.Number)
	if ok {
		if value, err := number.Int64(); err == nil {
			return value, nil
		}
	}
	return 0, fmt.Errorf("%s must be an integer", key)
}

func sha256Bytes(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func constantTimeEqual(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

type projectionError struct{ code, detail error }

func (e projectionError) Error() string   { return "Accepted decision projection: " + e.code.Error() }
func (e projectionError) Unwrap() []error { return []error{e.code, e.detail} }
func coded(code, detail error) error      { return projectionError{code: code, detail: detail} }
