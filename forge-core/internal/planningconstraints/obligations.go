package planningconstraints

import (
	"fmt"
	"slices"
	"strings"

	"forgeos/forge-core/internal/materiality"
)

// planningFloor is decoded only from a fresh internal changeplanning replay.
type planningFloor struct {
	BackendPolicyProof   policyWitness  `json:"backend_policy_proof"`
	EffectiveMateriality string         `json:"effective_materiality"`
	MinimumMateriality   string         `json:"minimum_materiality,omitempty"`
	MinimumWorkflow      *workflowFloor `json:"minimum_workflow,omitempty"`
	WorkflowPolicyProof  policyWitness  `json:"workflow_policy_proof"`
}

type policyWitness struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type workflowFloor struct {
	HumanGateRequired bool     `json:"human_gate_required"`
	ID                string   `json:"id"`
	ProofObligations  []string `json:"proof_obligations"`
	RequiredGates     []string `json:"required_gates"`
	RequiredReviewers []string `json:"required_reviewers"`
	RequiredWorkflows []string `json:"required_workflows"`
}

type obligationEvidence struct {
	BackendPolicyProof    policyWitness       `json:"backend_policy_proof"`
	EffectiveMateriality  string              `json:"effective_materiality"`
	EngineeringGates      []string            `json:"engineering_gates"`
	EventConsumerProof    *eventConsumerProof `json:"event_consumer_proof,omitempty"`
	HighestKnownRisk      string              `json:"highest_known_risk"`
	HumanApproval         humanObligation     `json:"human_approval"`
	IndependentRiskReview reviewObligation    `json:"independent_risk_review"`
	MinimumMateriality    string              `json:"minimum_materiality"`
	MinimumWorkflow       string              `json:"minimum_workflow"`
	ProofObligations      []string            `json:"proof_obligations"`
	RequiredReviewers     []string            `json:"required_reviewers"`
	RequiredWorkflows     []string            `json:"required_workflows"`
	Scope                 string              `json:"scope"`
	SeparationOfDuties    separationEvidence  `json:"separation_of_duties"`
	WorkflowPolicyProof   policyWitness       `json:"workflow_policy_proof"`
}

type humanObligation struct {
	EvidenceStatus string   `json:"evidence_status"`
	Reasons        []string `json:"reasons"`
	Requirement    string   `json:"requirement"`
}

type reviewObligation struct {
	Reasons     []string `json:"reasons"`
	Requirement string   `json:"requirement"`
}

type separationEvidence struct {
	IdentityStatus string `json:"identity_status"`
	Requirement    string `json:"requirement"`
}

const declaredHighRiskReason = "declared_high_or_critical_hazard"

// projectObligations projects lower bounds, not exhaustive or satisfied
// requirements. A risk declaration can add review but cannot choose a profile.
func projectObligations(floor planningFloor, knownRisk, riskReview, assessorRef, designerRef string) (obligationEvidence, error) {
	if err := validatePlanningFloor(floor); err != nil {
		return obligationEvidence{}, err
	}
	highRisk, err := isDeclaredHighRisk(knownRisk)
	if err != nil {
		return obligationEvidence{}, err
	}
	strictFloor := materiality.RequiresStrictReview(floor.MinimumMateriality)
	if !matchesRiskReview(riskReview, highRisk || strictFloor) {
		return obligationEvidence{}, fmt.Errorf("independent review disagrees with replayed risk and materiality floors")
	}
	human := reasonsForObligation(highRisk, floor.MinimumWorkflow != nil && floor.MinimumWorkflow.HumanGateRequired, "workflow_policy_floor")
	independent := reasonsForObligation(highRisk, strictFloor, "materiality_floor")
	result := obligationEvidence{
		BackendPolicyProof: floor.BackendPolicyProof, EffectiveMateriality: "unknown",
		HighestKnownRisk: knownRisk, MinimumMateriality: floor.MinimumMateriality,
		HumanApproval:         humanObligation{EvidenceStatus: "not_evaluated", Reasons: human.Reasons, Requirement: human.Requirement},
		IndependentRiskReview: independent, Scope: "known_lower_bound_only",
		SeparationOfDuties:  assessorSeparation(strictFloor, assessorRef, designerRef),
		WorkflowPolicyProof: floor.WorkflowPolicyProof,
	}
	result.copyWorkflowFloor(floor.MinimumWorkflow)
	return result, nil
}

