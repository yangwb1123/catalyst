package roleceiling

import "fmt"

const (
	ceilingBlocked  = "blocked_by_declared_role_ceiling"
	ceilingUnknown  = "declared_role_ceiling_unknown"
	ceilingNoDenial = "no_profiled_role_denial_observed"
	planResultPath  = ".agent/CURRENT_SPRINT.md"
)

func applyRules(input Request, effect string, resources []any) (string, string, error) {
	writes := declaredWriteEffect(effect)
	if len(input.Outputs) != 0 && !writes {
		return "", "", fmt.Errorf("role ceiling classifications need a declared write effect")
	}
	if input.ImplementerID != "" && effect != "approval.decide" {
		return "", "", fmt.Errorf("role ceiling implementer identity needs a declared approval decision")
	}
	status, reason, err := roleSpecificCeiling(input, effect, resources, writes)
	if err != nil || status != "" {
		return status, reason, err
	}
	if effect == "process.exec" {
		return ceilingUnknown, "process_effects_not_observed", nil
	}
	return ceilingNoDenial, "no_profiled_rule_matched", nil
}

func roleSpecificCeiling(input Request, effect string, resources []any, writes bool) (string, string, error) {
	switch input.Role {
	case "planner":
		if writes && !exactPlannerOutput(effect, resources) {
			return ceilingBlocked, "planner_write_outside_plan_output", nil
		}
	case "coding":
		if writes {
			return codingCeiling(input.Outputs, resources)
		}
	case "migration":
		if effect == "migration.apply" && hasProductionEnvironment(resources) {
			return ceilingBlocked, "migration_cannot_apply_production", nil
		}
	case "reviewer":
		if writes {
			return ceilingBlocked, "reviewer_cannot_write", nil
		}
		if effect == "approval.decide" {
			if input.ImplementerID == "" {
				return ceilingUnknown, "reviewer_independence_unestablished", nil
			}
			if input.ImplementerID == input.ActorID {
				return ceilingBlocked, "reviewer_cannot_approve_own_change", nil
			}
		}
	case "release":
		switch effect {
		case "secrets.read":
			return ceilingBlocked, "release_cannot_read_secrets", nil
		case "network.write", "target.execute", "release.execute":
			return ceilingBlocked, "release_cannot_execute_deployment", nil
		}
	}
	return "", "", nil
}

func declaredWriteEffect(effect string) bool {
	return effect == "repo.write" || effect == "migration.generate" || effect == "release.plan"
}

func exactPlannerOutput(effect string, resources []any) bool {
	if effect != "repo.write" || len(resources) != 1 {
		return false
	}
	target := resources[0].(map[string]any)
	return target["scope_kind"] == "repo_path" && target["match"] == "exact" && target["path"] == planResultPath
}

func hasProductionEnvironment(resources []any) bool {
	for _, item := range resources {
		value := item.(map[string]any)
		if value["scope_kind"] == "environment" && value["environment_class"] == "production" {
			return true
		}
	}
	return false
}

func codingCeiling(outputs []ClassifiedPath, resources []any) (string, string, error) {
	paths := make(map[string]bool)
	for _, item := range resources {
		target := item.(map[string]any)
		if target["scope_kind"] == "repo_path" && target["match"] == "exact" {
			paths[target["path"].(string)] = true
		}
	}
	protected := false
	for _, output := range outputs {
		if !paths[output.Path] {
			return "", "", fmt.Errorf("role ceiling classification must name an exact selected write path")
		}
		protected = protected || output.Class == "production_config"
	}
	if protected {
		return ceilingBlocked, "coding_cannot_write_production_configuration", nil
	}
	if len(paths) != len(outputs) || len(paths) == 0 {
		return ceilingUnknown, "write_path_classification_incomplete", nil
	}
	return "", "", nil
}
