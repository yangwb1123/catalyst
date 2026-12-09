package slowquerydiagnosis

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func Test800msAggregateProducesNonproductionDiagnosisOnly(t *testing.T) {
	policy, observation := fixture(t, []Bucket{{90, 100}, {5, 800}, {5, 1600}})
	policyJSON, observationJSON := canonicalInputs(t, policy, observation)
	asOf := observation.ObservedAtMS
	raw, value := buildReport(t, policyJSON, observationJSON, asOf)
	if value.Decision != decisionDiagnosis || value.P95MS == nil || *value.P95MS != 800 ||
		value.SampleCount == nil || *value.SampleCount != 100 || value.Diagnosis == nil {
		t.Fatalf("expected one scoped diagnostic proposal at p95=800 from 100 samples: %s", raw)
	}
	plan := value.Diagnosis
	if plan.Status != "unverified_hypotheses" || len(plan.Hypotheses) < 2 || len(plan.Options) < 2 ||
		plan.Counterfactual == "" || plan.Owner != policy.Owner ||
		plan.Experiment.Environment != "nonproduction_only" || plan.Experiment.TargetP95MS != policy.SLOMS ||
		len(plan.Experiment.AbortConditions) == 0 || len(plan.Experiment.Guardrails) == 0 ||
		len(plan.Experiment.Measurements) == 0 || plan.Experiment.Rollback == "" {
		t.Fatalf("diagnostic plan omitted a hypothesis, control, owner, guardrail, measurement or rollback: %#v", plan)
	}
	assertAuthorityNegative(t, raw, value)
	assertReportCanonicalAndSealed(t, raw, value.ReportSHA256)
	if value.Freshness != "within_declared_window_age" || value.Scope != observation.Scope || value.Window != observation.Window ||
		value.ObservedAtMS != observation.ObservedAtMS || value.AsOfMS != asOf ||
		value.ObservationSHA256 != externalDigest(observationDomain, observationJSON) ||
		value.PolicySHA256 != externalDigest(policyDomain, policyJSON) ||
		value.EvidenceSHA256 == nil || *value.EvidenceSHA256 != *observation.EvidenceSHA256 {
		t.Fatalf("selected observation, evidence, freshness or policy was not preserved: %s", raw)
	}
	if err := Replay(raw, policyJSON, observationJSON, asOf); err != nil {
		t.Fatal(err)
	}
}

func TestNoExperimentForUnsupportedOrNotAboveTargetObservations(t *testing.T) {
	for _, scenario := range []struct {
		name         string
		buckets      []Bucket
		mutate       func(Policy, *Observation) int64
		wantDecision string
		wantP95      *int64
	}{
		{"missing", nil, sameTime, decisionMissing, nil},
		{"insufficient", []Bucket{{49, 800}}, sameTime, decisionInsufficient, nil},
		{"at slo with one long outlier", []Bucket{{99, 200}, {1, 1600}}, sameTime, decisionWithinSLO, intPointer(200)},
		{"below slo", []Bucket{{100, 100}}, sameTime, decisionWithinSLO, intPointer(100)},
		{"expired at exact bound", []Bucket{{50, 800}}, func(policy Policy, obs *Observation) int64 {
			return obs.Window.EndMS + policy.MaxAgeMS
		}, decisionExpired, nil},
		{"delayed intake does not refresh old samples", []Bucket{{50, 800}}, func(policy Policy, obs *Observation) int64 {
			obs.ObservedAtMS = obs.Window.EndMS + policy.MaxAgeMS + 1
			return obs.ObservedAtMS
		}, decisionExpired, nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			policy, observation := fixture(t, scenario.buckets)
			when := scenario.mutate(policy, &observation)
			sealFixtureEvidence(t, &observation)
			policyJSON, observationJSON := canonicalInputs(t, policy, observation)
			raw, got := buildReport(t, policyJSON, observationJSON, when)
			if got.Decision != scenario.wantDecision || got.Diagnosis != nil || !matchingInt(got.P95MS, scenario.wantP95) {
				t.Fatalf("unexpected diagnostic result: %s", raw)
			}
			assertAuthorityNegative(t, raw, got)
		})
	}
}

