package adrdecisioncontext

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"forgeos/forge-core/internal/adrv2"
)

const (
	respectAccepted    = "follow_accepted_decision"
	investigateDrivers = "investigate_driver_change_before_changing_decision"
	requireSuperseding = "separate_superseding_proposal_required"
	basisSame          = "complete_declared_driver_refs_match"
	basisDifferent     = "complete_declared_driver_refs_differ"
	basisUnknown       = "declared_driver_comparison_unknown"
	basisNoConflict    = "proposed_option_matches_accepted_option"
)

var claimID = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

type driverResolution struct {
	Basis          string   `json:"basis"`
	CurrentIDs     []string `json:"current_driver_claim_ids"`
	Recommendation string   `json:"recommendation"`
}

func validateCurrentDrivers(current *DriverInventory) error {
	if current == nil {
		return nil
	}
	if len(current.ClaimIDs) > 64 {
		return fmt.Errorf("database decision driver inventory exceeds reference limit")
	}
	for i, id := range current.ClaimIDs {
		if !claimID.MatchString(id) || (i > 0 && current.ClaimIDs[i-1] >= id) {
			return fmt.Errorf("database decision driver references must be canonical, unique and ordered")
		}
	}
	return nil
}

func resolveDrivers(acceptedOption, proposedOption string, baseline []string, current *DriverInventory) driverResolution {
	result := driverResolution{CurrentIDs: make([]string, 0), Basis: basisUnknown, Recommendation: investigateDrivers}
	if current != nil {
		result.CurrentIDs = append(result.CurrentIDs, current.ClaimIDs...)
	}
	if acceptedOption == proposedOption {
		result.Basis, result.Recommendation = basisNoConflict, respectAccepted
	} else if current != nil && current.Complete && len(baseline) != 0 && len(current.ClaimIDs) != 0 {
		if slices.Equal(baseline, current.ClaimIDs) {
			result.Basis, result.Recommendation = basisSame, respectAccepted
		} else {
			result.Basis, result.Recommendation = basisDifferent, requireSuperseding
		}
	}
	return result
}

func selectedDatabaseOption(refs []string, alternatives []adrv2.Alternative) (string, error) {
	selected := ""
	for _, ref := range refs {
		option, found := strings.CutPrefix(ref, databaseOptionPrefix)
		if !found {
			continue
		}
		if selected != "" || !databaseID.MatchString(option) {
			return "", fmt.Errorf("database decision option scope is ambiguous or unsupported")
		}
		selected = option
	}
	for _, alternative := range alternatives {
		if selected != "" && alternative.AlternativeID == selected && alternative.Disposition == "candidate" {
			return selected, nil
		}
	}
	return "", fmt.Errorf("database decision source does not select a typed candidate option")
}
