package planningconstraints

import (
	"slices"
	"strings"
	"testing"
)

func TestObligationsKnownFloorsAndDeclaredHazardAreIndependent(t *testing.T) {
	tests := []struct {
		level, profile, risk         string
		human, independent, separate []string
	}{
		{risk: "unknown"},
		{level: "L0", profile: "W0_direct", risk: "low"},
		{level: "L1", profile: "W1_standard", risk: "medium"},
		{level: "L2", profile: "W2_assured", risk: "low", human: []string{"workflow_policy_floor"}},
		{
			level: "L3", profile: "W3_systemic", risk: "unknown", human: []string{"workflow_policy_floor"},
			independent: []string{"materiality_floor"}, separate: []string{"materiality_floor"},
		},
		{
			level: "L4", profile: "W3_systemic", risk: "critical", human: []string{declaredHighRiskReason, "workflow_policy_floor"},
			independent: []string{declaredHighRiskReason, "materiality_floor"}, separate: []string{"materiality_floor"},
		},
		{risk: "high", human: []string{declaredHighRiskReason}, independent: []string{declaredHighRiskReason}},
		{level: "L1", profile: "W1_standard", risk: "critical", human: []string{declaredHighRiskReason}, independent: []string{declaredHighRiskReason}},
	}
	for _, tt := range tests {
		t.Run(tt.level+"/"+tt.risk, func(t *testing.T) {
			floor := obligationTestFloor(tt.level)
			reviewStatus := "undetermined"
			if len(tt.independent) != 0 {
				reviewStatus = "required_by_known_input"
			}
			got, err := projectObligations(floor, tt.risk, reviewStatus, "person-a", "person-b")
			if err != nil {
				t.Fatal(err)
			}
			if got.MinimumMateriality != tt.level || got.MinimumWorkflow != tt.profile || got.EffectiveMateriality != "unknown" ||
				got.HighestKnownRisk != tt.risk || got.Scope != "known_lower_bound_only" {
				t.Fatalf("promoted a declaration to a decision: %+v", got)
			}
			checkObligation(t, got.HumanApproval.Requirement, got.HumanApproval.Reasons, tt.human)
			checkObligation(t, got.IndependentRiskReview.Requirement, got.IndependentRiskReview.Reasons, tt.independent)
			if got.HumanApproval.EvidenceStatus != "not_evaluated" ||
				got.SeparationOfDuties != (separationEvidence{"unverified", obligationRequirement(tt.separate)}) {
				t.Fatalf("treated identities, human approval or separation as established: %+v", got)
			}
			if tt.level == "" && (len(got.RequiredReviewers)+len(got.RequiredWorkflows)+len(got.EngineeringGates)+len(got.ProofObligations)) != 0 {
				t.Fatalf("invented policy lists for undeclared floor: %+v", got)
			}
		})
	}
}

func TestObligationsCopiesAndSortsPolicySets(t *testing.T) {
	floor := obligationTestFloor("L4")
	result, err := projectObligations(floor, "low", "required_by_known_input", "same", "same")
	if err != nil {
		t.Fatal(err)
	}
	floor.MinimumWorkflow.RequiredWorkflows[0] = "changed-post-projection"
	if !slices.Equal(result.RequiredWorkflows, []string{"build", "design", "discover", "review"}) ||
		!slices.Equal(result.RequiredReviewers, []string{"architect", "qa", "reviewer"}) ||
		!slices.Equal(result.EngineeringGates, []string{"arch", "build", "lint", "test"}) ||
		!slices.Equal(result.ProofObligations, []string{"command_evidence", "review_verdict"}) {
		t.Fatalf("policy sets are not sorted or detached: %+v", result)
	}
	if result.SeparationOfDuties != (separationEvidence{"declared_identity_conflict", "required"}) {
		t.Fatalf("duplicate assessor/designer declaration was silently accepted: %+v", result.SeparationOfDuties)
	}
	if result.WorkflowPolicyProof != floor.WorkflowPolicyProof || result.BackendPolicyProof != floor.BackendPolicyProof {
		t.Fatalf("lost exact policy witnesses: %+v", result)
	}
}

func TestObligationsRejectsInvalidReplayProjection(t *testing.T) {
	badFloors := []func(*planningFloor){
		func(f *planningFloor) { f.EffectiveMateriality = "L4" },
		func(f *planningFloor) { f.WorkflowPolicyProof.Path = "different.yml" },
		func(f *planningFloor) { f.BackendPolicyProof.ContentSHA256 = strings.Repeat("F", 64) },
		func(f *planningFloor) { f.MinimumMateriality = "L5" },
		func(f *planningFloor) { f.MinimumMateriality = "" },
		func(f *planningFloor) { f.MinimumWorkflow = nil },
		func(f *planningFloor) { f.MinimumWorkflow.ID = "W0_direct" },
		func(f *planningFloor) { f.MinimumWorkflow.HumanGateRequired = false },
		func(f *planningFloor) { f.MinimumWorkflow.RequiredGates = []string{"G3"} },
		func(f *planningFloor) { f.MinimumWorkflow.RequiredGates = []string{"test", "test"} },
		func(f *planningFloor) { f.MinimumWorkflow.RequiredReviewers = []string{" reviewer"} },
	}
	for i, alter := range badFloors {
		floor := obligationTestFloor("L2")
		alter(&floor)
		if _, err := projectObligations(floor, "medium", "undetermined", "", ""); err == nil {
			t.Errorf("accepted malformed replayed floor #%d", i)
		}
	}
	for _, pair := range [][2]string{{"Critical", "undetermined"}, {"unknown", "required_by_known_input"}, {"high", "undetermined"}} {
		if _, err := projectObligations(obligationTestFloor("L0"), pair[0], pair[1], "", ""); err == nil {
			t.Errorf("accepted malformed replayed risk %v", pair)
		}
	}
}

func checkObligation(t *testing.T, requirement string, reasons, expected []string) {
	t.Helper()
	if reasons == nil || !slices.Equal(reasons, expected) || requirement != obligationRequirement(expected) {
		t.Fatalf("requirement %q with reasons %v; expected %v", requirement, reasons, expected)
	}
}

func obligationRequirement(reasons []string) string {
	if len(reasons) != 0 {
		return "required"
	}
	return "undetermined"
}

func obligationTestFloor(level string) planningFloor {
	digest := strings.Repeat("ab", 32)
	witness := func(path string) policyWitness {
		return policyWitness{Bytes: 10, ContentSHA256: digest, EntrySHA256: digest, Path: path, PathSHA256: digest}
	}
	result := planningFloor{
		BackendPolicyProof:   witness(".agent/engineering/backend-decision-gates.yml"),
		EffectiveMateriality: "unknown", MinimumMateriality: level,
		WorkflowPolicyProof: witness(".agent/engineering/workflow-profiles.yml"),
	}
	id, humanRequired, _ := expectedProfileFloor(level)
	if id != "" {
		result.MinimumWorkflow = &workflowFloor{
			ID: id, HumanGateRequired: humanRequired,
			ProofObligations:  []string{"review_verdict", "command_evidence"},
			RequiredGates:     []string{"lint", "test", "build", "arch"},
			RequiredReviewers: []string{"reviewer", "qa", "architect"},
			RequiredWorkflows: []string{"discover", "design", "review", "build"},
		}
	}
	return result
}
