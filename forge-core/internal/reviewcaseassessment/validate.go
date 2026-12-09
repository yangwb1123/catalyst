package reviewcaseassessment

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxDomains    = 32
	maxReviews    = 64
	maxChecks     = 32
	maxFindings   = 256
	maxRefs       = 32
	maxTextBytes  = 1024
	maxWireMillis = 1<<53 - 1
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
var shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validatePolicy(policy Policy) error {
	if policy.APIVersion != PolicyAPI || !validSubject(policy.Subject) {
		return fmt.Errorf("review policy version or binding subject is invalid")
	}
	if len(policy.RequiredDomains) == 0 || len(policy.RequiredDomains) > maxDomains {
		return fmt.Errorf("review policy must declare 1..%d required domains", maxDomains)
	}
	for i, rule := range policy.RequiredDomains {
		if !validID(rule.Domain) || !validID(rule.ReviewerRole) ||
			(i > 0 && policy.RequiredDomains[i-1].Domain >= rule.Domain) {
			return fmt.Errorf("review required domains must be canonical, unique, ordered and role-bound")
		}
	}
	return nil
}

func validateCase(value Case) error {
	if value.APIVersion != CaseAPI || !validSubject(value.Subject) || !validSHA(value.PolicySHA256) ||
		!validMillis(value.EvaluatedAtUnixMS) {
		return fmt.Errorf("review case version, binding subject, policy or evaluation time is invalid")
	}
	if !validRefs(value.ImplementerIDs, 1) || value.Reviews == nil || len(value.Reviews) > maxReviews ||
		value.Closures == nil || len(value.Closures) > maxFindings || value.Waivers == nil || len(value.Waivers) > maxFindings {
		return fmt.Errorf("review case collections are outside their exact shape or bounds")
	}
	binding, err := DeclaredReviewBindingSHA256(value.Subject, value.PolicySHA256)
	if err != nil {
		return err
	}
	if err := validateReviews(value.Reviews, binding); err != nil {
		return err
	}
	return validateDispositions(value.Closures, value.Waivers)
}

func validSubject(value Subject) bool {
	return validID(value.CaseID) && validID(value.ChangeID) && validID(value.SourceRevision) &&
		validSHA(value.ArtifactSHA256) && validSHA(value.ContextSHA256) && validSHA(value.SourceSHA256)
}

func validID(value string) bool { return len(value) <= 160 && idPattern.MatchString(value) }

func validSHA(value string) bool { return len(value) == 64 && shaPattern.MatchString(value) }

func validMillis(value int64) bool { return value >= 0 && value <= maxWireMillis }

func validRefs(values []string, minimum int) bool {
	if values == nil || len(values) < minimum || len(values) > maxRefs {
		return false
	}
	for i, value := range values {
		if !validID(value) || (i > 0 && values[i-1] >= value) {
			return false
		}
	}
	return true
}

func validText(values ...string) bool {
	for _, value := range values {
		if value == "" || len(value) > maxTextBytes || !utf8.ValidString(value) || strings.TrimSpace(value) != value {
			return false
		}
		if strings.ContainsFunc(value, func(ch rune) bool {
			return unicode.IsControl(ch) || unicode.In(ch, unicode.Cf, unicode.Zl, unicode.Zp)
		}) {
			return false
		}
	}
	return true
}
