package reviewcaseassessment

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const (
	maxCaseBytes        = 256 << 10
	maxPolicyBytes      = 8 << 10
	maxResultBytes      = 128 << 10
	reviewBindingDomain = "forgeos.governance.declared-review-case-binding.v1\x00"
)

type reviewBinding struct {
	PolicySHA256 string  `json:"policy_sha256"`
	Subject      Subject `json:"subject"`
}

// DeclaredReviewBindingSHA256 computes the mandatory Review binding from
// its declared case subject and exact detached policy digest. It does not
// authenticate inputs or make a declaration fresh in the observed world.
func DeclaredReviewBindingSHA256(subject Subject, policySHA256 string) (string, error) {
	if !validSubject(subject) || !validSHA(policySHA256) {
		return "", fmt.Errorf("review binding subject or declared policy digest is invalid")
	}
	raw, err := encode(reviewBinding{PolicySHA256: policySHA256, Subject: subject}, maxPolicyBytes)
	if err != nil {
		return "", err
	}
	return contentDigest(reviewBindingDomain, raw), nil
}

// CanonicalCaseJSON validates and encodes a detached case. It does not validate
// the exact external Policy preimage; Build validates that relation.
func CanonicalCaseJSON(value Case) ([]byte, error) {
	if err := validateCase(value); err != nil {
		return nil, err
	}
	return encode(value, maxCaseBytes)
}

// CanonicalPolicyJSON validates and encodes a detached policy declaration.
func CanonicalPolicyJSON(value Policy) ([]byte, error) {
	if err := validatePolicy(value); err != nil {
		return nil, err
	}
	return encode(value, maxPolicyBytes)
}

func decodeCase(raw []byte) (Case, error) {
	return decodeExact(raw, maxCaseBytes, CanonicalCaseJSON)
}

func decodePolicy(raw []byte) (Policy, error) {
	return decodeExact(raw, maxPolicyBytes, CanonicalPolicyJSON)
}

func decodeExact[T any](raw []byte, maximum int, canonical func(T) ([]byte, error)) (T, error) {
	var result, empty T
	if len(raw) == 0 || len(raw) > maximum || !utf8.Valid(raw) || raw[0] != '{' {
		return empty, fmt.Errorf("review declaration is outside its exact object bounds")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return empty, fmt.Errorf("review declaration does not have the exact supported shape")
	}
	encoded, err := canonical(result)
	if err != nil {
		return empty, err
	}
	// Fixed-field typed re-encoding rejects missing, duplicate, aliased, or
	// reordered keys as well as trailing values, alternate escaping and padding.
	if !bytes.Equal(raw, encoded) {
		return empty, fmt.Errorf("review declaration is not exact compact canonical JSON")
	}
	return result, nil
}

func encode(value any, maximum int) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("review canonical encoding failed")
	}
	if buffer.Len() <= 1 || buffer.Len() > maximum+1 {
		return nil, fmt.Errorf("review canonical encoding exceeds %d bytes", maximum)
	}
	return buffer.Bytes()[:buffer.Len()-1], nil
}

func contentDigest(domain string, raw []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(raw)
	return hex.EncodeToString(hash.Sum(nil))
}
