package softwarehealthsnapshot

type trend struct {
	DeltaBasisPoints *int64 `json:"delta_basis_points"`
	Status           string `json:"status"`
}

func previousWindow(policy Policy, current Evidence, previous *Evidence) (*scoredWindow, string) {
	if previous == nil {
		return nil, "no_previous_period"
	}
	past, now := previous.Subject.Window, current.Subject.Window
	if previous.AsOfUnixMS > now.StartUnixMS || windowDuration(past) != windowDuration(now) {
		return nil, "incomparable_window"
	}
	score := scoreWindow(policy, *previous)
	return &score, ""
}

func resultTrend(current scoredWindow, previous *scoredWindow, unavailable string) trend {
	if previous == nil {
		return trend{Status: unavailable}
	}
	if current.weight == 0 || previous.weight == 0 {
		return trend{Status: "weighted_evidence_unavailable"}
	}
	if current.weightedCoverage != previous.weightedCoverage {
		return trend{Status: "incomparable_weighted_coverage"}
	}
	return directionalTrend(current.scoreBasisPoints - previous.scoreBasisPoints)
}

func dimensionTrend(current scoredWindow, previous *scoredWindow, unavailable string, index int) trend {
	if previous == nil {
		return trend{Status: unavailable}
	}
	fresh, earlier := current.dimensions[index].Score, previous.dimensions[index].Score
	if fresh == nil {
		return trend{Status: "current_evidence_unavailable"}
	}
	if earlier == nil {
		return trend{Status: "previous_evidence_unavailable"}
	}
	return directionalTrend((*fresh - *earlier) * 100)
}

func directionalTrend(delta int64) trend {
	result := trend{DeltaBasisPoints: &delta, Status: "stable"}
	if delta > 0 {
		result.Status = "improved"
	}
	if delta < 0 {
		result.Status = "declined"
	}
	return result
}
