package minimalunsatisfiedcore

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// CanonicalRequestJSON validates and encodes an exact detached declaration.
// It never fills missing fields or reorders caller-owned objects.
func CanonicalRequestJSON(value Request) ([]byte, error) {
	if _, err := validateRequest(value); err != nil {
		return nil, err
	}
	return encodeBounded(value, maxRequestBytes)
}

// SubjectSHA256 binds the complete ordered candidate/constraint identities
// and project/change/task/source/context/policy/artifact/world declaration.
func SubjectSHA256(binding Binding, candidates []Candidate, constraints []Constraint) (string, error) {
	if err := validateSubject(binding, candidates, constraints); err != nil {
		return "", err
	}
	raw, err := encodeBounded(struct {
		Binding     Binding      `json:"binding"`
		Candidates  []Candidate  `json:"candidates"`
		Constraints []Constraint `json:"constraints"`
	}{binding, candidates, constraints}, maxRequestBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(subjectDomain, raw), nil
}

// EvaluationBindingSHA256 binds one canonical evaluation row to the exact
// subject and its candidate ID. It is not a signature over the author or cells.
func EvaluationBindingSHA256(subjectSHA, candidateID string) (string, error) {
	if !validDigest(subjectSHA) || !validID(candidateID) {
		return "", fmt.Errorf("minimal core evaluation binding identifiers are invalid")
	}
	raw, err := encodeBounded(struct {
		CandidateID   string `json:"candidate_id"`
		SubjectSHA256 string `json:"subject_sha256"`
	}{candidateID, subjectSHA}, maxRequestBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(evaluationDomain, raw), nil
}

func decodeExact(raw []byte) (Request, string, error) {
	var value Request
	if len(raw) == 0 || len(raw) > maxRequestBytes || !utf8.Valid(raw) {
		return value, "", fmt.Errorf("minimal core input is outside its byte or UTF-8 bounds")
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return Request{}, "", fmt.Errorf("minimal core input has an invalid JSON shape")
	}
	subject, err := validateRequest(value)
	if err != nil {
		return Request{}, "", err
	}
	canonical, err := encodeBounded(value, maxRequestBytes)
	if err != nil || !bytes.Equal(raw, canonical) {
		return Request{}, "", fmt.Errorf("minimal core input is not exact canonical JSON")
	}
	return value, subject, nil
}

func encodeBounded(value any, maximum int) ([]byte, error) {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > maximum {
		return nil, fmt.Errorf("minimal core encoding is invalid or exceeds its byte bound")
	}
	return raw, nil
}

func domainDigest(domain string, raw []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(raw)
	return hex.EncodeToString(hash.Sum(nil))
}
