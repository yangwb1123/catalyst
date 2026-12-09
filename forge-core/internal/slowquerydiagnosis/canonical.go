package slowquerydiagnosis

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	policyDomain      = "forgeos.governance.slow-query-diagnosis-policy.v1\x00"
	observationDomain = "forgeos.governance.aggregate-query-latency-observation.v1\x00"
	bindingDomain     = "forgeos.governance.aggregate-query-latency-evidence-binding.v1\x00"
	evidenceDomain    = "forgeos.governance.aggregate-query-latency-evidence.v1\x00"
	reportDomain      = "forgeos.governance.slow-query-diagnosis.v1\x00"
)

// CanonicalPolicyJSON validates and serializes a policy's exact wire bytes.
func CanonicalPolicyJSON(policy Policy) ([]byte, error) {
	if err := validatePolicy(policy); err != nil {
		return nil, err
	}
	return json.Marshal(policy)
}

// CanonicalObservationJSON validates and serializes an exact observation.
func CanonicalObservationJSON(observation Observation) ([]byte, error) {
	if err := validateObservation(observation); err != nil {
		return nil, err
	}
	return json.Marshal(observation)
}

// PolicySHA256 returns the domain-separated identity of exact policy bytes.
func PolicySHA256(policy Policy) (string, error) {
	raw, err := CanonicalPolicyJSON(policy)
	if err != nil {
		return "", err
	}
	return digest(policyDomain, raw), nil
}

// EvidenceBindingSHA256 returns the exact lexical scope/window/recording-time
// binding, without validating or attesting underlying telemetry.
func EvidenceBindingSHA256(scope Scope, window Window, observedAtMS int64) (string, error) {
	if !validScope(scope) || !validWindow(window, observedAtMS) {
		return "", fmt.Errorf("latency evidence binding has invalid scope or window")
	}
	raw, err := json.Marshal(struct {
		ObservedAtMS int64  `json:"observed_at_ms"`
		Scope        Scope  `json:"scope"`
		Window       Window `json:"window"`
	}{observedAtMS, scope, window})
	if err != nil {
		return "", err
	}
	return digest(bindingDomain, raw), nil
}

// EvidenceSHA256 validates a detached aggregate and returns its lexical digest.
func EvidenceSHA256(evidence Evidence) (string, error) {
	if err := validateEvidence(evidence); err != nil {
		return "", err
	}
	raw, err := json.Marshal(evidence)
	if err != nil {
		return "", err
	}
	return digest(evidenceDomain, raw), nil
}

func decodeExact[T any](raw []byte, maxBytes int, name string, validate func(T) error) (T, error) {
	var value T
	if len(raw) == 0 || len(raw) > maxBytes {
		return value, fmt.Errorf("%s is outside its byte bound", name)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, fmt.Errorf("%s does not match the closed wire shape", name)
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(raw, canonical) {
		return value, fmt.Errorf("%s must use exact canonical bytes", name)
	}
	return value, validate(value)
}

func digest(domain string, raw []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}
