package reviewcaseassessment

import (
	"bytes"
	"fmt"
)

const assessmentDomain = "forgeos.governance.declared-review-finding-assessment.v1\x00"

type assessment struct {
	APIVersion               string           `json:"api_version"`
	AssessmentSHA256         string           `json:"assessment_sha256"`
	Authorization            string           `json:"authorization"`
	Canonicalization         string           `json:"canonicalization"`
	CaseSHA256               string           `json:"case_sha256"`
	DeclaredCoverage         []domainCoverage `json:"declared_coverage"`
	EvaluatedAtUnixMS        int64            `json:"evaluated_at_unix_ms"`
	FindingGateStatus        string           `json:"finding_gate_status"`
	Findings                 []findingResult  `json:"findings"`
	IndependenceVerification string           `json:"independence_verification"`
	PolicySHA256             string           `json:"policy_sha256"`
	PolicyTrust              string           `json:"policy_trust"`
	Reasons                  []string         `json:"reasons"`
	ReleaseReadiness         string           `json:"release_readiness"`
	RiskAcceptance           string           `json:"risk_acceptance"`
	Subject                  Subject          `json:"subject"`
}

// Build compares two exact detached caller inputs. The report is a scoped
// structural finding assessment, not an authorization, audit of all findings,
// proof of independence, or authenticated review decision.
func Build(caseJSON, policyJSON []byte) ([]byte, error) {
	value, err := decodeCase(caseJSON)
	if err != nil {
		return nil, fmt.Errorf("review case: %w", err)
	}
	policy, err := decodePolicy(policyJSON)
	if err != nil {
		return nil, fmt.Errorf("review finding policy: %w", err)
	}
	if policy.Subject != value.Subject || value.PolicySHA256 != contentDigest("", policyJSON) {
		return nil, fmt.Errorf("review policy does not bind the exact case subject and declared policy digest")
	}
	report, err := assessCase(value, policy, contentDigest("", caseJSON))
	if err != nil {
		return nil, err
	}
	payload, err := encode(report, maxResultBytes)
	if err != nil {
		return nil, err
	}
	report.AssessmentSHA256 = contentDigest(assessmentDomain, payload)
	return encode(report, maxResultBytes)
}

// Replay reconstructs the exact report. The comparison target cannot supply
// a finding, scope, policy, closure, waiver, or release decision.
func Replay(expected, caseJSON, policyJSON []byte) error {
	if len(expected) == 0 || len(expected) > maxResultBytes {
		return fmt.Errorf("review expectation is outside its byte bound")
	}
	reconstructed, err := Build(caseJSON, policyJSON)
	if err != nil {
		return err
	}
	if !bytes.Equal(reconstructed, expected) {
		return fmt.Errorf("review assessment is not the exact input reconstruction")
	}
	return nil
}

func assessCase(value Case, policy Policy, caseSHA string) (assessment, error) {
	rows, blocked, err := projectFindings(value, policy)
	if err != nil {
		return assessment{}, err
	}
	coverage, complete := projectCoverage(value, policy)
	out := assessment{
		APIVersion: assessmentAPI, Authorization: "none", Canonicalization: canonicalV1, CaseSHA256: caseSHA,
		DeclaredCoverage: coverage, EvaluatedAtUnixMS: value.EvaluatedAtUnixMS, Findings: rows,
		IndependenceVerification: "not_performed", PolicySHA256: value.PolicySHA256, PolicyTrust: "caller_declared_only",
		Reasons: []string{}, ReleaseReadiness: "not_evaluated", RiskAcceptance: "not_evaluated", Subject: value.Subject,
	}
	if blocked {
		out.Reasons = append(out.Reasons, "blocking_finding_unresolved")
	}
	if !complete {
		out.Reasons = append(out.Reasons, "required_declared_coverage_unresolved")
	}
	if hasNonApprovingReview(value.Reviews) {
		out.Reasons = append(out.Reasons, "submitted_review_not_approving")
	}
	switch {
	case blocked:
		out.FindingGateStatus = "blocked"
	case len(out.Reasons) != 0:
		out.FindingGateStatus = "unknown"
	default:
		out.FindingGateStatus = "no_blocking_finding_in_supplied_case"
	}
	return out, nil
}
