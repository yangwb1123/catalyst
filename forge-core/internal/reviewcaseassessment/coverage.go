package reviewcaseassessment

import "slices"

type domainCoverage struct {
	Domain                 string `json:"domain"`
	MatchingReviewCount    int    `json:"matching_review_count"`
	QualifiedDeclaredCount int    `json:"qualified_declared_count"`
	RequiredReviewerRole   string `json:"required_reviewer_role"`
	Status                 string `json:"status"`
}

func projectCoverage(value Case, policy Policy) ([]domainCoverage, bool) {
	rows := make([]domainCoverage, 0, len(policy.RequiredDomains))
	complete := true
	for _, requirement := range policy.RequiredDomains {
		row := projectDomainCoverage(value, requirement)
		rows = append(rows, row)
		complete = complete && row.Status == "declared_coverage_present"
	}
	return rows, complete
}

func projectDomainCoverage(value Case, rule DomainRequirement) domainCoverage {
	row := domainCoverage{Domain: rule.Domain, RequiredReviewerRole: rule.ReviewerRole, Status: "missing"}
	seen := make(map[string]bool)
	for _, review := range value.Reviews {
		if review.Domain != rule.Domain {
			continue
		}
		row.MatchingReviewCount++
		if review.ReviewerRole != rule.ReviewerRole || !review.FreshContext || len(review.Checks) == 0 ||
			slices.Contains(value.ImplementerIDs, review.ReviewerID) || seen[review.ReviewerID] || review.Verdict != "APPROVE" {
			continue
		}
		seen[review.ReviewerID] = true
		row.QualifiedDeclaredCount++
	}
	if row.MatchingReviewCount != 0 {
		row.Status = "incomplete_or_ambiguous"
	}
	if row.QualifiedDeclaredCount != 0 && row.MatchingReviewCount == row.QualifiedDeclaredCount {
		row.Status = "declared_coverage_present"
	}
	return row
}

func hasNonApprovingReview(reviews []Review) bool {
	for _, review := range reviews {
		if review.Verdict != "APPROVE" {
			return true
		}
	}
	return false
}
