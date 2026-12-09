package changeplanning

import (
	"math"
	"strings"
	"testing"
)

func costTestRequest() (CostRequest, map[string]Witness) {
	request := CostRequest{
		BandThresholds: CandidateBands{MediumAt: 10, HighAt: 20, CriticalAt: 30},
		HorizonDays:    30, PolicyBasisPath: "calibration.txt",
	}
	for _, category := range []string{
		"cross_team_coordination", "future_maintenance", "implementation", "migration_backfill",
		"operations_support", "rollout_rollback", "test_review",
	} {
		request.Items = append(request.Items, CostInput{
			Basis: "No activity in the declared horizon", BasisPath: "scope.txt", Category: category,
			Status: "declared_not_applicable", Confidence: "not_applicable",
		})
	}
	return request, map[string]Witness{
		"calibration.txt": {Path: "calibration.txt", Bytes: 5},
		"range.txt":       {Path: "range.txt", Bytes: 7},
		"scope.txt":       {Path: "scope.txt", Bytes: 9},
	}
}

func costTestEstimate(category string, min, max int64) CostInput {
	return CostInput{
		Basis: "Two comparable changes", BasisPath: "range.txt", Category: category, Status: "estimated",
		Confidence: "medium", MinMinutes: &min, MaxMinutes: &max,
	}
}

func TestCostUsesUpperBoundsAndInclusiveCutoffs(t *testing.T) {
	for _, tc := range []struct {
		max  int64
		band string
	}{{0, "low"}, {9, "low"}, {10, "medium"}, {19, "medium"}, {20, "high"}, {29, "high"}, {30, "critical"}, {math.MaxInt64, "critical"}} {
		request, proofs := costTestRequest()
		request.Items[2] = costTestEstimate("implementation", 0, tc.max)
		got, err := projectCost(request, proofs)
		if err != nil {
			t.Fatal(err)
		}
		wantRange := costRange{MaxMinutes: tc.max}
		if got.Band != tc.band || got.Total == nil || *got.Total != wantRange || got.KnownSubtotal != wantRange || got.Status != "declared" {
			t.Fatalf("max=%d: expected %s and range %+v, got %+v", tc.max, tc.band, wantRange, got)
		}
		if got.Items[2].Band != tc.band || got.Items[2].Source == nil || got.Items[2].Source.Path != "range.txt" {
			t.Fatalf("max=%d: item band or source lost: %+v", tc.max, got.Items[2])
		}
		if got.HorizonDays != 30 || got.PolicyBasis.Path != "calibration.txt" || got.Unit != "person_minutes" || got.BandPolicyStatus != "caller_declared" {
			t.Fatalf("lost declared policy provenance: %+v", got)
		}
	}
}

func TestCostSubtotalsDoNotTurnUnknownOrInapplicableIntoZeros(t *testing.T) {
	request, proofs := costTestRequest()
	got, err := projectCost(request, proofs)
	if err != nil || got.Status != "declared_not_applicable" || got.Band != "not_applicable" || got.Total != nil || got.EstimatedItems != 0 {
		t.Fatalf("unexpected all-not-applicable projection: got=%+v err=%v", got, err)
	}
	request.Items[0] = CostInput{
		Category: "cross_team_coordination", Status: "unknown", Confidence: "unknown", Unknowns: []string{"missing_cost_inputs"},
	}
	request.Items[1] = costTestEstimate("future_maintenance", 3, 8)
	request.Items[2] = costTestEstimate("implementation", 4, 12)
	got, err = projectCost(request, proofs)
	if err != nil || got.Status != "unknown" || got.Band != "unknown" || got.Total != nil || got.EstimatedItems != 2 {
		t.Fatalf("unexpected unknown projection: got=%+v err=%v", got, err)
	}
	if got.KnownSubtotal != (costRange{MaxMinutes: 20, MinMinutes: 7}) || got.Items[0].Range != nil || got.Items[0].Source != nil {
		t.Fatalf("unexpected subtotal or unknown evidence: %+v", got)
	}
	request.Items[0].Unknowns[0] = "changed_after_projecting"
	if got.Items[0].Unknowns[0] != "missing_cost_inputs" {
		t.Fatal("output aliases caller input")
	}
}

func TestCostBandUsesSumNotMaximumItem(t *testing.T) {
	request, proofs := costTestRequest()
	request.Items[1] = costTestEstimate("future_maintenance", 3, 8)
	request.Items[2] = costTestEstimate("implementation", 4, 12)
	got, err := projectCost(request, proofs)
	if err != nil || got.Total == nil || *got.Total != (costRange{MaxMinutes: 20, MinMinutes: 7}) || got.Band != "high" {
		t.Fatalf("expected high for summed ranges: got=%+v err=%v", got, err)
	}
	if got.Items[1].Band != "low" || got.Items[2].Band != "medium" || got.Items[3].Band != "not_applicable" {
		t.Fatalf("unexpected per-category bands: %+v", got.Items)
	}
}

