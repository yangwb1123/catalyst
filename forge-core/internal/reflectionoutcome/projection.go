package reflectionoutcome

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

const (
	inputDomain       = "forgeos.governance.declared-reflection-outcome-request.v1\x00"
	observationDomain = "forgeos.governance.declared-reflection-outcome-observation.v1\x00"
	assessmentDomain  = "forgeos.governance.declared-reflection-outcome-assessment.v1\x00"
)

type measurementScope struct {
	Aggregation string `json:"aggregation"`
	MetricID    string `json:"metric_id"`
	Unit        string `json:"unit"`
}

type assessment struct {
	APIVersion        string            `json:"api_version"`
	AsOfUnixMS        int64             `json:"as_of_unix_ms"`
	Authorization     string            `json:"authorization"`
	BaselineSHA256    *string           `json:"baseline_sha256"`
	Binding           Binding           `json:"binding"`
	Canonicalization  string            `json:"canonicalization"`
	CausalStatus      string            `json:"causal_status"`
	ComparisonMetric  *measurementScope `json:"comparison_metric"`
	ComparisonStatus  string            `json:"comparison_status"`
	CurrentSHA256     *string           `json:"current_sha256"`
	DeclaredDelta     *int64            `json:"declared_delta"`
	EvidenceStatus    string            `json:"evidence_status"`
	LearningPromotion bool              `json:"learning_promotion"`
	ObservationsDueMS int64             `json:"observations_due_unix_ms"`
	Reasons           []string          `json:"reasons"`
	ReportSHA256      string            `json:"report_sha256"`
	RequestSHA256     string            `json:"request_sha256"`
}

// CanonicalRequestJSON authors the exact closed declared input. It does not
// authenticate a release, clock, evidence source or observation.
func CanonicalRequestJSON(value Request) ([]byte, error) {
	if err := validateRequest(value); err != nil {
		return nil, err
	}
	wire, err := json.Marshal(value)
	if err != nil || len(wire) > maxRequest {
		return nil, fmt.Errorf("outcome request outside canonical bounds")
	}
	return wire, nil
}

func decodeExact(raw []byte) (Request, error) {
	var request Request
	if len(raw) == 0 || len(raw) > maxRequest || !utf8.Valid(raw) || json.Unmarshal(raw, &request) != nil {
		return Request{}, fmt.Errorf("outcome request is malformed or outside limits")
	}
	canonical, err := CanonicalRequestJSON(request)
	if err != nil {
		return Request{}, err
	}
	if !bytes.Equal(raw, canonical) {
		return Request{}, fmt.Errorf("outcome input must be exact closed canonical JSON")
	}
	return request, nil
}

// Build assembles declared descriptive comparison and independent limiting
// reasons. It generates no causal verdict, mutation, route, action or approval.
func Build(raw []byte) ([]byte, error) {
	in, err := decodeExact(raw)
	if err != nil {
		return nil, err
	}
	out := assessment{
		APIVersion: reportAPI, AsOfUnixMS: in.AsOfUnixMS, Authorization: "none", Binding: in.Binding,
		Canonicalization: Canonicalization, CausalStatus: "not_established", EvidenceStatus: "declared_provenance_not_verified",
		BaselineSHA256: observationIdentity(in.Baseline), CurrentSHA256: observationIdentity(in.Current),
		ObservationsDueMS: in.ReleasedAtUnixMS + in.Policy.MaximumObservationLagMS, RequestSHA256: domainSHA(inputDomain, raw),
	}
	out.Reasons = comparisonReasons(in, out.ObservationsDueMS)
	out.ComparisonStatus = "not_comparable"
	if len(out.Reasons) == 0 {
		delta := in.Current.Value - in.Baseline.Value
		out.ComparisonStatus, out.DeclaredDelta = "descriptive_change_only", &delta
		out.ComparisonMetric = &measurementScope{in.Current.Aggregation, in.Current.MetricID, in.Current.Unit}
	}
	return sealReport(out)
}

// Replay always derives output from exact input bytes.
func Replay(expected, raw []byte) error {
	if len(expected) == 0 || len(expected) > maxReport {
		return fmt.Errorf("expected outcome report is outside limits")
	}
	actual, err := Build(raw)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("outcome report differs from exact reconstruction")
	}
	return nil
}

func observationIdentity(obs *Observation) *string {
	if obs == nil {
		return nil
	}
	// Canonical bytes contain only validated ASCII identities and integers.
	raw, _ := json.Marshal(obs)
	value := domainSHA(observationDomain, raw)
	return &value
}

func sealReport(value assessment) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := json.Marshal(value)
	if err != nil || len(preimage) > maxReport-64 {
		return nil, fmt.Errorf("outcome assessment outside canonical bounds")
	}
	value.ReportSHA256 = domainSHA(assessmentDomain, preimage)
	return json.Marshal(value)
}

func domainSHA(domain string, raw []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}
