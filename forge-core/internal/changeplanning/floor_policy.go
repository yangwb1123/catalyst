package changeplanning

// These projections are usable only after checking the corresponding exact
// pinned source bytes. The parity test covers all projected policy values.
var backendMaterialityFloors = map[string]string{
	"authentication_core":   "L4",
	"backend_behavior":      "L1",
	"background_job":        "L2",
	"concurrency":           "L2",
	"core_domain":           "L2",
	"destructive_migration": "L4",
	"distributed_boundary":  "L2",
	"event_contract":        "L2",
	"external_effect":       "L2",
	"financial_effect":      "L4",
	"multi_tenant":          "L3",
	"performance_capacity":  "L2",
	"persistence_schema":    "L2",
	"production_data":       "L4",
	"public_contract":       "L2",
	"security_privacy":      "L3",
}

var routingProfileIDs = map[string]string{
	"L0": "W0_direct",
	"L1": "W1_standard",
	"L2": "W2_assured",
	"L3": "W3_systemic",
	"L4": "W3_systemic",
}

type routingProfile struct {
	HumanGateRequired bool     `json:"human_gate_required"`
	ID                string   `json:"id"`
	ProofObligations  []string `json:"proof_obligations"`
	RequiredGates     []string `json:"required_gates"`
	RequiredReviewers []string `json:"required_reviewers"`
	RequiredWorkflows []string `json:"required_workflows"`
}

func routingProfileID(level string) string { return routingProfileIDs[level] }

func knownRoutingProfile(level string) *routingProfile {
	id := routingProfileID(level)
	if id == "" {
		return nil
	}
	profile := &routingProfile{
		ID: id, RequiredWorkflows: []string{"build"}, RequiredGates: []string{"lint", "build"},
		RequiredReviewers: []string{}, ProofObligations: []string{
			"changed_scope", "command_evidence", "governance_validation", "structural_gate",
		},
	}
	if level >= "L1" {
		profile.RequiredGates = []string{"lint", "test", "build", "complexity"}
		profile.RequiredReviewers = []string{"reviewer", "qa"}
		profile.ProofObligations = append(profile.ProofObligations, "regression_evidence", "review_verdict")
	}
	if level >= "L2" {
		profile.RequiredWorkflows = []string{"discover", "design", "review", "build"}
		profile.RequiredGates = append(profile.RequiredGates, "arch", "security")
		profile.RequiredReviewers = append(profile.RequiredReviewers, "architect", "security-engineer")
		profile.ProofObligations = append(profile.ProofObligations, "impact_report", "rollback_plan")
		profile.HumanGateRequired = true
	}
	if level >= "L3" {
		profile.RequiredWorkflows = append(profile.RequiredWorkflows, "deploy", "evolve")
		profile.RequiredReviewers = append(profile.RequiredReviewers, "performance-engineer", "cto", "release-engineer")
		profile.ProofObligations = append(profile.ProofObligations, "architecture_decision", "release_boundary_evidence", "operator_evidence")
	}
	return profile
}
