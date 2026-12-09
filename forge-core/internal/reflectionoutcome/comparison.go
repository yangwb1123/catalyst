package reflectionoutcome

import "slices"

func comparisonReasons(in Request, due int64) []string {
	reasons := []string{}
	for _, observation := range []struct {
		label string
		value *Observation
	}{{"baseline", in.Baseline}, {"current", in.Current}} {
		reasons = append(reasons, observationReasons(observation.label, observation.value, in.Policy)...)
	}
	if in.Current == nil {
		if in.AsOfUnixMS > due {
			reasons = append(reasons, "current_observation_overdue")
		}
	} else if in.Current.WindowEndMS > due || in.Current.ObservedAtMS > due {
		reasons = append(reasons, "current_observation_delayed")
	}
	if old := in.Baseline; old != nil {
		if old.ObservedAtMS > in.ReleasedAtUnixMS {
			reasons = append(reasons, "baseline_recorded_after_release")
		}
		if in.ReleasedAtUnixMS-old.WindowEndMS > in.Policy.MaximumBaselineAgeMS {
			reasons = append(reasons, "baseline_outside_comparison_age")
		}
	}
	if in.Baseline != nil && in.Current != nil {
		reasons = append(reasons, peerComparisonReasons(*in.Baseline, *in.Current)...)
	}
	slices.Sort(reasons)
	return reasons
}

func observationReasons(label string, value *Observation, policy Policy) []string {
	if value == nil {
		return []string{label + "_unobserved"}
	}
	var reasons []string
	if value.WindowEndMS-value.WindowStartMS != policy.WindowDurationMS {
		reasons = append(reasons, label+"_wrong_window_duration")
	}
	if value.SampleCount < policy.MinimumSamples {
		reasons = append(reasons, label+"_insufficient_samples")
	}
	if value.DataQuality != "usable" || value.Coverage != "complete" {
		reasons = append(reasons, label+"_quality_or_coverage_incomplete")
	}
	switch value.Confounding {
	case "declared_present":
		reasons = append(reasons, label+"_declared_confounders")
	case "not_assessed":
		reasons = append(reasons, label+"_confounding_not_assessed")
	}
	return reasons
}

func peerComparisonReasons(baseline, current Observation) []string {
	var reasons []string
	if baseline.MetricID != current.MetricID || baseline.Unit != current.Unit || baseline.Aggregation != current.Aggregation {
		reasons = append(reasons, "metric_aggregation_or_unit_differs")
	}
	if baseline.EvidenceSHA256 == current.EvidenceSHA256 {
		reasons = append(reasons, "same_declared_evidence_ref_across_windows")
	}
	return reasons
}
