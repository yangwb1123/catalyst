package softwarehealthsnapshot

import (
	"bytes"
	"fmt"
)

const snapshotDomain = "forgeos.governance.software-health-snapshot.v1\x00"

type snapshot struct {
	APIVersion                  string            `json:"api_version"`
	AsOfUnixMS                  int64             `json:"as_of_unix_ms"`
	Authorization               string            `json:"authorization"`
	Canonicalization            string            `json:"canonicalization"`
	CriticalBlockers            []CriticalBlocker `json:"critical_blockers"`
	CurrentEvidenceSHA256       string            `json:"current_evidence_sha256"`
	Dimensions                  []dimensionResult `json:"dimensions"`
	EvidenceCoveragePct         int64             `json:"evidence_coverage_pct"`
	EvidenceStatus              string            `json:"evidence_status"`
	NotApplicableCount          int               `json:"not_applicable_count"`
	PreviousEvidenceSHA256      *string           `json:"previous_evidence_sha256"`
	PriorCriticalBlockers       []CriticalBlocker `json:"prior_critical_blockers_unresolved"`
	ProfileID                   string            `json:"profile_id"`
	ReleaseEligibilityStatus    string            `json:"release_eligibility_status"`
	ReleaseEligible             *bool             `json:"release_eligible"`
	SnapshotSHA256              string            `json:"snapshot_sha256"`
	Subject                     Subject           `json:"subject"`
	TotalScoreBasisPoints       *int64            `json:"total_score_basis_points"`
	TotalScorePct               *int64            `json:"total_score_pct"`
	Trend                       trend             `json:"trend"`
	UnknownCount                int               `json:"unknown_count"`
	WeightedEvidenceCoveragePct int64             `json:"weighted_evidence_coverage_pct"`
}

// Build accepts exact canonical policy, current evidence, and optional earlier
// evidence JSON (nil selects no earlier period). It computes a shadow report
// only; no positive health outcome attests to release authority or readiness.
func Build(policyJSON, currentJSON, previousJSON []byte) ([]byte, error) {
	policy, err := exactInput(policyJSON, CanonicalPolicyJSON)
	if err != nil {
		return nil, err
	}
	policyHash := digest("", policyJSON)
	current, err := scopedEvidence(currentJSON, policyHash, policy)
	if err != nil {
		return nil, err
	}
	var previous *Evidence
	if previousJSON != nil {
		earlier, err := scopedEvidence(previousJSON, policyHash, policy)
		if err != nil {
			return nil, err
		}
		if earlier.Subject.Scope != current.Subject.Scope {
			return nil, fmt.Errorf("software health comparison has a different declared scope")
		}
		if earlier.Subject.Window.StartUnixMS >= current.Subject.Window.StartUnixMS || earlier.AsOfUnixMS >= current.AsOfUnixMS {
			return nil, fmt.Errorf("software health previous input is not an earlier declared period")
		}
		previous = &earlier
	}
	value := snapshotFor(policy, current, previous, currentJSON, previousJSON)
	return seal(value)
}

// Replay requires reconstruction of the exact bounded output from the
// original declarations. Expected bytes never steer the result.
func Replay(expected, policyJSON, currentJSON, previousJSON []byte) error {
	if len(expected) == 0 || len(expected) > maxSnapshotBytes {
		return fmt.Errorf("software health expected snapshot is outside its byte bound")
	}
	observed, err := Build(policyJSON, currentJSON, previousJSON)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, observed) {
		return fmt.Errorf("software health snapshot is not the exact reconstruction")
	}
	return nil
}

func scopedEvidence(raw []byte, policyHash string, policy Policy) (Evidence, error) {
	evidence, err := exactInput(raw, CanonicalEvidenceJSON)
	if err != nil {
		return Evidence{}, err
	}
	if evidence.Subject.PolicySHA256 != policyHash {
		return Evidence{}, fmt.Errorf("software health evidence does not bind the exact supplied policy")
	}
	for i, metric := range evidence.Metrics {
		if metric.MetricID != policy.Dimensions[i].MetricID {
			return Evidence{}, fmt.Errorf("software health metric identity does not match the bound profile")
		}
	}
	return evidence, nil
}

func snapshotFor(policy Policy, current Evidence, previous *Evidence, raw, rawPrevious []byte) snapshot {
	score := scoreWindow(policy, current)
	earlier, previousTrend := previousWindow(policy, current, previous)
	value := snapshot{
		APIVersion: SnapshotAPI, AsOfUnixMS: current.AsOfUnixMS, Authorization: "none",
		Canonicalization: canonicalization, CriticalBlockers: current.Blockers, CurrentEvidenceSHA256: digest("", raw),
		Dimensions: score.dimensions, EvidenceCoveragePct: int64(score.covered) * 100 / int64(len(dimensions)),
		EvidenceStatus: "declared_references_only_not_authenticated", NotApplicableCount: score.na,
		PriorCriticalBlockers: unresolvedPriorBlockers(current, previous), ProfileID: policy.ProfileID, ReleaseEligibilityStatus: "unknown",
		Subject: current.Subject, Trend: resultTrend(score, earlier, previousTrend),
		UnknownCount: score.unknown, WeightedEvidenceCoveragePct: score.weight,
	}
	if previous != nil {
		identity := digest("", rawPrevious)
		value.PreviousEvidenceSHA256 = &identity
	}
	if score.weight > 0 {
		wholePercent := score.scoreBasisPoints / 100
		value.TotalScoreBasisPoints, value.TotalScorePct = &score.scoreBasisPoints, &wholePercent
	}
	for i := range value.Dimensions {
		value.Dimensions[i].Trend = dimensionTrend(score, earlier, previousTrend, i)
	}
	if len(value.CriticalBlockers)+len(value.PriorCriticalBlockers) != 0 {
		eligible := false
		value.ReleaseEligible, value.ReleaseEligibilityStatus = &eligible, "ineligible"
	} else if score.covered == len(dimensions) {
		value.ReleaseEligibilityStatus = "no_declared_critical_health_veto"
	}
	return value
}

func unresolvedPriorBlockers(current Evidence, prior *Evidence) []CriticalBlocker {
	result := make([]CriticalBlocker, 0)
	if prior == nil {
		return result
	}
	currentFindings := make(map[string]bool, len(current.Blockers))
	for _, blocker := range current.Blockers {
		currentFindings[blocker.FindingID] = true
	}
	for _, blocker := range prior.Blockers {
		if !currentFindings[blocker.FindingID] {
			result = append(result, blocker)
		}
	}
	return result
}

func seal(value snapshot) ([]byte, error) {
	value.SnapshotSHA256 = ""
	preimage, err := encodeBounded(value, maxSnapshotBytes)
	if err != nil {
		return nil, err
	}
	value.SnapshotSHA256 = digest(snapshotDomain, preimage)
	return encodeBounded(value, maxSnapshotBytes)
}
