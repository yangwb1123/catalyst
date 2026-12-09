package aadmdiscretion

import "slices"

const (
	localUI           = "declared_local_reversible_ui"
	highRiskMigration = "declared_high_risk_data_migration"
	undeterminedScope = "unknown_or_mixed_scope"
)

type taskSelection struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

type ruleSelection struct {
	Area        string `json:"area"`
	Enforcement string `json:"enforcement"`
	ID          string `json:"id"`
	Level       string `json:"level"`
	Reason      string `json:"reason"`
}

type ruleField struct {
	Activated    []ruleSelection `json:"activated"`
	RetainedHard []ruleSelection `json:"retained_hard"`
	Suppressed   []ruleSelection `json:"suppressed"`
	Unknown      []ruleSelection `json:"unknown"`
}

func selectTask(task TaskProfile, source planningSource) taskSelection {
	if task.Kind == "data_migration" && slices.Contains(task.Surfaces, "data") && highRiskDataEvidence(source) {
		return taskSelection{highRiskMigration, "data_surface_and_high_risk_pinned_floor_or_hazard"}
	}
	if task.Kind == "ui_adjustment" && task.Coverage == "complete" && slices.Equal(task.Surfaces, []string{"ui"}) &&
		task.Scope == "local_component" && task.Reversibility == "reversible" && task.Observability == "scoped" &&
		task.Uncertainty == "bounded" && boundedUIEvidence(source) {
		return taskSelection{localUI, "complete_declared_local_ui_with_low_hazard_and_bounded_pinned_floor"}
	}
	return taskSelection{undeterminedScope, "known_profile_requirements_are_incomplete_conflicting_or_outside_scope"}
}

func boundedUIEvidence(source planningSource) bool {
	floor, risk := source.Floor, source.Risk
	if !known(floor.MinimumMateriality, "L1", "L2") || len(floor.BackendTriggerFloors) != 0 ||
		source.IndependentRiskReview != "undetermined" ||
		risk.Status != "declared" || risk.InherentSeverity != "low" || risk.HighestKnownSeverity != "low" ||
		floor.Frontend.Status != "declared_bound" || len(floor.Frontend.TriggerFloors) == 0 {
		return false
	}
	for _, row := range floor.Frontend.TriggerFloors {
		if !known(row.Trigger, "accessibility", "component_change", "visual_regression") {
			return false
		}
	}
	return true
}

func highRiskDataEvidence(source planningSource) bool {
	for _, row := range source.Floor.BackendTriggerFloors {
		if known(row.Trigger, "destructive_migration", "production_data") ||
			(row.Trigger == "persistence_schema" &&
				(known(source.Floor.MinimumMateriality, "L3", "L4") || known(source.Risk.HighestKnownSeverity, "high", "critical"))) {
			return true
		}
	}
	return false
}

func chooseRules(task string, rules []Rule) ruleField {
	result := ruleField{Activated: []ruleSelection{}, RetainedHard: []ruleSelection{}, Suppressed: []ruleSelection{}, Unknown: []ruleSelection{}}
	for _, rule := range rules {
		disposition, reason := decideRule(task, rule)
		row := ruleSelection{rule.Area, rule.Enforcement, rule.ID, rule.Level, reason}
		switch disposition {
		case "activate":
			result.Activated = append(result.Activated, row)
		case "retain":
			result.RetainedHard = append(result.RetainedHard, row)
		case "suppress":
			result.Suppressed = append(result.Suppressed, row)
		default:
			result.Unknown = append(result.Unknown, row)
		}
	}
	return result
}

func decideRule(task string, rule Rule) (string, string) {
	if rule.Level == "invariant" {
		return "activate", "declared_invariant_retained"
	}
	if task == localUI && known(rule.Area, "accessibility", "design_system", "local_engineering") {
		return "activate", "matches_bounded_local_ui"
	}
	if task == highRiskMigration && known(rule.Area, "data_integrity", "data_migration", "release_recovery", "security_privacy") {
		return "activate", "matches_high_risk_data_migration"
	}
	if rule.Enforcement == "hard_gate" {
		return "retain", "declared_hard_gate_retained_pending_applicability_review"
	}
	if task == localUI && rule.advisory() && known(rule.Area, "distributed", "domain_modeling") {
		return "suppress", "advisory_outside_complete_declared_local_ui"
	}
	return "unknown", "applicability_not_established_no_suppression"
}
