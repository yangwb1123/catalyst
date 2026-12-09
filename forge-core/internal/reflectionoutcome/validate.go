package reflectionoutcome

import (
	"fmt"
	"regexp"
	"slices"
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,127}$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func validateRequest(in Request) error {
	if in.APIVersion != RequestAPI || in.Canonicalization != Canonicalization || !in.Binding.valid() {
		return fmt.Errorf("outcome request profile or exact declared scope is invalid")
	}
	if in.ReleasedAtUnixMS < 0 || in.AsOfUnixMS < in.ReleasedAtUnixMS || in.AsOfUnixMS > maxMillis ||
		in.Policy.MaximumBaselineAgeMS < 1 || in.Policy.MaximumBaselineAgeMS > maxHorizon ||
		in.Policy.WindowDurationMS < 1 || in.Policy.MaximumObservationLagMS < in.Policy.WindowDurationMS ||
		in.Policy.MaximumObservationLagMS > maxHorizon || in.ReleasedAtUnixMS > maxMillis-in.Policy.MaximumObservationLagMS ||
		in.Policy.MinimumSamples < 1 || in.Policy.MinimumSamples > 1_000_000_000 {
		return fmt.Errorf("outcome request evaluation time, horizon, or sampling bounds are invalid")
	}
	if cur := in.Current; cur != nil {
		if err := validateObservation(*cur, in.AsOfUnixMS); err != nil {
			return err
		}
		if cur.Binding != in.Binding || cur.WindowStartMS < in.ReleasedAtUnixMS {
			return fmt.Errorf("current outcome must bind the selected release and post-release observation window")
		}
	}
	if old := in.Baseline; old != nil {
		if err := validateObservation(*old, in.AsOfUnixMS); err != nil {
			return err
		}
		if old.Binding.ProjectID != in.Binding.ProjectID || old.Binding.ServiceID != in.Binding.ServiceID || old.Binding.ReleaseID == in.Binding.ReleaseID ||
			old.Binding.DeploymentSHA256 == in.Binding.DeploymentSHA256 || old.WindowEndMS > in.ReleasedAtUnixMS {
			return fmt.Errorf("historical baseline must bind the same project and a distinct pre-release deployment window")
		}
	}
	return nil
}

func (scope Binding) valid() bool {
	for _, id := range []string{scope.ChangeID, scope.ProjectID, scope.ReleaseID, scope.ServiceID, scope.TaskID} {
		if !validID(id) {
			return false
		}
	}
	for _, digest := range []string{scope.ArtifactSHA256, scope.ContextSHA256, scope.DecisionCapsuleSHA256,
		scope.DeploymentSHA256, scope.TransactionSHA256} {
		if !validDigest(digest) {
			return false
		}
	}
	return true
}

func validateObservation(observation Observation, asOf int64) error {
	if !observation.Binding.valid() || !validID(observation.MetricID) || !validDigest(observation.EvidenceSHA256) ||
		!oneOf(observation.Aggregation, "count", "mean", "p95", "ratio_micros") ||
		!oneOf(observation.Unit, "count", "microcurrency", "microseconds", "milliseconds", "ratio_micros") {
		return fmt.Errorf("outcome observation metric or source identity is invalid")
	}
	if observation.WindowStartMS < 0 || observation.WindowStartMS >= observation.WindowEndMS ||
		observation.WindowEndMS > observation.ObservedAtMS || observation.ObservedAtMS > asOf ||
		observation.WindowEndMS-observation.WindowStartMS > maxHorizon ||
		observation.SampleCount < 1 || observation.SampleCount > 1_000_000_000 ||
		observation.Value < -maxValue || observation.Value > maxValue {
		return fmt.Errorf("outcome observation window, sample or aggregate value is invalid")
	}
	if !oneOf(observation.Coverage, "complete", "partial", "unknown") ||
		!oneOf(observation.DataQuality, "usable", "limited", "invalid", "unknown") ||
		!validConfounders(observation.Confounding, observation.ConfounderRefs) {
		return fmt.Errorf("outcome observation data quality, coverage or confounders are invalid")
	}
	if !compatibleMetric(observation.Aggregation, observation.Unit, observation.Value) {
		return fmt.Errorf("outcome observation metric aggregation, unit or value is inconsistent")
	}
	return nil
}

func compatibleMetric(aggregation, unit string, value int64) bool {
	switch aggregation {
	case "count":
		return unit == "count" && value >= 0
	case "ratio_micros":
		return unit == "ratio_micros" && value >= 0 && value <= 1_000_000
	default:
		return unit != "ratio_micros" && (unit == "microcurrency" || value >= 0)
	}
}

func validConfounders(status string, ids []string) bool {
	if !oneOf(status, "declared_none", "declared_present", "not_assessed") ||
		ids == nil || len(ids) > 32 || (status == "declared_present") != (len(ids) != 0) {
		return false
	}
	for i, id := range ids {
		if !validID(id) || (i > 0 && ids[i-1] >= id) {
			return false
		}
	}
	return true
}

func validID(id string) bool                     { return len(id) <= 128 && idPattern.MatchString(id) }
func validDigest(v string) bool                  { return len(v) == 64 && digestPattern.MatchString(v) }
func oneOf(input string, allowed ...string) bool { return slices.Contains(allowed, input) }