func isDeclaredHighRisk(severity string) (bool, error) {
	switch severity {
	case "high", "critical":
		return true, nil
	case "unknown", "low", "medium":
		return false, nil
	default:
		return false, fmt.Errorf("replayed planning risk has an unknown severity spelling")
	}
}

func matchesRiskReview(report string, required bool) bool {
	if required {
		return report == "required_by_known_input"
	}
	return report == "undetermined"
}

func reasonsForObligation(hazard, floor bool, floorReason string) reviewObligation {
	result := reviewObligation{Reasons: []string{}, Requirement: "undetermined"}
	if hazard {
		result.Reasons = append(result.Reasons, declaredHighRiskReason)
	}
	if floor {
		result.Reasons = append(result.Reasons, floorReason)
	}
	if len(result.Reasons) != 0 {
		result.Requirement = "required"
	}
	return result
}

func assessorSeparation(strictFloor bool, assessor, designer string) separationEvidence {
	result := separationEvidence{IdentityStatus: "unverified", Requirement: "undetermined"}
	if strictFloor {
		result.Requirement = "required"
	}
	if assessor != "" && assessor == designer {
		result.IdentityStatus = "declared_identity_conflict"
	}
	return result
}

// Policy lists are sets of minimum obligations, not execution order. Preserve
// neither authored scheduling implications nor mutable backing arrays.
func (e *obligationEvidence) copyWorkflowFloor(profile *workflowFloor) {
	if profile == nil {
		profile = &workflowFloor{}
	}
	e.MinimumWorkflow = profile.ID
	e.EngineeringGates = sortedPolicyNames(profile.RequiredGates)
	e.ProofObligations = sortedPolicyNames(profile.ProofObligations)
	e.RequiredReviewers = sortedPolicyNames(profile.RequiredReviewers)
	e.RequiredWorkflows = sortedPolicyNames(profile.RequiredWorkflows)
}

func sortedPolicyNames(names []string) []string {
	result := append(make([]string, 0, len(names)), names...)
	slices.Sort(result)
	return result
}

func validatePlanningFloor(floor planningFloor) error {
	if floor.EffectiveMateriality != "unknown" ||
		!wellFormedPolicyWitness(floor.WorkflowPolicyProof, ".agent/engineering/workflow-profiles.yml") ||
		!wellFormedPolicyWitness(floor.BackendPolicyProof, ".agent/engineering/backend-decision-gates.yml") {
		return fmt.Errorf("replayed planning floor lacks provisional policy evidence")
	}
	profileID, humanRequired, err := expectedProfileFloor(floor.MinimumMateriality)
	if err != nil {
		return err
	}
	if profileID == "" && floor.MinimumWorkflow == nil {
		return nil
	}
	profile := floor.MinimumWorkflow
	if profileID == "" || profile == nil || profile.ID != profileID || profile.HumanGateRequired != humanRequired {
		return fmt.Errorf("replayed materiality and workflow floors disagree")
	}
	for _, gate := range profile.RequiredGates {
		if !isEngineeringGate(gate) {
			return fmt.Errorf("replayed workflow floor contains a non-engineering gate")
		}
	}
	for _, names := range [][]string{profile.RequiredGates, profile.ProofObligations, profile.RequiredReviewers, profile.RequiredWorkflows} {
		if !uniquePolicyNames(names) {
			return fmt.Errorf("replayed workflow floor contains empty or duplicate policy names")
		}
	}
	return nil
}

func expectedProfileFloor(level string) (string, bool, error) {
	switch level {
	case "":
		return "", false, nil
	case "L0":
		return "W0_direct", false, nil
	case "L1":
		return "W1_standard", false, nil
	case "L2":
		return "W2_assured", true, nil
	case "L3", "L4":
		return "W3_systemic", true, nil
	default:
		return "", false, fmt.Errorf("replayed planning floor contains an unknown materiality")
	}
}

func isEngineeringGate(gate string) bool {
	switch gate {
	case "lint", "test", "build", "complexity", "arch", "security":
		return true
	default:
		return false
	}
}

func uniquePolicyNames(names []string) bool {
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		if name == "" || strings.TrimSpace(name) != name {
			return false
		}
		if _, duplicate := seen[name]; duplicate {
			return false
		}
		seen[name] = struct{}{}
	}
	return true
}

func wellFormedPolicyWitness(w policyWitness, path string) bool {
	return w.Path == path && w.Bytes > 0 && validDigest(w.ContentSHA256) &&
		validDigest(w.EntrySHA256) && validDigest(w.PathSHA256)
}
