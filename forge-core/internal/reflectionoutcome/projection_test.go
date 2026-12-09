package reflectionoutcome

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestComparableOutcomeStaysDescriptiveAndCannotPromoteLearning(t *testing.T) {
	in := sampleRequest()
	raw, encoded, result := buildFixture(t, in)
	if result.ComparisonStatus != "descriptive_change_only" || result.DeclaredDelta == nil ||
		*result.DeclaredDelta != -100 || len(result.Reasons) != 0 ||
		result.ComparisonMetric == nil || *result.ComparisonMetric != (measurementScope{"p95", "request-latency", "milliseconds"}) ||
		result.CurrentSHA256 == nil || result.BaselineSHA256 == nil || *result.CurrentSHA256 == *result.BaselineSHA256 {
		t.Fatalf("invalid bounded descriptive comparison: %+v", result)
	}
	assertSeal(t, encoded)
	result.CausalStatus = "established"
	result.LearningPromotion = true
	forged, err := sealReport(result)
	if err != nil || Replay(forged, raw) == nil {
		t.Fatal("resealed causal or promotion fabrication passed replay")
	}
	in.Current.ObservedAtMS++
	if Replay(encoded, encodeFixture(t, in)) == nil {
		t.Fatal("changed binding time retained old result identity")
	}
}

func TestDelayedConfoundedAndPartialObservationsProduceNoDelta(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Request)
		want   []string
	}{
		{"delayed ingestion", func(r *Request) { r.Current.ObservedAtMS = 1501 }, []string{"current_observation_delayed"}},
		{"late observation window", func(r *Request) {
			r.Current.WindowStartMS, r.Current.WindowEndMS, r.Current.ObservedAtMS = 1440, 1540, 1580
		}, []string{"current_observation_delayed"}},
		{"confounding and delay", func(r *Request) {
			r.Baseline.Confounding, r.Baseline.ConfounderRefs = "declared_present", []string{"traffic-mix"}
			r.Current.ObservedAtMS = 1501
		}, []string{"baseline_declared_confounders", "current_observation_delayed"}},
		{"late recorded baseline", func(r *Request) { r.Baseline.ObservedAtMS = 1001 }, []string{"baseline_recorded_after_release"}},
		{"stale comparison baseline", func(r *Request) {
			r.Baseline.WindowStartMS, r.Baseline.WindowEndMS, r.Baseline.ObservedAtMS = 300, 400, 420
		}, []string{"baseline_outside_comparison_age"}},
		{"unassessed confounding", func(r *Request) { r.Current.Confounding = "not_assessed" }, []string{"current_confounding_not_assessed"}},
		{"limited samples and coverage", func(r *Request) {
			r.Current.SampleCount, r.Current.Coverage = 2, "partial"
		}, []string{"current_insufficient_samples", "current_quality_or_coverage_incomplete"}},
		{"different metric", func(r *Request) { r.Current.MetricID = "request-rate" }, []string{"metric_aggregation_or_unit_differs"}},
		{"shared evidence", func(r *Request) { r.Current.EvidenceSHA256 = r.Baseline.EvidenceSHA256 }, []string{"same_declared_evidence_ref_across_windows"}},
		{"missing after due", func(r *Request) { r.Current = nil }, []string{"current_observation_overdue", "current_unobserved"}},
		{"missing before due", func(r *Request) { r.Current, r.AsOfUnixMS = nil, 1500 }, []string{"current_unobserved"}},
		{"neither", func(r *Request) { r.Current, r.Baseline = nil, nil },
			[]string{"baseline_unobserved", "current_observation_overdue", "current_unobserved"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sampleRequest()
			tc.mutate(&in)
			_, _, report := buildFixture(t, in)
			if report.ComparisonStatus != "not_comparable" || report.ComparisonMetric != nil || report.DeclaredDelta != nil || !slices.Equal(report.Reasons, tc.want) {
				t.Fatalf("invalid observation became a delta or lost reasons: %+v", report)
			}
		})
	}
}

