package softwarehealthsnapshot

import (
	"bytes"
	"strings"
	"testing"
)

func TestSnapshotRejectsDetachedPolicyMetricAndBlockerBindings(t *testing.T) {
	policy, rawPolicy := fixturePolicy(t)
	current := fixtureEvidence(t, rawPolicy, fixtureStart+2*fixturePeriod, "current")
	previous := fixtureEvidence(t, rawPolicy, fixtureStart, "past")
	valid := mustEvidence(t, current)
	policy.Dimensions[0].PassScore--
	badPolicy := mustPolicy(t, policy)
	requireBuildError(t, badPolicy, valid, nil, "exact supplied policy")

	current.Metrics[4] = previous.Metrics[4]
	if _, err := CanonicalEvidenceJSON(current); err == nil || !strings.Contains(err.Error(), "detached dimension/subject") {
		t.Fatalf("prior scope row transplant did not fail: %v", err)
	}
	altered := bytes.Replace(valid, []byte(`"metric_id":"performance-score"`), []byte(`"metric_id":"another-metric"`), 1)
	requireBuildError(t, rawPolicy, altered, nil, "metric identity")

	current = fixtureEvidence(t, rawPolicy, fixtureStart+2*fixturePeriod, "current")
	current.Blockers = []CriticalBlocker{fixtureBlocker(t, previous.Subject)}
	if _, err := CanonicalEvidenceJSON(current); err == nil || !strings.Contains(err.Error(), "detached Critical subject") {
		t.Fatalf("prior blocker transplant did not fail: %v", err)
	}
	previous.Subject.Scope.ServiceID = "foreign-service"
	binding := fixtureSubjectSHA(t, previous.Subject)
	for i := range previous.Metrics {
		previous.Metrics[i].SubjectSHA256 = binding
	}
	requireBuildError(t, rawPolicy, valid, mustEvidence(t, previous), "different declared scope")
	later := fixtureEvidence(t, rawPolicy, fixtureStart+4*fixturePeriod, "future")
	requireBuildError(t, rawPolicy, valid, mustEvidence(t, later), "not an earlier declared period")
}

func TestIncomparableTrendAndPriorCriticalStayIndependent(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart+fixturePeriod, "current")
	previous := fixtureEvidence(t, policy, fixtureStart, "old")
	previous.Blockers = []CriticalBlocker{fixtureBlocker(t, previous.Subject)}
	// Prior evaluation was one millisecond into the current interval. That
	// makes trend inadmissible, not a reason to clear a known open blocker.
	value, raw := mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, previous))
	if value.Trend.Status != "incomparable_window" || value.Trend.DeltaBasisPoints != nil ||
		value.Dimensions[1].Trend.Status != "incomparable_window" ||
		value.ReleaseEligible == nil || *value.ReleaseEligible || len(value.CriticalBlockers) != 0 ||
		len(value.PriorCriticalBlockers) != 1 || value.PriorCriticalBlockers[0] != previous.Blockers[0] {
		t.Fatalf("prior unresolved blocker or unknown trend was suppressed: %s", raw)
	}
	current.Blockers = []CriticalBlocker{fixtureBlocker(t, current.Subject)}
	value, _ = mustSnapshot(t, policy, mustEvidence(t, current), mustEvidence(t, previous))
	if len(value.CriticalBlockers) != 1 || len(value.PriorCriticalBlockers) != 0 {
		t.Fatal("same Critical finding not coalesced in blocker summary")
	}
}

func TestExactHealthInputAndReplayFailClosed(t *testing.T) {
	_, policy := fixturePolicy(t)
	current := fixtureEvidence(t, policy, fixtureStart, "now")
	current.Blockers = []CriticalBlocker{fixtureBlocker(t, current.Subject)}
	valid := mustEvidence(t, current)
	for _, raw := range [][]byte{
		append(bytes.Clone(valid), '\n'),
		bytes.Replace(valid, []byte(`"as_of_unix_ms":`), []byte(`"as_of_unix_ms":0,"as_of_unix_ms":`), 1),
		bytes.Replace(valid, []byte(`"as_of_unix_ms":`), []byte(`"release_eligible":true,"as_of_unix_ms":`), 1),
		bytes.Replace(valid, []byte(`"score":100`), []byte(`"score":1e2`), 1),
		bytes.Repeat([]byte{' '}, maxInputBytes+1),
	} {
		requireBuildError(t, policy, raw, nil, "")
	}
	requireBuildError(t, policy, valid, []byte{}, "byte/UTF-8")
	value, _ := mustSnapshot(t, policy, valid, nil)
	value.ReleaseEligible, value.Authorization = ptr(true), "effective"
	forged, err := seal(value)
	if err != nil || Replay(forged, policy, valid, nil) == nil {
		t.Fatal("re-sealed false release authorization survived replay")
	}
}

func requireBuildError(t *testing.T, policy, current, prior []byte, expected string) {
	t.Helper()
	if raw, err := Build(policy, current, prior); raw != nil || err == nil || !strings.Contains(err.Error(), expected) {
		t.Fatalf("expected %q and no output, got %s / %v", expected, raw, err)
	}
}
