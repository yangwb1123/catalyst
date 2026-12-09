package reviewcaseassessment

import "fmt"

func validateReviews(reviews []Review, binding string) error {
	seen := make(map[string]struct{})
	for i, review := range reviews {
		if review.BindingSHA256 != binding {
			return fmt.Errorf("review entry does not bind the exact case subject and policy")
		}
		if !validID(review.ReviewID) || !validID(review.Domain) || !validID(review.ReviewerID) ||
			!validID(review.ReviewerRole) || !validID(review.Model) || !validVerdict(review.Verdict) ||
			(i > 0 && reviews[i-1].ReviewID >= review.ReviewID) {
			return fmt.Errorf("review entries must have exact ordered IDs, domain, role, model and verdict")
		}
		if err := validateChecks(review.Checks); err != nil {
			return err
		}
		if err := validateFindings(review.Findings, seen); err != nil {
			return err
		}
	}
	return nil
}

func validVerdict(value string) bool {
	switch value {
	case "APPROVE", "CHANGES_REQUESTED", "BLOCKED", "ABSTAIN":
		return true
	default:
		return false
	}
}

func validateChecks(checks []Check) error {
	if checks == nil || len(checks) > maxChecks {
		return fmt.Errorf("declared review checks are outside their exact shape or bounds")
	}
	for i, check := range checks {
		minimum := 0
		if check.Kind == "executed" {
			minimum = 1
		}
		if (check.Kind != "executed" && check.Kind != "inferred") ||
			!validID(check.CheckID) || !validRefs(check.EvidenceRefs, minimum) ||
			(i > 0 && checks[i-1].CheckID >= check.CheckID) {
			return fmt.Errorf("declared review checks must be ordered, evidence-bound and typed")
		}
	}
	return nil
}

func validateFindings(findings []Finding, seen map[string]struct{}) error {
	if findings == nil || len(seen)+len(findings) > maxFindings {
		return fmt.Errorf("review findings are outside their exact shape or bounds")
	}
	for i, finding := range findings {
		if !validID(finding.FindingID) || (i > 0 && findings[i-1].FindingID >= finding.FindingID) {
			return fmt.Errorf("review finding IDs must be unique and ordered per review")
		}
		if _, exists := seen[finding.FindingID]; exists {
			return fmt.Errorf("review finding IDs must be unique across the case")
		}
		if !validFinding(finding) {
			return fmt.Errorf("review finding has invalid severity, risk, evidence or declarations")
		}
		seen[finding.FindingID] = struct{}{}
	}
	return nil
}

func validFinding(value Finding) bool {
	switch value.FindingSeverity {
	case "BLOCKER", "MAJOR", "MINOR", "INFO":
	default:
		return false
	}
	switch value.DomainRisk {
	case "CRITICAL", "HIGH", "MEDIUM", "LOW", "NA":
	default:
		return false
	}
	minimum := 0
	if value.Premise == "observed" {
		minimum = 1
	}
	return (value.Premise == "observed" || value.Premise == "inferred") &&
		validID(value.OwnerID) && validRefs(value.EvidenceRefs, minimum) &&
		validText(value.Title, value.Location, value.FailureScenario, value.Likelihood, value.Fix, value.Test)
}
