package softwarehealthsnapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const maxInputBytes = 32 << 10
const maxSnapshotBytes = 64 << 10

// CanonicalPolicyJSON validates and encodes a complete detached declaration.
func CanonicalPolicyJSON(value Policy) ([]byte, error) {
	if err := validatePolicy(value); err != nil {
		return nil, err
	}
	return encodeBounded(value, maxInputBytes)
}

// CanonicalEvidenceJSON validates the exact packet shape and row subject
// consistency, without proving there is a real evidence artifact.
func CanonicalEvidenceJSON(value Evidence) ([]byte, error) {
	if err := validateEvidence(value); err != nil {
		return nil, err
	}
	return encodeBounded(value, maxInputBytes)
}

// SubjectSHA256 binds an individual declaration to its project, service,
// environment, policy, revision and measurement window.
func SubjectSHA256(value Subject) (string, error) {
	if err := validateSubject(value); err != nil {
		return "", err
	}
	raw, err := encodeBounded(value, maxInputBytes)
	if err != nil {
		return "", err
	}
	return digest("forgeos.governance.software-health-subject.v1\x00", raw), nil
}

func exactInput[T any](raw []byte, canonical func(T) ([]byte, error)) (T, error) {
	var candidate T
	if len(raw) < 1 || len(raw) > maxInputBytes || !utf8.Valid(raw) {
		return candidate, fmt.Errorf("software health input is outside its byte/UTF-8 profile")
	}
	if err := json.Unmarshal(raw, &candidate); err != nil {
		return candidate, fmt.Errorf("software health input has an invalid JSON shape")
	}
	encoded, err := canonical(candidate)
	if err != nil {
		return candidate, err
	}
	if !bytes.Equal(raw, encoded) {
		return candidate, fmt.Errorf("software health input is not exact canonical JSON")
	}
	return candidate, nil
}

func encodeBounded(value any, limit int) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil || len(encoded) > limit {
		return nil, fmt.Errorf("software health output exceeds encoding profile")
	}
	return encoded, nil
}

func digest(domain string, raw []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}
