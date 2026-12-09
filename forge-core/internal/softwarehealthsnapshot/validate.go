package softwarehealthsnapshot

import (
	"fmt"
	"regexp"
	"slices"
)

const maxBlockers = 64
const maxWindowDuration = 366 * 24 * 60 * 60 * 1000

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
var hashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validatePolicy(value Policy) error {
	if value.APIVersion != PolicyAPI || !validID(value.ProfileID) || len(value.Dimensions) != len(dimensions) {
		return fmt.Errorf("software health policy must declare its exact eight-dimension profile")
	}
	weights := int64(0)
	for i, policy := range value.Dimensions {
		if policy.Dimension != dimensions[i] || !validID(policy.MetricID) || !validScore(policy.Weight) || !validScore(policy.PassScore) {
			return fmt.Errorf("software health policy has an invalid or unordered dimension rule")
		}
		weights += policy.Weight
	}
	if weights != 100 {
		return fmt.Errorf("software health declared weights must sum to 100")
	}
	return nil
}

func validateSubject(subject Subject) error {
	scope, window := subject.Scope, subject.Window
	if !validID(scope.ProjectID) || !validID(scope.ServiceID) || !validEnvironment(scope.Environment) ||
		!validHash(subject.RevisionSHA256) || !validHash(subject.PolicySHA256) {
		return fmt.Errorf("software health subject has invalid scope or digest")
	}
	if window.StartUnixMS < 0 || window.EndUnixMS <= window.StartUnixMS || windowDuration(window) > maxWindowDuration {
		return fmt.Errorf("software health subject has an invalid observation window")
	}
	return nil
}

func validEnvironment(name string) bool {
	return name == "development" || name == "test" || name == "staging" || name == "production"
}

func validateEvidence(value Evidence) error {
	if value.APIVersion != EvidenceAPI || len(value.Metrics) != len(dimensions) ||
		value.Blockers == nil || len(value.Blockers) > maxBlockers {
		return fmt.Errorf("software health evidence must declare eight metric rows and a bounded blocker array")
	}
	subject, err := SubjectSHA256(value.Subject)
	if err != nil {
		return err
	}
	if value.AsOfUnixMS < value.Subject.Window.EndUnixMS {
		return fmt.Errorf("software health evaluation time must not precede the end of its observation window")
	}
	for i, metric := range value.Metrics {
		if metric.Dimension != dimensions[i] || !validID(metric.MetricID) || metric.SubjectSHA256 != subject {
			return fmt.Errorf("software health metric row has an invalid or detached dimension/subject binding")
		}
		if err := validateMetric(metric, value.Subject.Window.EndUnixMS, value.AsOfUnixMS); err != nil {
			return err
		}
	}
	return validateBlockers(value.Blockers, subject)
}

func validateMetric(metric Metric, end, asOf int64) error {
	switch metric.State {
	case "observed":
		if metric.EvidenceSHA256 == nil || !validHash(*metric.EvidenceSHA256) || metric.Score == nil ||
			!validScore(*metric.Score) || metric.ObservedAtUnixMS == nil || metric.ValidUntilUnixMS == nil ||
			*metric.ObservedAtUnixMS < end || *metric.ObservedAtUnixMS > asOf || *metric.ValidUntilUnixMS <= *metric.ObservedAtUnixMS {
			return fmt.Errorf("observed health metric needs a valid score, evidence reference and observation interval")
		}
	case "unknown", "not_applicable":
		if metric.EvidenceSHA256 != nil || metric.Score != nil || metric.ObservedAtUnixMS != nil || metric.ValidUntilUnixMS != nil {
			return fmt.Errorf("unobserved health metric cannot claim score or evidence")
		}
	default:
		return fmt.Errorf("software health metric state is unsupported")
	}
	return nil
}

func validateBlockers(values []CriticalBlocker, subject string) error {
	for i, blocker := range values {
		if !validID(blocker.FindingID) || (i > 0 && values[i-1].FindingID >= blocker.FindingID) ||
			!slices.Contains(dimensions[:], blocker.Dimension) || !validHash(blocker.EvidenceSHA256) ||
			blocker.Severity != "CRITICAL" || blocker.SubjectSHA256 != subject {
			return fmt.Errorf("software health blocker has an invalid or detached Critical subject binding")
		}
	}
	return nil
}

func validID(value string) bool     { return len(value) <= 160 && idPattern.MatchString(value) }
func validHash(value string) bool   { return len(value) == 64 && hashPattern.MatchString(value) }
func validScore(value int64) bool   { return value >= 0 && value <= 100 }
func windowDuration(w Window) int64 { return w.EndUnixMS - w.StartUnixMS }
