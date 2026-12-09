package softwarehealthsnapshot

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCriticalSecurityVetoIndependentOfScore95AndTrend(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart+2*fixturePeriod, "current")
	previous := fixtureEvidence(t, policy, fixtureStart, "prior")
	current.Metrics[6].Score = ptr(int64(0))
	previous.Metrics[4].Score = ptr(int64(80))
	previous.Metrics[6].Score = ptr(int64(20))
	current.Blockers = append(current.Blockers, fixtureBlocker(t, current.Subject))
	value, raw := mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, previous))
	if value.TotalScorePct == nil || *value.TotalScorePct != 95 ||
		value.ReleaseEligible == nil || *value.ReleaseEligible || value.ReleaseEligibilityStatus != "ineligible" ||
		value.Authorization != "none" || len(value.CriticalBlockers) != 1 {
		t.Fatalf("Critical redline lost at score 95: %s", raw)
	}
	if value.EvidenceCoveragePct != 100 || value.WeightedEvidenceCoveragePct != 100 || value.UnknownCount != 0 ||
		len(value.Dimensions) != 8 || value.Dimensions[2].Weight != 0 || value.Dimensions[2].CoveragePct != 100 {
		t.Fatalf("eight-dimension evidence display or a zero-weight dimension lost: %s", raw)
	}
	assertTrend(t, value.Trend, "improved", 200)
	assertTrend(t, value.Dimensions[4].Trend, "improved", 2000)
	assertTrend(t, value.Dimensions[5].Trend, "stable", 0)
	assertTrend(t, value.Dimensions[6].Trend, "declined", -2000)
	if value.Dimensions[4].Verdict != "PASS" || value.Dimensions[5].Verdict != "PASS" || value.Dimensions[6].Verdict != "FAIL" {
		t.Fatal("software health dimension verdicts are not independent")
	}
	assertCanonicalSeal(t, raw)
}

func TestUnknownAndNotApplicableNeverBecomeGreenOrScore(t *testing.T) {
	_, policy := fixturePolicy(t)
	evidence := fixtureEvidence(t, policy, fixtureStart, "unknown-window")
	for i := range evidence.Metrics {
		status := "unknown"
		if i%2 == 0 {
			status = "not_applicable"
		}
		hideMetric(&evidence.Metrics[i], status)
	}
	value, raw := mustSnapshot(t, policy, mustEvidence(t, evidence), nil)
	if value.UnknownCount != 4 || value.NotApplicableCount != 4 || value.TotalScoreBasisPoints != nil ||
		value.TotalScorePct != nil || value.EvidenceCoveragePct != 0 || value.WeightedEvidenceCoveragePct != 0 ||
		value.ReleaseEligible != nil || value.ReleaseEligibilityStatus != "unknown" || value.Authorization != "none" {
		t.Fatalf("an empty-evidence window became positive: %s", raw)
	}
}

func TestStaleSecurityEvidenceCannotContributeOrClearCritical(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart+2*fixturePeriod, "now")
	previous := fixtureEvidence(t, policy, fixtureStart, "previous")
	current.Metrics[6].ValidUntilUnixMS = &current.AsOfUnixMS
	current.Blockers = append(current.Blockers, fixtureBlocker(t, current.Subject))
	value, raw := mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, previous))
	security := value.Dimensions[6]
	if security.Verdict != "UNKNOWN" || security.Score != nil || security.ObservedScore == nil || security.CoveragePct != 0 ||
		value.UnknownCount != 1 || value.WeightedEvidenceCoveragePct != 95 || value.Trend.Status != "incomparable_weighted_coverage" ||
		security.Trend.Status != "current_evidence_unavailable" || value.ReleaseEligible == nil || *value.ReleaseEligible {
		t.Fatalf("stale evidence contributed or silently cleared the blocker: %s", raw)
	}
}

func TestFullEvidenceWithoutCriticalStillCannotAuthorizeRelease(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart, "complete")
	value, _ := mustSnapshot(t, policy, mustEvidence(t, current), nil)
	if value.ReleaseEligible != nil || value.ReleaseEligibilityStatus != "no_declared_critical_health_veto" ||
		value.Authorization != "none" || value.EvidenceStatus != "declared_references_only_not_authenticated" ||
		value.Trend.Status != "no_previous_period" {
		t.Fatalf("complete declared observations promoted to release authority: %+v", value)
	}
}

func TestMeasuredZeroWeightAndIndependentVerdicts(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart+2*fixturePeriod, "now")
	earlier := fixtureEvidence(t, policy, fixtureStart, "earlier")
	for i := range current.Metrics {
		if i != 2 && i != 4 && i != 5 {
			hideMetric(&current.Metrics[i], "unknown")
		}
	}
	current.Metrics[5].Score = ptr(int64(0))
	hideMetric(&earlier.Metrics[5], "unknown")
	value, raw := mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, earlier))
	if value.TotalScorePct == nil || *value.TotalScorePct != 15 || value.WeightedEvidenceCoveragePct != 30 ||
		value.ReleaseEligible != nil || value.Dimensions[4].Verdict != "PASS" || value.Dimensions[5].Verdict != "FAIL" ||
		value.Dimensions[5].Trend.Status != "previous_evidence_unavailable" {
		t.Fatalf("coverage or independent verdicts were lost: %s", raw)
	}
	hideMetric(&current.Metrics[4], "unknown")
	hideMetric(&current.Metrics[5], "unknown")
	value, raw = mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, earlier))
	if value.TotalScorePct != nil || value.EvidenceCoveragePct == 0 || value.WeightedEvidenceCoveragePct != 0 ||
		value.Dimensions[2].Verdict != "PASS" || value.Trend.Status != "weighted_evidence_unavailable" {
		t.Fatalf("zero-weight evidence invented a score or was hidden: %s", raw)
	}
}

func assertTrend(t *testing.T, value trend, status string, delta int64) {
	t.Helper()
	if value.Status != status || value.DeltaBasisPoints == nil || *value.DeltaBasisPoints != delta {
		t.Fatalf("want trend %q / %d, got %+v", status, delta, value)
	}
}

func assertCanonicalSeal(t *testing.T, raw []byte) {
	t.Helper()
	var doc map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(doc)
	if err != nil || !bytes.Equal(canonical, raw) {
		t.Fatal("reported JSON is not independently reproduced in sorted key order")
	}
	seal, ok := doc["snapshot_sha256"].(string)
	doc["snapshot_sha256"] = ""
	preimage, err := json.Marshal(doc)
	if err != nil || !ok || len(seal) != 64 || digest(snapshotDomain, preimage) != seal || strings.ToLower(seal) != seal {
		t.Fatal("reported seal does not bind the exact canonical preimage")
	}
}
