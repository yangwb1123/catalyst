package minimalunsatisfiedcore

import (
	"bytes"
	"fmt"
)

type cellCoordinate struct {
	CandidateID  string `json:"candidate_id"`
	ConstraintID string `json:"constraint_id"`
}

type blockingWitness struct {
	CandidateID    string `json:"candidate_id"`
	ConstraintID   string `json:"constraint_id"`
	EvidenceSHA256 string `json:"evidence_sha256"`
}

type removalWitness struct {
	CandidateID                     string   `json:"candidate_id"`
	RemainingSatisfiedConstraintIDs []string `json:"remaining_satisfied_constraint_ids"`
	RemovedConstraintID             string   `json:"removed_constraint_id"`
}

type assessment struct {
	APIVersion            string            `json:"api_version"`
	Authorization         string            `json:"authorization"`
	BlockingWitnesses     []blockingWitness `json:"blocking_witnesses"`
	Canonicalization      string            `json:"canonicalization"`
	CoreConstraintIDs     []string          `json:"core_constraint_ids"`
	EvaluationStatus      string            `json:"evaluation_status"`
	EvidenceVerification  string            `json:"evidence_verification"`
	FeasibilityScope      string            `json:"feasibility_scope"`
	GlobalFeasibility     string            `json:"global_feasibility"`
	InputSHA256           string            `json:"input_sha256"`
	OverrideIssued        bool              `json:"override_issued"`
	RemovalWitnesses      []removalWitness  `json:"removal_witnesses"`
	ReportSHA256          string            `json:"report_sha256"`
	SatisfyingCandidateID *string           `json:"satisfying_candidate_id"`
	SubjectSHA256         string            `json:"subject_sha256"`
	UnknownCells          []cellCoordinate  `json:"unknown_cells"`
}

// Build reconstructs one fully bounded, declaration-only assessment. Unknown
// cells suppress the conflict and feasibility claims rather than substituting
// satisfaction, denial, authorization or a rule override.
func Build(requestJSON []byte) ([]byte, error) {
	request, subject, err := decodeExact(requestJSON)
	if err != nil {
		return nil, err
	}
	value := assessment{
		APIVersion: reportAPI, Authorization: "none",
		BlockingWitnesses: []blockingWitness{}, Canonicalization: Canonicalization,
		CoreConstraintIDs: []string{}, EvidenceVerification: "not_evaluated",
		FeasibilityScope: "supplied_closed_matrix_only", GlobalFeasibility: "unknown",
		InputSHA256: domainDigest(requestDomain, requestJSON), RemovalWitnesses: []removalWitness{},
		SubjectSHA256: subject, UnknownCells: []cellCoordinate{},
	}
	if err := evaluateMatrix(request, &value); err != nil {
		return nil, err
	}
	return sealAssessment(value)
}

// Replay re-derives the assessment from the exact original request. Expected
// bytes never influence subject binding, outcome or witness selection.
func Replay(expected, requestJSON []byte) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("minimal core expected assessment is outside its byte bound")
	}
	actual, err := Build(requestJSON)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("minimal core assessment differs from exact replay")
	}
	return nil
}

func sealAssessment(value assessment) ([]byte, error) {
	value.ReportSHA256 = ""
	raw, err := encodeBounded(value, maxReportBytes)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(reportDomain, raw)
	return encodeBounded(value, maxReportBytes)
}
