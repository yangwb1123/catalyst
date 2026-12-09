package changeplanning

import "fmt"

const (
	frontendPolicyPath   = ".agent/engineering/frontend-design-gates.yml"
	frontendPolicySHA256 = "20e9514477576f1af3f98e9500cf3ff099c8d73551a22aa337e1e903e9a494a8"
)

// The pinned applicability table, not the AFDS classification risk floors.
// These rows are used only after binding the exact source of the table.
var frontendMaterialityFloors = map[string]string{
	"accessibility":             "L2",
	"authentication_or_payment": "L4",
	"business_workflow":         "L2",
	"component_change":          "L1",
	"cross_platform_ui":         "L2",
	"data_intensive":            "L2",
	"destructive_user_data":     "L4",
	"form_or_table":             "L2",
	"frontend_behavior":         "L1",
	"high_risk_action":          "L3",
	"immersive_3d":              "L2",
	"localization_or_rtl":       "L2",
	"multi_role_permission":     "L3",
	"page_or_route":             "L2",
	"public_brand_surface":      "L2",
	"regulated_commitment":      "L4",
	"responsive_adaptive":       "L2",
	"safety_critical_surface":   "L4",
	"shared_token_or_component": "L3",
	"visual_regression":         "L2",
}

type frontendFloorEvidence struct {
	PolicyProof   *Witness       `json:"policy_proof"`
	Status        string         `json:"status"`
	TriggerFloors []triggerFloor `json:"trigger_floors"`
}

// projectFrontendFloor projects an explicit declaration, not a finding of
// actual frontend applicability. Missing triggers do not establish a floor.
func projectFrontendFloor(triggers []string, sources map[string]capturedSource) (frontendFloorEvidence, string, error) {
	if len(triggers) == 0 {
		return frontendFloorEvidence{Status: "not_declared", TriggerFloors: []triggerFloor{}}, "", nil
	}
	if len(triggers) > len(frontendMaterialityFloors) {
		return frontendFloorEvidence{}, "", fmt.Errorf("too many declared frontend triggers")
	}
	proof, err := pinnedFloorSource(sources, frontendPolicyPath, frontendPolicySHA256)
	if err != nil {
		return frontendFloorEvidence{}, "", err
	}
	floors := make([]triggerFloor, 0, len(triggers))
	var strongest string
	for i, trigger := range triggers {
		level, known := frontendMaterialityFloors[trigger]
		if !known || i > 0 && triggers[i-1] >= trigger {
			return frontendFloorEvidence{}, "", fmt.Errorf("declared frontend triggers must be known, unique, and sorted")
		}
		floors = append(floors, triggerFloor{Materiality: level, Trigger: trigger, Workflow: routingProfileID(level)})
		// This closed vocabulary preserves the L3/L4 distinction within W3.
		strongest = max(strongest, level)
	}
	return frontendFloorEvidence{PolicyProof: &proof, Status: "declared_bound", TriggerFloors: floors}, strongest, nil
}
