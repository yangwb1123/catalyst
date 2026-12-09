package softwarehealthsnapshot

import (
	"encoding/json"
	"strings"
	"testing"
)

const fixtureStart int64 = 1720000000000
const fixturePeriod int64 = 60_000

func fixturePolicy(t *testing.T) (Policy, []byte) {
	t.Helper()
	weights := [...]int64{25, 25, 0, 0, 15, 15, 5, 15}
	policy := Policy{APIVersion: PolicyAPI, ProfileID: "synthetic-health-profile"}
	for i, id := range dimensions {
		policy.Dimensions = append(policy.Dimensions, DimensionRule{
			Dimension: id, MetricID: id + "-score", PassScore: 80, Weight: weights[i],
		})
	}
	return policy, mustPolicy(t, policy)
}

func fixtureEvidence(t *testing.T, policyJSON []byte, start int64, revision string) Evidence {
	t.Helper()
	subject := Subject{PolicySHA256: digest("", policyJSON), RevisionSHA256: digest("", []byte(revision)),
		Scope:  Scope{Environment: "test", ProjectID: "synthetic-project", ServiceID: "synthetic-orders"},
		Window: Window{EndUnixMS: start + fixturePeriod, StartUnixMS: start}}
	value := Evidence{APIVersion: EvidenceAPI, AsOfUnixMS: subject.Window.EndUnixMS + 1,
		Blockers: []CriticalBlocker{}, Subject: subject}
	binding := fixtureSubjectSHA(t, subject)
	for _, id := range dimensions {
		ref := digest("", []byte(revision+"-"+id))
		value.Metrics = append(value.Metrics, Metric{Dimension: id, EvidenceSHA256: &ref, MetricID: id + "-score",
			ObservedAtUnixMS: ptr(subject.Window.EndUnixMS), Score: ptr(int64(100)), State: "observed",
			SubjectSHA256: binding, ValidUntilUnixMS: ptr(subject.Window.EndUnixMS + fixturePeriod)})
	}
	return value
}

func fixtureSubjectSHA(t *testing.T, value Subject) string {
	t.Helper()
	hash, err := SubjectSHA256(value)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func fixtureBlocker(t *testing.T, subject Subject) CriticalBlocker {
	t.Helper()
	return CriticalBlocker{Dimension: "security_privacy", Severity: "CRITICAL", FindingID: "synthetic-open-redline",
		EvidenceSHA256: strings.Repeat("c", 64), SubjectSHA256: fixtureSubjectSHA(t, subject)}
}

func mustPolicy(t *testing.T, value Policy) []byte {
	t.Helper()
	raw, err := CanonicalPolicyJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mustEvidence(t *testing.T, value Evidence) []byte {
	t.Helper()
	raw, err := CanonicalEvidenceJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func mustSnapshot(t *testing.T, policy, current, previous []byte) (snapshot, []byte) {
	t.Helper()
	raw, err := Build(policy, current, previous)
	if err != nil {
		t.Fatal(err)
	}
	var value snapshot
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	if err := Replay(raw, policy, current, previous); err != nil {
		t.Fatalf("cold exact replay failed: %v", err)
	}
	return value, raw
}

func ptr[T any](value T) *T { return &value }

func hideMetric(metric *Metric, state string) {
	metric.State = state
	metric.EvidenceSHA256, metric.Score, metric.ObservedAtUnixMS, metric.ValidUntilUnixMS = nil, nil, nil, nil
}
