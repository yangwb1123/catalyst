package softwarehealthsnapshot

type dimensionResult struct {
	CoveragePct      int64   `json:"coverage_pct"`
	Dimension        string  `json:"dimension"`
	EvidenceSHA256   *string `json:"evidence_sha256"`
	Freshness        string  `json:"freshness"`
	MetricID         string  `json:"metric_id"`
	ObservedAtUnixMS *int64  `json:"observed_at_unix_ms"`
	ObservedScore    *int64  `json:"observed_score"`
	Score            *int64  `json:"score"`
	TargetScore      int64   `json:"target_score"`
	Trend            trend   `json:"trend"`
	ValidUntilUnixMS *int64  `json:"valid_until_unix_ms"`
	Verdict          string  `json:"verdict"`
	Weight           int64   `json:"weight"`
}

type scoredWindow struct {
	dimensions       []dimensionResult
	covered          int
	na               int
	unknown          int
	weightedCoverage uint8
	scoreBasisPoints int64
	weight           int64
}

func scoreWindow(policy Policy, evidence Evidence) scoredWindow {
	result := scoredWindow{dimensions: make([]dimensionResult, len(dimensions))}
	for i, metric := range evidence.Metrics {
		rule := policy.Dimensions[i]
		value := scoreDimension(rule, metric, evidence.AsOfUnixMS)
		result.dimensions[i] = value
		switch value.Verdict {
		case "UNKNOWN":
			result.unknown++
		case "NA":
			result.na++
		default:
			result.covered++
			if rule.Weight > 0 {
				result.weightedCoverage |= 1 << uint(i)
				result.weight += rule.Weight
				result.scoreBasisPoints += rule.Weight * *value.Score
			}
		}
	}
	return result
}

func scoreDimension(rule DimensionRule, metric Metric, asOf int64) dimensionResult {
	result := dimensionResult{
		Dimension: rule.Dimension, EvidenceSHA256: metric.EvidenceSHA256, Freshness: "not_observed",
		MetricID: rule.MetricID, ObservedAtUnixMS: metric.ObservedAtUnixMS, ObservedScore: metric.Score,
		TargetScore: rule.PassScore, ValidUntilUnixMS: metric.ValidUntilUnixMS, Verdict: "UNKNOWN", Weight: rule.Weight,
	}
	switch metric.State {
	case "not_applicable":
		result.Verdict = "NA"
	case "observed":
		if asOf >= *metric.ValidUntilUnixMS {
			result.Freshness = "outside_declared_validity"
			return result
		}
		result.Freshness = "within_declared_validity"
		result.CoveragePct, result.Score, result.Verdict = 100, metric.Score, "FAIL"
		if *metric.Score >= rule.PassScore {
			result.Verdict = "PASS"
		}
	}
	return result
}
