package reviewcaseassessment

import "fmt"

const findingDomain = "forgeos.governance.declared-review-finding.v1\x00"

type findingIdentity struct {
	Domain       string  `json:"domain"`
	Finding      Finding `json:"finding"`
	PolicySHA256 string  `json:"policy_sha256"`
	ReviewID     string  `json:"review_id"`
	ReviewerID   string  `json:"reviewer_id"`
	ReviewerRole string  `json:"reviewer_role"`
	Subject      Subject `json:"subject"`
}

type findingResult struct {
	Blocking        bool     `json:"blocking"`
	BlockingReasons []string `json:"blocking_reasons"`
	ClosureStatus   string   `json:"closure_status"`
	Domain          string   `json:"domain"`
	DomainRisk      string   `json:"domain_risk"`
	FindingID       string   `json:"finding_id"`
	FindingSeverity string   `json:"finding_severity"`
	FindingSHA256   string   `json:"finding_sha256"`
	ReviewID        string   `json:"review_id"`
	WaiverStatus    string   `json:"waiver_status"`
}

func projectFindings(value Case, policy Policy) ([]findingResult, bool, error) {
	dispositions := indexDispositions(value)
	required := make(map[string]bool, len(policy.RequiredDomains))
	for _, rule := range policy.RequiredDomains {
		required[rule.Domain] = true
	}
	rows := make([]findingResult, 0)
	blocked := false
	for _, review := range value.Reviews {
		for _, finding := range review.Findings {
			row, err := projectFinding(value, review, finding, required[review.Domain], dispositions)
			if err != nil {
				return nil, false, err
			}
			blocked = blocked || row.Blocking
			rows = append(rows, row)
		}
	}
	if len(dispositions.closures)+len(dispositions.waivers) != 0 {
		return nil, false, fmt.Errorf("closure or waiver declaration does not resolve to a finding in this case")
	}
	return rows, blocked, nil
}

func projectFinding(value Case, review Review, finding Finding, required bool, index dispositionIndex) (findingResult, error) {
	raw, err := encode(findingIdentity{
		Domain: review.Domain, Finding: finding, PolicySHA256: value.PolicySHA256, ReviewID: review.ReviewID,
		ReviewerID: review.ReviewerID, ReviewerRole: review.ReviewerRole, Subject: value.Subject,
	}, maxCaseBytes)
	if err != nil {
		return findingResult{}, err
	}
	digest := contentDigest(findingDomain, raw)
	row := findingResult{
		BlockingReasons: []string{}, ClosureStatus: "not_supplied", Domain: review.Domain, DomainRisk: finding.DomainRisk,
		FindingID: finding.FindingID, FindingSeverity: finding.FindingSeverity, FindingSHA256: digest,
		ReviewID: review.ReviewID, WaiverStatus: "not_supplied",
	}
	if finding.FindingSeverity == "BLOCKER" {
		row.BlockingReasons = append(row.BlockingReasons, "finding_severity_blocker")
	}
	if required && (finding.DomainRisk == "HIGH" || finding.DomainRisk == "CRITICAL") {
		row.BlockingReasons = append(row.BlockingReasons, "required_domain_critical_or_high_risk")
	}
	row.Blocking = len(row.BlockingReasons) != 0
	applyDeclaredDisposition(&row, value, review.ReviewerID, index)
	return row, nil
}
