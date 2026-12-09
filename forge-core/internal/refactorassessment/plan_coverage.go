package refactorassessment

import (
	"fmt"
	"go/token"
)

func validPlanSymbol(name string) bool {
	return len(name) <= 256 && name != "_" && token.IsIdentifier(name)
}

func validatePlanResponsibilities(items []responsibilityDeclaration) error {
	for i, item := range items {
		if !validPlanID(item.ID) || (i > 0 && items[i-1].ID >= item.ID) ||
			!validPlanList(item.Methods, 1, maxPlanInventory, validPlanSymbol) ||
			!validPlanList(item.Dependencies, 0, maxPlanInventory, validPlanSymbol) ||
			!validPlanText(item.ChangeReason, item.PublicContract, item.StateOwner) {
			return fmt.Errorf("invalid or unordered responsibility at index %d", i)
		}
	}
	return nil
}

func validatePlanCases(items []characterizationCase) error {
	for i, item := range items {
		if !validPlanID(item.ID) || (i > 0 && items[i-1].ID >= item.ID) ||
			!validPlanID(item.ResponsibilityID) || !validPlanList(item.Methods, 1, maxPlanInventory, validPlanSymbol) ||
			!validPlanText(item.Input, item.Expected) {
			return fmt.Errorf("invalid or unordered characterization case at index %d", i)
		}
	}
	return nil
}

func validatePlanSeams(items []seamDeclaration) error {
	for i, item := range items {
		if !validPlanID(item.ID) || (i > 0 && items[i-1].ID >= item.ID) ||
			!validPlanID(item.ResponsibilityID) ||
			!validPlanText(item.DependencyDirection, item.Input, item.Invariant, item.Output, item.Owner, item.Target) {
			return fmt.Errorf("invalid or unordered seam at index %d", i)
		}
	}
	return nil
}

// validatePlanCoverage checks authored references against the observed method
// and slot inventory, without inferring reasons, ownership, or runtime effects.
func validatePlanCoverage(plan planDeclaration, metrics *metricsEvidence) error {
	if err := validatePlanShape(plan); err != nil {
		return err
	}
	if metrics == nil {
		return fmt.Errorf("declared plan requires a source-backed method inventory")
	}
	owners, err := responsibilityMethodOwners(plan.Responsibilities, metrics)
	if err != nil {
		return err
	}
	cases, err := responsibilityCaseIDs(plan, owners)
	if err != nil {
		return err
	}
	seams, err := planSeamOwners(plan.Seams, cases)
	if err != nil {
		return err
	}
	return validatePlanMigration(plan, seams, cases)
}

func responsibilityMethodOwners(items []responsibilityDeclaration, metrics *metricsEvidence) (map[string]string, error) {
	methods := make(map[string][]string, len(metrics.Methods))
	for _, method := range metrics.Methods {
		if _, exists := methods[method.Name]; exists {
			return nil, fmt.Errorf("source method inventory must be unambiguous")
		}
		methods[method.Name] = method.Dependencies
	}
	slots := make(map[string]struct{}, len(metrics.ConstructorSlots))
	for _, slot := range metrics.ConstructorSlots {
		slots[slot.Name] = struct{}{}
	}
	owners := make(map[string]string, len(methods))
	for _, item := range items {
		if err := claimResponsibilityMethods(item, methods, slots, owners); err != nil {
			return nil, err
		}
	}
	if len(owners) != len(methods) {
		return nil, fmt.Errorf("declared responsibilities must cover every source method")
	}
	return owners, nil
}

func claimResponsibilityMethods(item responsibilityDeclaration, methods map[string][]string, slots map[string]struct{}, owners map[string]string) error {
	dependencies := make(map[string]struct{}, len(item.Dependencies))
	for _, name := range item.Methods {
		observed, exists := methods[name]
		if !exists || owners[name] != "" {
			return fmt.Errorf("responsibility %q must claim only unassigned source methods", item.ID)
		}
		owners[name] = item.ID
		for _, slot := range observed {
			if _, known := slots[slot]; !known {
				return fmt.Errorf("source method references a slot outside the source inventory")
			}
			dependencies[slot] = struct{}{}
		}
	}
	if len(dependencies) != len(item.Dependencies) {
		return fmt.Errorf("responsibility %q dependencies must match observed lexical slots", item.ID)
	}
	for _, slot := range item.Dependencies {
		if _, known := dependencies[slot]; !known {
			return fmt.Errorf("responsibility %q dependencies must match observed lexical slots", item.ID)
		}
	}
	return nil
}

func responsibilityCaseIDs(plan planDeclaration, methodOwners map[string]string) (map[string][]string, error) {
	byResponsibility := make(map[string][]string, len(plan.Responsibilities))
	for _, item := range plan.Characterization {
		for _, method := range item.Methods {
			if methodOwners[method] != item.ResponsibilityID {
				return nil, fmt.Errorf("characterization %q must reference only methods of its responsibility", item.ID)
			}
		}
		byResponsibility[item.ResponsibilityID] = append(byResponsibility[item.ResponsibilityID], item.ID)
	}
	if len(byResponsibility) != len(plan.Responsibilities) {
		return nil, fmt.Errorf("each declared responsibility needs a characterization case")
	}
	return byResponsibility, nil
}

func planSeamOwners(seams []seamDeclaration, cases map[string][]string) (map[string]string, error) {
	owners := make(map[string]string, len(seams))
	claimed := make(map[string]bool, len(seams))
	for _, seam := range seams {
		if len(cases[seam.ResponsibilityID]) == 0 || claimed[seam.ResponsibilityID] {
			return nil, fmt.Errorf("seam %q must belong to a distinct declared responsibility", seam.ID)
		}
		owners[seam.ID] = seam.ResponsibilityID
		claimed[seam.ResponsibilityID] = true
	}
	return owners, nil
}
