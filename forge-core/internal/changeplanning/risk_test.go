package changeplanning

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestRiskOrdinalProductBoundaries(t *testing.T) {
	tests := []struct {
		likelihood int64
		impact     int64
		score      int64
		severity   string
	}{
		{1, 1, 1, "low"}, {1, 3, 3, "low"}, {1, 4, 4, "medium"},
		{3, 2, 6, "medium"}, {4, 2, 8, "high"}, {3, 3, 9, "high"},
		{3, 4, 12, "critical"}, {4, 4, 16, "critical"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d_by_%d", tt.likelihood, tt.impact), func(t *testing.T) {
			r, proofs := riskFixture()
			r.Hazards[0].Likelihood, r.Hazards[0].Impact = tt.likelihood, tt.impact
			got, err := projectRisk(r, proofs)
			if err != nil {
				t.Fatal(err)
			}
			h := got.Hazards[0]
			if h.Score == nil || *h.Score != tt.score || h.Likelihood != tt.likelihood || h.Impact != tt.impact ||
				h.KnownSeverityFloor != tt.severity || h.InherentSeverity != tt.severity || h.ResidualSeverity != tt.severity ||
				got.Status != "declared" || got.DeclarationStatus != "declared_unverified" ||
				got.HighestKnownSeverity != tt.severity || got.InherentSeverity != tt.severity || got.ResidualSeverity != tt.severity {
				t.Fatalf("wrong hazard score/band: %+v %+v", h, got)
			}
		})
	}
}

func TestRiskMixedUncertaintyKeepsStrongestFloor(t *testing.T) {
	r, proofs := riskFixture()
	r.Hazards = []HazardInput{riskHazardFixture("critical"), riskHazardFixture("low"), riskHazardFixture("unknown")}
	r.Hazards[0].Likelihood, r.Hazards[0].Impact = 4, 4
	r.Hazards[2].Impact = 0
	r.Hazards[2].InherentSeverityFloor = "medium"
	r.Hazards[2].UnknownReasons = []string{"impact_not_observed"}
	got, err := projectRisk(r, proofs)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "provisional" || got.HighestKnownSeverity != "critical" || got.InherentSeverity != "unknown" ||
		got.ResidualSeverity != "unknown" || got.Hazards[2].Score != nil ||
		got.Hazards[2].KnownSeverityFloor != "medium" || got.Hazards[2].ResidualSeverity != "unknown" {
		t.Fatalf("uncertainty obscured or diluted a known floor: %+v", got)
	}
	r.Hazards[2].UnknownReasons[0] = "modified_after_projection"
	if got.Hazards[2].UnknownReasons[0] != "impact_not_observed" {
		t.Fatal("projection aliases caller-supplied unknowns")
	}
	encoded, err := json.Marshal(got.Hazards[2])
	if err != nil || !strings.Contains(string(encoded), `"score":null`) {
		t.Fatalf("unknown score not represented by null: %s (%v)", encoded, err)
	}
}

func TestRiskDeclaredFloorOnlyIncreasesSeverity(t *testing.T) {
	tests := []struct {
		floor   string
		reasons []string
		level   string
	}{
		{"low", nil, "medium"}, {"critical", nil, "critical"}, {"critical", []string{"exposure_uncertain"}, "unknown"},
	}
	for _, tt := range tests {
		r, proofs := riskFixture()
		r.Hazards[0].Impact = 4
		r.Hazards[0].InherentSeverityFloor = tt.floor
		r.Hazards[0].UnknownReasons = tt.reasons
		got, err := projectRisk(r, proofs)
		if err != nil {
			t.Fatal(err)
		}
		floor := tt.level
		if tt.level == "unknown" {
			floor = tt.floor
		}
		h := got.Hazards[0]
		if h.Score == nil || *h.Score != 4 || h.InherentSeverity != tt.level || h.InherentSeverityFloor != tt.floor ||
			h.KnownSeverityFloor != floor || got.HighestKnownSeverity != floor {
			t.Fatalf("floor must only raise the independently declared product band: %+v", h)
		}
	}
}