func TestOutcomeRejectsScopeTimeIdentityAndNonCanonicalInputs(t *testing.T) {
	for _, mutate := range []func(*Request){
		func(r *Request) { r.Current.Binding.TransactionSHA256 = strings.Repeat("b", 64) },
		func(r *Request) { r.Current.WindowStartMS = 999 },
		func(r *Request) { r.Current.ObservedAtMS = r.AsOfUnixMS + 1 },
		func(r *Request) { r.Baseline.Binding.ServiceID = "another-service" },
		func(r *Request) { r.Baseline.Binding.DeploymentSHA256 = r.Binding.DeploymentSHA256 },
		func(r *Request) { r.Current.ConfounderRefs = []string{"undisclosed-mismatch"} },
		func(r *Request) {
			r.Current.Confounding, r.Current.ConfounderRefs = "declared_present", []string{"a", "a"}
		},
		func(r *Request) { r.Current.Value = 1_000_000_000_001 },
		func(r *Request) { r.Current.Value = -1 },
		func(r *Request) { r.Current.Aggregation = "ratio_micros" },
		func(r *Request) { r.Policy.MaximumObservationLagMS = maxHorizon + 1 },
	} {
		in := sampleRequest()
		mutate(&in)
		raw, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if report, err := Build(raw); err == nil || report != nil {
			t.Fatal("invalid outcome scope, time, or declaration was accepted")
		}
	}
	raw := encodeFixture(t, sampleRequest())
	suffix := append(bytes.Clone(raw), '\n')
	unknown := append(bytes.Clone(bytes.TrimSuffix(raw, []byte("}"))), []byte(`,"causal_status":"established"}`)...)
	duplicate := append([]byte(`{"as_of_unix_ms":3000,`), raw[1:]...)
	for _, malformed := range [][]byte{suffix, unknown, duplicate, bytes.Repeat([]byte{' '}, maxRequest+1)} {
		if report, err := Build(malformed); err == nil || report != nil {
			t.Fatal("noncanonical, oversize, or authority-shape input passed")
		}
	}
}

func sampleRequest() Request {
	d := strings.Repeat("a", 64)
	current := Binding{ArtifactSHA256: d, ChangeID: "change-new", ContextSHA256: d, DecisionCapsuleSHA256: d,
		DeploymentSHA256: d, ProjectID: "project", ReleaseID: "v2", ServiceID: "checkout",
		TaskID: "task-new", TransactionSHA256: d}
	baseline := current
	baseline.ReleaseID, baseline.DeploymentSHA256 = "v1", strings.Repeat("b", 64)
	in := Request{APIVersion: RequestAPI, Canonicalization: Canonicalization, Binding: current,
		AsOfUnixMS: 3000, ReleasedAtUnixMS: 1000,
		Policy: Policy{MaximumBaselineAgeMS: 500, MaximumObservationLagMS: 500, MinimumSamples: 10, WindowDurationMS: 100}}
	in.Baseline = &Observation{Binding: baseline, MetricID: "request-latency", Unit: "milliseconds", Aggregation: "p95",
		Coverage: "complete", DataQuality: "usable", Confounding: "declared_none", ConfounderRefs: []string{},
		EvidenceSHA256: strings.Repeat("c", 64), ObservedAtMS: 820, WindowStartMS: 700, WindowEndMS: 800, SampleCount: 100, Value: 450}
	next := *in.Baseline
	next.Binding, next.EvidenceSHA256 = current, strings.Repeat("d", 64)
	next.WindowStartMS, next.WindowEndMS, next.ObservedAtMS, next.Value = 1050, 1150, 1170, 350
	in.Current = &next
	return in
}

func encodeFixture(t *testing.T, in Request) []byte {
	t.Helper()
	raw, err := CanonicalRequestJSON(in)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func buildFixture(t *testing.T, in Request) ([]byte, []byte, assessment) {
	t.Helper()
	raw := encodeFixture(t, in)
	wire, err := Build(raw)
	if err != nil || Replay(wire, raw) != nil {
		t.Fatalf("exact outcome or replay: %v", err)
	}
	var result assessment
	if err := json.Unmarshal(wire, &result); err != nil || result.CausalStatus != "not_established" ||
		result.Authorization != "none" || result.LearningPromotion || result.EvidenceStatus != "declared_provenance_not_verified" {
		t.Fatalf("operation claimed evidence authority, causal effect or learning promotion: %s", wire)
	}
	return raw, wire, result
}

func assertSeal(t *testing.T, raw []byte) {
	t.Helper()
	var detached map[string]any
	if err := json.Unmarshal(raw, &detached); err != nil {
		t.Fatal(err)
	}
	reconstructed, err := json.Marshal(detached)
	if err != nil || !bytes.Equal(reconstructed, raw) {
		t.Fatal("expected independent map-sorted canonical report bytes")
	}
	exact := detached["report_sha256"]
	detached["report_sha256"] = ""
	preimage, err := json.Marshal(detached)
	if err != nil || domainSHA(assessmentDomain, preimage) != exact {
		t.Fatal("canonical comparison does not yield its stored seal")
	}
}