func sameTime(_ Policy, value *Observation) int64 { return value.ObservedAtMS }

func intPointer(i int64) *int64 { return &i }

func matchingInt(a, b *int64) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func assertAuthorityNegative(t *testing.T, raw []byte, value report) {
	t.Helper()
	if value.Authorization != "none" || value.ChangeStatus != "not_proposed" ||
		value.ExperimentStatus != "not_performed" || value.RuntimeVerification != "not_performed" {
		t.Fatalf("diagnostic report implied authority, execution or a Change: %s", raw)
	}
	for _, forbidden := range []string{`"buckets":`, `"raw_query":`, `"sql":`, `"command":`, `"work_intent":`, `"change":`, `"index":`} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatalf("report materialized a private or executable field: %q", forbidden)
		}
	}
}

func assertReportCanonicalAndSealed(t *testing.T, raw []byte, reported string) {
	t.Helper()
	var node map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&node); err != nil {
		t.Fatal(err)
	}
	canonical, err := json.Marshal(node)
	if err != nil || !bytes.Equal(raw, canonical) {
		t.Fatal("report is not independently reproduced in canonical key order")
	}
	node["report_sha256"] = ""
	preimage, err := json.Marshal(node)
	if err != nil || externalDigest(reportDomain, preimage) != reported {
		t.Fatal("report seal does not cover the exact canonical preimage")
	}
}

func fixture(t *testing.T, buckets []Bucket) (Policy, Observation) {
	t.Helper()
	scope := Scope{DeploymentSHA256: strings.Repeat("a", 64), Environment: "production", ProjectID: "fixture-project",
		QueryFingerprint: strings.Repeat("b", 64), ServiceID: "fixture-service", Version: "v1.2.3"}
	policy := Policy{APIVersion: PolicyAPIVersion, MaxAgeMS: 1000, MinSampleCount: 50, Owner: "fixture-owner", Scope: scope, SLOMS: 200}
	policyHash, err := PolicySHA256(policy)
	if err != nil {
		t.Fatal(err)
	}
	value := Observation{Aggregation: Aggregation, APIVersion: ObservationAPIVersion, Metric: Metric, Unit: Unit,
		Sensitivity: Sensitivity, ObservedAtMS: 1_060_100, PolicySHA256: policyHash, Scope: scope,
		Window: Window{EndMS: 1_060_000, StartMS: 1_000_000}}
	if buckets != nil {
		evidence := Evidence{Buckets: buckets}
		for _, bucket := range buckets {
			evidence.SampleCount += bucket.Count
		}
		value.Evidence = &evidence
	}
	sealFixtureEvidence(t, &value)
	return policy, value
}

func sealFixtureEvidence(t *testing.T, observation *Observation) {
	t.Helper()
	if observation.Evidence == nil {
		return
	}
	binding, err := EvidenceBindingSHA256(observation.Scope, observation.Window, observation.ObservedAtMS)
	if err != nil {
		t.Fatal(err)
	}
	observation.Evidence.BindingSHA256 = binding
	hash, err := EvidenceSHA256(*observation.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	observation.EvidenceSHA256 = &hash
}

func canonicalInputs(t *testing.T, policy Policy, observation Observation) ([]byte, []byte) {
	t.Helper()
	policyJSON, err := CanonicalPolicyJSON(policy)
	if err != nil {
		t.Fatal(err)
	}
	observationJSON, err := CanonicalObservationJSON(observation)
	if err != nil {
		t.Fatal(err)
	}
	return policyJSON, observationJSON
}

func buildReport(t *testing.T, policy, observation []byte, asOf int64) ([]byte, report) {
	t.Helper()
	raw, err := Build(policy, observation, asOf)
	if err != nil {
		t.Fatal(err)
	}
	var value report
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatal(err)
	}
	return raw, value
}

func externalDigest(domain string, raw []byte) string {
	sum := sha256.Sum256(append([]byte(domain), raw...))
	return hex.EncodeToString(sum[:])
}
