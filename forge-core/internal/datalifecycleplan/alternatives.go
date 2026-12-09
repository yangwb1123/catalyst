package datalifecycleplan

type alternative struct {
	DecisionStatus      string   `json:"decision_status"`
	ID                  string   `json:"id"`
	Requirements        []string `json:"requirements"`
	ReversibilityStatus string   `json:"reversibility_status"`
	Tradeoffs           []string `json:"tradeoffs"`
}

type reviewRequest struct {
	Lane       string   `json:"lane"`
	ProofKinds []string `json:"proof_kinds"`
	Status     string   `json:"status"`
}

func deletionAlternatives() []alternative {
	return []alternative{
		{DecisionStatus: "not_evaluated", ID: "anonymize_and_retain", ReversibilityStatus: "unknown",
			Requirements: []string{"audit_and_authorization", "backup_and_replica_residue", "legal_holds_and_retention", "reidentification_assessment", "transformation_and_retained_minimum"},
			Tradeoffs:    []string{"retained_transformed_records", "transformation_and_reidentification_limits"}},
		{DecisionStatus: "not_evaluated", ID: "hard_delete", ReversibilityStatus: "unknown",
			Requirements: []string{"audit_and_authorization", "cascade_and_dependent_records", "legal_holds_and_retention", "purge_reconciliation", "restore_from_backup_rehearsal"},
			Tradeoffs:    []string{"physical_removal_candidate", "restore_depends_on_independent_recovery"}},
		{DecisionStatus: "not_evaluated", ID: "soft_delete", ReversibilityStatus: "unknown",
			Requirements: []string{"audit_and_authorization", "default_query_filter_coverage", "legal_holds_and_retention", "restore_and_purge_rehearsal", "uniqueness_and_visibility"},
			Tradeoffs:    []string{"continued_storage_and_access_risk", "filter_and_restore_controls"}},
	}
}

func evidenceReviewRequests() []reviewRequest {
	return []reviewRequest{
		{Lane: "data", ProofKinds: []string{"classification", "foreign_key_and_migration", "retention_strategy"}, Status: "requires_investigation"},
		{Lane: "qa", ProofKinds: []string{"filter_regression", "migration_and_restore_rehearsal", "negative_authorization"}, Status: "requires_investigation"},
		{Lane: "release", ProofKinds: []string{"deployment_rollback_plan", "restore_terminal_evidence", "rollout_and_monitoring"}, Status: "requires_investigation"},
		{Lane: "security", ProofKinds: []string{"access_control_and_audit", "erasure_and_reidentification", "legal_hold_evidence"}, Status: "requires_investigation"},
	}
}

func unobservedSurfaces() []string {
	return []string{"api_behavior", "audit_behavior", "backend_use_case", "deployed_schema", "erasure",
		"migration_execution", "query_filter", "rbac", "restore_validation", "retention_execution",
		"test_execution", "ui_behavior"}
}