func TestCostRejectsMalformedPolicyAndRows(t *testing.T) {
	cases := []struct {
		name   string
		change func(*CostRequest, map[string]Witness)
	}{
		{"missing_category", func(r *CostRequest, _ map[string]Witness) { r.Items = r.Items[:6] }},
		{"out_of_order_category", func(r *CostRequest, _ map[string]Witness) { r.Items[0], r.Items[1] = r.Items[1], r.Items[0] }},
		{"overlong_horizon", func(r *CostRequest, _ map[string]Witness) { r.HorizonDays = 36501 }},
		{"unbounded_horizon", func(r *CostRequest, _ map[string]Witness) { r.HorizonDays = 0 }},
		{"equal_cutoff", func(r *CostRequest, _ map[string]Witness) { r.BandThresholds.HighAt = r.BandThresholds.MediumAt }},
		{"nonpositive_cutoff", func(r *CostRequest, _ map[string]Witness) { r.BandThresholds.MediumAt = 0 }},
		{"unknown_policy_source", func(_ *CostRequest, p map[string]Witness) { delete(p, "calibration.txt") }},
		{"empty_policy_source", func(_ *CostRequest, p map[string]Witness) { p["calibration.txt"] = Witness{Path: "calibration.txt"} }},
		{"unknown_range_source", func(_ *CostRequest, p map[string]Witness) { delete(p, "range.txt") }},
		{"blank_basis", func(r *CostRequest, _ map[string]Witness) { r.Items[2].Basis = "" }},
		{"whitespace_basis", func(r *CostRequest, _ map[string]Witness) { r.Items[2].Basis = "\u00a0 " }},
		{"oversize_basis", func(r *CostRequest, _ map[string]Witness) { r.Items[2].Basis = strings.Repeat("a", 513) }},
		{"unscored_estimate", func(r *CostRequest, _ map[string]Witness) { r.Items[2].Confidence = "unknown" }},
		{"unordered_range", func(r *CostRequest, _ map[string]Witness) { *r.Items[2].MinMinutes = 31 }},
		{"negative_range", func(r *CostRequest, _ map[string]Witness) { *r.Items[2].MinMinutes = -1 }},
		{"incomplete_range", func(r *CostRequest, _ map[string]Witness) { r.Items[2].MaxMinutes = nil }},
		{"range_not_applicable", func(r *CostRequest, _ map[string]Witness) { r.Items[1].MinMinutes = r.Items[2].MinMinutes }},
		{"missing_rationale", func(r *CostRequest, _ map[string]Witness) { r.Items[1].Basis = "" }},
		{"unrecognized_status", func(r *CostRequest, _ map[string]Witness) { r.Items[1].Status = "incomparable" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request, proofs := costTestRequest()
			request.Items[2] = costTestEstimate("implementation", 3, 30)
			tc.change(&request, proofs)
			if _, err := projectCost(request, proofs); err == nil {
				t.Fatal("malformed cost declaration accepted")
			}
		})
	}
}

func TestCostRejectsUnknownWithoutOrderedReasons(t *testing.T) {
	for _, reasons := range [][]string{nil, {"z_missing", "a_missing"}, {"missing", "missing"}, {"not a label"}} {
		request, proofs := costTestRequest()
		request.Items[0] = CostInput{Category: "cross_team_coordination", Status: "unknown", Confidence: "unknown", Unknowns: reasons}
		if _, err := projectCost(request, proofs); err == nil {
			t.Fatalf("accepted malformed reason list: %q", reasons)
		}
	}
}

func TestCostUnknownEvidenceDoesNotSubstituteForARange(t *testing.T) {
	request, proofs := costTestRequest()
	request.Items[0] = CostInput{
		Basis: "Sample lacked sufficient precision", BasisPath: "range.txt", Category: "cross_team_coordination",
		Status: "unknown", Confidence: "unknown", Unknowns: []string{"insufficient_precision", "unverified_scope"},
	}
	got, err := projectCost(request, proofs)
	if err != nil || got.Total != nil || got.Band != "unknown" || got.Items[0].Source == nil || got.Items[0].Range != nil {
		t.Fatalf("unexpected evidenced unknown projection: got=%+v err=%v", got, err)
	}
	request.Items[0].BasisPath = ""
	if _, err := projectCost(request, proofs); err == nil {
		t.Fatal("accepted detached unknown basis")
	}
	request.Items[0].BasisPath = "range.txt"
	zero := int64(0)
	request.Items[0].MinMinutes, request.Items[0].MaxMinutes = &zero, &zero
	if _, err := projectCost(request, proofs); err == nil {
		t.Fatal("accepted range for unknown cost")
	}
}

func TestCostRejectsSumOverflowEvenForUnknownTotal(t *testing.T) {
	request, proofs := costTestRequest()
	request.Items[0] = CostInput{
		Category: "cross_team_coordination", Status: "unknown", Confidence: "unknown", Unknowns: []string{"missing_cost_inputs"},
	}
	request.Items[1] = costTestEstimate("future_maintenance", 0, math.MaxInt64)
	request.Items[2] = costTestEstimate("implementation", 0, 1)
	if _, err := projectCost(request, proofs); err == nil || !strings.Contains(err.Error(), "exceeds signed 64-bit range") {
		t.Fatalf("expected checked subtotal overflow, got %v", err)
	}
}