func TestRiskNoHazardsDoesNotImplyLowOrComplete(t *testing.T) {
	r, proofs := riskFixture()
	r.Hazards = nil
	got, err := projectRisk(r, proofs)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hazards == nil || got.Status != "provisional" || got.HighestKnownSeverity != "unknown" ||
		got.InherentSeverity != "unknown" || got.ResidualSeverity != "unknown" {
		t.Fatalf("missing hazards are not a declaration of no risk: %+v", got)
	}
}

func TestRiskMitigationNeverDiscountsOrAccepts(t *testing.T) {
	r, proofs := riskFixture()
	r.Hazards[0].Likelihood, r.Hazards[0].Impact = 4, 4
	mitigation := &RiskMitigationInput{Owner: "team safety", Target: "reduce residual to low", DueTrigger: "before rollout", EvidencePath: "evidence/mitigation"}
	r.Hazards[0].Mitigation = mitigation
	got, err := projectRisk(r, proofs)
	if err != nil {
		t.Fatal(err)
	}
	h := got.Hazards[0]
	m := h.Mitigation
	if h.ResidualSeverity != "critical" || got.ResidualSeverity != "critical" || got.MitigationApplied ||
		got.AcceptanceStatus != "not_evaluated" || m == nil || m.Status != "proposed" || m.ValidationStatus != "not_evaluated" ||
		m.Evidence == nil || *m.Evidence != proofs[mitigation.EvidencePath] || m.Owner != mitigation.Owner ||
		m.DueTrigger != mitigation.DueTrigger || m.Target != mitigation.Target {
		t.Fatalf("declared mitigation bytes are not current evidence or acceptance: %+v %+v", h, got)
	}
	r.Hazards[0].Mitigation = &RiskMitigationInput{Target: "add detection"}
	got, err = projectRisk(r, proofs)
	if err != nil || got.Hazards[0].Mitigation.Status != "proposed" || got.Hazards[0].Mitigation.Evidence != nil {
		t.Fatalf("incomplete mitigation is proposal only: %+v (%v)", got, err)
	}
}

func TestRiskThresholdBoundariesAndStrictOrdering(t *testing.T) {
	for _, bands := range []RiskBands{
		{MediumAt: 2, HighAt: 3, CriticalAt: 4}, {MediumAt: 14, HighAt: 15, CriticalAt: 16},
	} {
		r, proofs := riskFixture()
		r.Bands = bands
		if got, err := projectRisk(r, proofs); err != nil || got.Bands != bands {
			t.Fatalf("rejected bounded declared thresholds: %+v (%v)", bands, err)
		}
	}
	for _, bands := range []RiskBands{
		{}, {MediumAt: 1, HighAt: 8, CriticalAt: 12}, {MediumAt: 4, HighAt: 4, CriticalAt: 12},
		{MediumAt: 4, HighAt: 12, CriticalAt: 12}, {MediumAt: 4, HighAt: 12, CriticalAt: 10},
		{MediumAt: 4, HighAt: 8, CriticalAt: 17},
	} {
		r, proofs := riskFixture()
		r.Bands = bands
		if _, err := projectRisk(r, proofs); err == nil {
			t.Fatalf("accepted invalid thresholds: %+v", bands)
		}
	}
}

