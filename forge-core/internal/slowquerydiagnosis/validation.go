package slowquerydiagnosis

import (
	"fmt"
	"regexp"
)

var identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validScope(scope Scope) bool {
	return scope.Environment == "production" && validDigest(scope.DeploymentSHA256) && validDigest(scope.QueryFingerprint) &&
		identifierPattern.MatchString(scope.ProjectID) && identifierPattern.MatchString(scope.ServiceID) &&
		identifierPattern.MatchString(scope.Version)
}

func validDigest(value string) bool { return len(value) == 64 && digestPattern.MatchString(value) }

func validWindow(window Window, observedAtMS int64) bool {
	return window.StartMS >= 0 && window.EndMS > window.StartMS && observedAtMS >= window.EndMS &&
		observedAtMS <= maxTimestampMS && window.EndMS-window.StartMS <= maxWindowMS
}

func validatePolicy(policy Policy) error {
	if policy.APIVersion != PolicyAPIVersion || !validScope(policy.Scope) || !identifierPattern.MatchString(policy.Owner) {
		return fmt.Errorf("latency policy has invalid version, scope or owner")
	}
	if policy.MaxAgeMS < 1 || policy.MaxAgeMS > maxAgeMS || policy.MinSampleCount < 1 || policy.MinSampleCount > maxSampleCount ||
		policy.SLOMS < 1 || policy.SLOMS > maxLatencyMS {
		return fmt.Errorf("latency policy freshness, sample floor or SLO is outside its bound")
	}
	return nil
}

func validateObservation(observation Observation) error {
	if observation.APIVersion != ObservationAPIVersion || observation.Aggregation != Aggregation || observation.Metric != Metric ||
		observation.Unit != Unit || observation.Sensitivity != Sensitivity || !validDigest(observation.PolicySHA256) ||
		!validScope(observation.Scope) || !validWindow(observation.Window, observation.ObservedAtMS) {
		return fmt.Errorf("latency observation is outside the scoped aggregate profile")
	}
	if observation.Evidence == nil && observation.EvidenceSHA256 == nil {
		return nil
	}
	if observation.Evidence == nil || observation.EvidenceSHA256 == nil ||
		!validDigest(*observation.EvidenceSHA256) {
		return fmt.Errorf("latency observation requires exact aggregate evidence or explicit absence")
	}
	binding, err := EvidenceBindingSHA256(observation.Scope, observation.Window, observation.ObservedAtMS)
	if err != nil || observation.Evidence.BindingSHA256 != binding {
		return fmt.Errorf("latency evidence does not bind the exact observation window and scope")
	}
	computed, err := EvidenceSHA256(*observation.Evidence)
	if err != nil {
		return err
	}
	if computed != *observation.EvidenceSHA256 {
		return fmt.Errorf("latency evidence does not match its declared digest")
	}
	return nil
}

func validateEvidence(evidence Evidence) error {
	if !validDigest(evidence.BindingSHA256) || len(evidence.Buckets) < 1 || len(evidence.Buckets) > maxBuckets ||
		evidence.SampleCount < 1 || evidence.SampleCount > maxSampleCount {
		return fmt.Errorf("latency evidence binding, bucket count or sample count is outside its bound")
	}
	var sum int64
	for index, bucket := range evidence.Buckets {
		if bucket.Count < 1 || bucket.Count > maxSampleCount-sum || bucket.LatencyMS < 0 || bucket.LatencyMS > maxLatencyMS ||
			(index > 0 && bucket.LatencyMS <= evidence.Buckets[index-1].LatencyMS) {
			return fmt.Errorf("latency buckets must be bounded, strictly ordered and count only positive samples")
		}
		sum += bucket.Count
	}
	if sum != evidence.SampleCount {
		return fmt.Errorf("latency bucket total does not match the sample count")
	}
	return nil
}
