package slowquerydiagnosis

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const (
	decisionMissing      = "missing_aggregate_evidence"
	decisionExpired      = "declared_window_expired"
	decisionInsufficient = "insufficient_declared_samples"
	decisionWithinSLO    = "declared_p95_at_or_below_slo"
	decisionDiagnosis    = "diagnosis_plan_proposed"
)

type report struct {
	Aggregation         string     `json:"aggregation"`
	APIVersion          string     `json:"api_version"`
	AsOfMS              int64      `json:"as_of_ms"`
	Authorization       string     `json:"authorization"`
	Canonicalization    string     `json:"canonicalization"`
	ChangeStatus        string     `json:"change_status"`
	Decision            string     `json:"decision"`
	Diagnosis           *diagnosis `json:"diagnosis"`
	EvidenceSHA256      *string    `json:"evidence_sha256"`
	ExperimentStatus    string     `json:"experiment_status"`
	Freshness           string     `json:"freshness"`
	Metric              string     `json:"metric"`
	MinSampleCount      int64      `json:"min_sample_count"`
	ObservationSHA256   string     `json:"observation_sha256"`
	ObservedAtMS        int64      `json:"observed_at_ms"`
	P95MS               *int64     `json:"p95_ms"`
	PolicySHA256        string     `json:"policy_sha256"`
	ReportSHA256        string     `json:"report_sha256"`
	RuntimeVerification string     `json:"runtime_verification"`
	SampleCount         *int64     `json:"sample_count"`
	Scope               Scope      `json:"scope"`
	Sensitivity         string     `json:"sensitivity"`
	SLOMS               int64      `json:"slo_ms"`
	Unit                string     `json:"unit"`
	Window              Window     `json:"window"`
}

// Build validates exact policy and observation preimages and uses only the
// explicit comparison time. It returns no runnable or release decision.
func Build(policyJSON, observationJSON []byte, asOfMS int64) ([]byte, error) {
	policy, err := decodeExact(policyJSON, maxPolicyBytes, "latency policy", validatePolicy)
	if err != nil {
		return nil, err
	}
	observation, err := decodeExact(observationJSON, maxObservationBytes, "latency observation", validateObservation)
	if err != nil {
		return nil, err
	}
	policyHash := digest(policyDomain, policyJSON)
	if policy.Scope != observation.Scope || policyHash != observation.PolicySHA256 {
		return nil, fmt.Errorf("latency observation does not match the exact policy and selected scope")
	}
	if asOfMS < observation.ObservedAtMS || asOfMS > maxTimestampMS {
		return nil, fmt.Errorf("latency comparison time does not cover the declared observation")
	}
	value := project(policy, observation, digest(observationDomain, observationJSON), asOfMS)
	return sealReport(value)
}

// Replay reconstructs the exact expected report without consulting an ambient
// clock, source state, or supplied claims within expected.
func Replay(expected, policyJSON, observationJSON []byte, asOfMS int64) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("latency diagnosis expected report is outside its byte bound")
	}
	actual, err := Build(policyJSON, observationJSON, asOfMS)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("latency diagnosis is not the exact input reconstruction")
	}
	return nil
}

func project(policy Policy, observation Observation, observedSHA256 string, asOfMS int64) report {
	value := report{Aggregation: Aggregation, APIVersion: ReportAPIVersion, AsOfMS: asOfMS, Authorization: "none",
		Canonicalization: "forgeos.canonical-json/v1", ChangeStatus: "not_proposed", ExperimentStatus: "not_performed",
		RuntimeVerification: "not_performed", Freshness: "unknown_missing_evidence", Decision: decisionMissing,
		EvidenceSHA256: observation.EvidenceSHA256, Metric: Metric, MinSampleCount: policy.MinSampleCount,
		ObservationSHA256: observedSHA256, ObservedAtMS: observation.ObservedAtMS, PolicySHA256: observation.PolicySHA256,
		Scope: observation.Scope, Sensitivity: Sensitivity, SLOMS: policy.SLOMS, Unit: Unit, Window: observation.Window}
	if observation.Evidence == nil {
		return value
	}
	value.SampleCount = &observation.Evidence.SampleCount
	if asOfMS-observation.Window.EndMS >= policy.MaxAgeMS {
		value.Freshness, value.Decision = "outside_declared_window_age", decisionExpired
		return value
	}
	value.Freshness = "within_declared_window_age"
	if observation.Evidence.SampleCount < policy.MinSampleCount {
		value.Decision = decisionInsufficient
		return value
	}
	p95 := nearestRank95(*observation.Evidence)
	value.P95MS = &p95
	value.Decision = decisionWithinSLO
	if p95 > policy.SLOMS {
		value.Decision, value.Diagnosis = decisionDiagnosis, newDiagnosis(policy)
	}
	return value
}

func nearestRank95(evidence Evidence) int64 {
	rank := (95*evidence.SampleCount + 99) / 100
	var cumulative int64
	for _, bucket := range evidence.Buckets {
		cumulative += bucket.Count
		if cumulative >= rank {
			return bucket.LatencyMS
		}
	}
	// Validated aggregates always reach the rank. This path is unreachable from
	// the closed Build inputs.
	panic("validated latency histogram did not reach its sample rank")
}

func sealReport(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = digest(reportDomain, raw)
	return json.Marshal(value)
}
