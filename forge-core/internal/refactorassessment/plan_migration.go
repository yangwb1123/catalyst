package refactorassessment

import "fmt"

func validatePlanPatterns(items []patternChoice) error {
	patterns := [...]string{"aop", "di", "event", "oop"}
	if len(items) != len(patterns) {
		return fmt.Errorf("declared plan requires a disposition for each of aop, di, event and oop")
	}
	for i, item := range items {
		if item.Pattern != patterns[i] || !validPlanDisposition(item.Disposition) || !validPlanText(item.Rationale) {
			return fmt.Errorf("invalid or unordered pattern disposition at index %d", i)
		}
	}
	return nil
}

func validPlanDisposition(value string) bool {
	switch value {
	case "candidate", "reject", "defer":
		return true
	default:
		return false
	}
}

func validatePlanStepShape(steps []migrationStep) error {
	ids := make(map[string]bool, len(steps))
	for i, step := range steps {
		if !validPlanID(step.ID) || ids[step.ID] || !matchesPlanPhase(step, i, len(steps)) ||
			!validPlanList(step.Checks, 1, maxPlanSections, validPlanID) ||
			!validPlanList(step.DependsOn, 0, maxPlanSections+1, validPlanID) ||
			!validPlanText(step.Rollback, step.RollbackTrigger) {
			return fmt.Errorf("invalid migration step at index %d", i)
		}
		ids[step.ID] = true
	}
	return nil
}

func matchesPlanPhase(step migrationStep, i, count int) bool {
	switch i {
	case 0:
		return step.Phase == "baseline" && step.SeamID == "" && step.RetireWhen == "" && len(step.DependsOn) == 0
	case count - 1:
		return step.Phase == "retire" && step.SeamID == "" && validPlanText(step.RetireWhen)
	default:
		return step.Phase == "extract" && validPlanID(step.SeamID) && step.RetireWhen == ""
	}
}

func validatePlanMigration(plan planDeclaration, seamOwners map[string]string, byResponsibility map[string][]string) error {
	allCases := make(map[string]bool, len(plan.Characterization))
	for _, item := range plan.Characterization {
		allCases[item.ID] = true
	}
	seenSteps := make(map[string]bool, len(plan.Migration))
	extractedSeams := make(map[string]bool, len(seamOwners))
	previous := ""
	for _, step := range plan.Migration {
		if !hasPlanPredecessor(step.DependsOn, previous, seenSteps) {
			return fmt.Errorf("migration step %q must depend on its previous step and only earlier steps", step.ID)
		}
		if err := checkPlanStepCases(step, allCases, byResponsibility[seamOwners[step.SeamID]]); err != nil {
			return err
		}
		if step.Phase == "extract" {
			if seamOwners[step.SeamID] == "" || extractedSeams[step.SeamID] {
				return fmt.Errorf("migration step %q must extract an unused declared seam", step.ID)
			}
			extractedSeams[step.SeamID] = true
		}
		seenSteps[step.ID], previous = true, step.ID
	}
	return nil
}

func hasPlanPredecessor(dependencies []string, previous string, seen map[string]bool) bool {
	hasPrevious := previous == ""
	for _, dependency := range dependencies {
		if !seen[dependency] {
			return false
		}
		hasPrevious = hasPrevious || dependency == previous
	}
	return hasPrevious
}

func checkPlanStepCases(step migrationStep, allCases map[string]bool, requiredCases []string) error {
	checks := make(map[string]bool, len(step.Checks))
	for _, id := range step.Checks {
		if !allCases[id] {
			return fmt.Errorf("migration step %q references an undeclared characterization case", step.ID)
		}
		checks[id] = true
	}
	if step.Phase != "extract" && len(checks) != len(allCases) {
		return fmt.Errorf("migration step %q must check every declared characterization case", step.ID)
	}
	for _, id := range requiredCases {
		if !checks[id] {
			return fmt.Errorf("migration step %q must check all characterization cases of its seam", step.ID)
		}
	}
	return nil
}
