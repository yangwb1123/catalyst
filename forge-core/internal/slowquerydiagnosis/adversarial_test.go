package slowquerydiagnosis

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestPolicyAndObservationRejectCompleteButCrossScopedSplices(t *testing.T) {
	policy, observation := fixture(t, []Bucket{{100, 800}})
	oldPolicy, oldObservation := canonicalInputs(t, policy, observation)
	policy.SLOMS++
	newPolicy, _ := canonicalInputs(t, policy, observation)
	expectBuildError(t, newPolicy, oldObservation, observation.ObservedAtMS, "exact policy")

	policy.Scope.ServiceID = "other-fixture-service"
	policyHash, err := PolicySHA256(policy)
	if err != nil {
		t.Fatal(err)
	}
	observation.PolicySHA256 = policyHash
	newPolicy, recomposed := canonicalInputs(t, policy, observation)
	expectBuildError(t, newPolicy, recomposed, observation.ObservedAtMS, "selected scope")

	policy, observation = fixture(t, []Bucket{{100, 800}})
	observation.Window.StartMS--
	// This evidence remains byte-identical and has the original correct seal,
	// but it cannot be attached to a different, otherwise valid observation.
	transplanted, err := json.Marshal(observation)
	if err != nil {
		t.Fatal(err)
	}
	expectBuildError(t, oldPolicy, transplanted, observation.ObservedAtMS, "exact observation window and scope")

	differentEvidence := bytes.Replace(oldObservation, []byte(`"latency_ms":800`), []byte(`"latency_ms":801`), 1)
	if len(differentEvidence) != len(oldObservation) || bytes.Equal(differentEvidence, oldObservation) {
		t.Fatal("fixture did not mutate the selected evidence")
	}
	expectBuildError(t, oldPolicy, differentEvidence, observation.ObservedAtMS, "declared digest")
}

func TestClosedObservationRejectsQueryTextNoncanonicalAndInvalidTime(t *testing.T) {
	policy, observation := fixture(t, []Bucket{{100, 800}})
	policyJSON, observationJSON := canonicalInputs(t, policy, observation)
	explicitSQL := bytes.Replace(observationJSON, []byte(`"metric":`), []byte(`"raw_query":"private-query-fixture","metric":`), 1)
	expectBuildError(t, policyJSON, explicitSQL, observation.ObservedAtMS, "closed wire shape")
	duplicate := bytes.Replace(observationJSON, []byte(`"unit":"ms"`), []byte(`"unit":"ms","unit":"ms"`), 1)
	expectBuildError(t, policyJSON, duplicate, observation.ObservedAtMS, "exact canonical")
	withLF := bytes.Join([][]byte{observationJSON, []byte("\n")}, nil)
	expectBuildError(t, policyJSON, withLF, observation.ObservedAtMS, "exact canonical")
	expectBuildError(t, policyJSON, observationJSON, observation.ObservedAtMS-1, "comparison time")
	expectBuildError(t, policyJSON, observationJSON, maxTimestampMS+1, "comparison time")
	expectBuildError(t, policyJSON, bytes.Repeat([]byte(" "), maxObservationBytes+1), observation.ObservedAtMS, "outside its byte bound")
}

func TestAggregateRejectsUnorderedInvalidOrExcessiveCounts(t *testing.T) {
	for _, buckets := range [][]Bucket{
		{{2, 300}, {1, 200}}, {{2, 200}, {1, 200}}, {{0, 200}, {1, 300}},
		{{1, -1}}, {{1, maxLatencyMS + 1}}, {{1, 200}, {math.MaxInt64, 300}}, {{3, 200}},
	} {
		value := Evidence{BindingSHA256: strings.Repeat("a", 64), Buckets: buckets, SampleCount: 2}
		if _, err := EvidenceSHA256(value); err == nil {
			t.Fatalf("invalid buckets accepted: %#v", buckets)
		}
	}
	policy, observation := fixture(t, []Bucket{{100, 800}})
	policyJSON, _ := canonicalInputs(t, policy, observation)
	observation.EvidenceSHA256 = nil
	broken, _ := json.Marshal(observation)
	expectBuildError(t, policyJSON, broken, observation.ObservedAtMS, "exact aggregate evidence or explicit absence")
}

func TestReplayRejectsResealedPromotionAndComparisonTimeDrift(t *testing.T) {
	policy, observation := fixture(t, []Bucket{{100, 800}})
	policyJSON, observationJSON := canonicalInputs(t, policy, observation)
	when := observation.ObservedAtMS
	raw, value := buildReport(t, policyJSON, observationJSON, when)
	value.ChangeStatus, value.Authorization, value.ExperimentStatus = "proposed", "allowed", "verified"
	forged, err := sealReport(value)
	if err != nil || Replay(forged, policyJSON, observationJSON, when) == nil {
		t.Fatalf("resealing must not turn diagnosis into an authorized change: %v", err)
	}
	if Replay(raw, policyJSON, observationJSON, when+1) == nil || Replay(nil, policyJSON, observationJSON, when) == nil {
		t.Fatal("replay accepted different time or absent expected bytes")
	}
}

func expectBuildError(t *testing.T, policy, observation []byte, asOf int64, message string) {
	t.Helper()
	raw, err := Build(policy, observation, asOf)
	if raw != nil || err == nil || !strings.Contains(err.Error(), message) ||
		strings.Contains(err.Error(), "private-query-fixture") {
		t.Fatalf("expected redacted rejection containing %q, got %q, %v", message, raw, err)
	}
}