func TestRiskRejectsDetachedOrEmptyEvidence(t *testing.T) {
	r, proofs := riskFixture()
	got, err := projectRisk(r, proofs)
	if err != nil || got.PolicyBasis != proofs[r.PolicyBasisPath] || got.Hazards[0].Basis != proofs[r.Hazards[0].BasisPath] {
		t.Fatalf("assessment did not retain exact witnesses: %+v (%v)", got, err)
	}
	for _, path := range []string{"evidence/rules", "evidence/scenario", "evidence/mitigation"} {
		t.Run(path, func(t *testing.T) {
			r, proofs := riskFixture()
			r.Hazards[0].Mitigation = &RiskMitigationInput{EvidencePath: "evidence/mitigation"}
			proof := proofs[path]
			delete(proofs, path)
			if _, err := projectRisk(r, proofs); err == nil {
				t.Fatal("accepted source path without a captured witness")
			}
			proofs[path] = Witness{Path: path}
			if _, err := projectRisk(r, proofs); err == nil {
				t.Fatal("accepted empty source content as a basis")
			}
			proof.Path = "evidence/different-path"
			proofs[path] = proof
			if _, err := projectRisk(r, proofs); err == nil {
				t.Fatal("accepted witness for a different exact path")
			}
		})
	}
}

func TestRiskRejectsInvalidHazardInput(t *testing.T) {
	tests := map[string]func(*HazardInput){
		"invalid ID":        func(h *HazardInput) { h.ID = "not a label" },
		"negative ordinal":  func(h *HazardInput) { h.Likelihood = -1 },
		"large ordinal":     func(h *HazardInput) { h.Impact = 5 },
		"no unknown reason": func(h *HazardInput) { h.Likelihood = 0 },
		"repeated reason":   func(h *HazardInput) { h.UnknownReasons = []string{"unknown", "unknown"} },
		"unsorted reasons":  func(h *HazardInput) { h.UnknownReasons = []string{"z", "a"} },
		"bad reason":        func(h *HazardInput) { h.UnknownReasons = []string{"free text"} },
		"bad floor":         func(h *HazardInput) { h.InherentSeverityFloor = "unknown" },
		"blank scenario":    func(h *HazardInput) { h.Scenario = " " },
		"control in owner":  func(h *HazardInput) { h.RiskOwner = "operator\nother" },
		"large scenario":    func(h *HazardInput) { h.Scenario = strings.Repeat("x", 1025) },
		"missing data":      func(h *HazardInput) { h.SecurityPrivacyData = "" },
		"bad mitigation":    func(h *HazardInput) { h.Mitigation = &RiskMitigationInput{Owner: "\t"} },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			r, proofs := riskFixture()
			change(&r.Hazards[0])
			if _, err := projectRisk(r, proofs); err == nil {
				t.Fatal("accepted invalid hazard declaration")
			}
		})
	}
}

func TestRiskRequiresBoundedHazardSetSortedByUniqueID(t *testing.T) {
	r, proofs := riskFixture()
	for _, hazards := range [][]HazardInput{
		{riskHazardFixture("z"), riskHazardFixture("a")},
		{riskHazardFixture("same"), riskHazardFixture("same")},
		make([]HazardInput, maxRiskHazards+1),
	} {
		r.Hazards = hazards
		if _, err := projectRisk(r, proofs); err == nil {
			t.Fatal("accepted unordered, duplicate or excessive hazard declarations")
		}
	}
}

func riskFixture() (RiskRequest, map[string]Witness) {
	proofs := make(map[string]Witness, 3)
	for _, path := range []string{"evidence/rules", "evidence/scenario", "evidence/mitigation"} {
		proofs[path] = Witness{Bytes: 17, Path: path, ContentSHA256: rawDigest([]byte("fixture " + path))}
	}
	return RiskRequest{
		Bands:   RiskBands{MediumAt: 4, HighAt: 8, CriticalAt: 12},
		Hazards: []HazardInput{riskHazardFixture("hazard")}, PolicyBasisPath: "evidence/rules",
	}, proofs
}

func riskHazardFixture(id string) HazardInput {
	return HazardInput{
		ID: id, BasisPath: "evidence/scenario", Scenario: "Service becomes temporarily unavailable",
		Likelihood: 1, Impact: 1, BlastRadius: "one local environment", Reversibility: "roll back",
		Exposure: "integration traffic", Detectability: "probe", SecurityPrivacyData: "synthetic records",
		RiskOwner: "team service",
	}
}
