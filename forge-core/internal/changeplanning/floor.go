package changeplanning

import (
	"fmt"

	"forgeos/forge-core/internal/materiality"
)

const (
	workflowPolicyPath   = ".agent/engineering/workflow-profiles.yml"
	workflowPolicySHA256 = "7a6c497143759e4095846f88689a3b1b031399c100dfcdf88ea32d26667b3d21"
	backendPolicyPath    = ".agent/engineering/backend-decision-gates.yml"
	backendPolicySHA256  = "c395aada1fe81343c0c25c9d3554282560f00bf90d6609b09468dead17d726be"
)

// FloorRequest lists provisional caller declarations, not detected properties
// of the change. A missing declaration does not establish even an L0 floor.
type FloorRequest struct {
	DeclaredMinimum string
	BackendTriggers []string
}

type floorResult struct {
	BackendPolicyProof    Witness                `json:"backend_policy_proof"`
	BackendTriggerFloors  []triggerFloor         `json:"backend_trigger_floors"`
	DeclaredMinimum       string                 `json:"declared_minimum"`
	EffectiveMateriality  string                 `json:"effective_materiality"`
	Frontend              *frontendFloorEvidence `json:"frontend,omitempty"`
	MinimumMateriality    string                 `json:"minimum_materiality,omitempty"`
	MinimumWorkflow       *routingProfile        `json:"minimum_workflow,omitempty"`
	RequiresInvestigation bool                   `json:"requires_investigation"`
	WorkflowPolicyProof   Witness                `json:"workflow_policy_proof"`
}

type triggerFloor struct {
	Materiality string `json:"materiality"`
	Trigger     string `json:"trigger"`
	Workflow    string `json:"workflow"`
}

func projectFloor(request FloorRequest, sources map[string]capturedSource) (floorResult, error) {
	workflow, err := pinnedFloorSource(sources, workflowPolicyPath, workflowPolicySHA256)
	if err != nil {
		return floorResult{}, err
	}
	backend, err := pinnedFloorSource(sources, backendPolicyPath, backendPolicySHA256)
	if err != nil {
		return floorResult{}, err
	}
	declared, err := materiality.Normalize(request.DeclaredMinimum)
	if err != nil {
		return floorResult{}, err
	}
	minimum := declared
	if minimum == materiality.Unbound {
		minimum = ""
	}
	floors, minimum, err := declaredBackendFloors(request.BackendTriggers, minimum)
	if err != nil {
		return floorResult{}, err
	}
	return floorResult{
		BackendPolicyProof: backend, BackendTriggerFloors: floors, DeclaredMinimum: declared,
		EffectiveMateriality: "unknown", MinimumMateriality: minimum, MinimumWorkflow: knownRoutingProfile(minimum),
		RequiresInvestigation: true, WorkflowPolicyProof: workflow,
	}, nil
}

func pinnedFloorSource(sources map[string]capturedSource, path, digest string) (Witness, error) {
	source, ok := sources[path]
	if !ok || source.proof.Path != path || source.proof.ContentSHA256 != digest ||
		source.proof.Bytes != int64(len(source.raw)) || rawDigest(source.raw) != digest {
		return Witness{}, fmt.Errorf("routing floor requires exact pinned policy bytes at %s", path)
	}
	return source.proof, nil
}

func declaredBackendFloors(triggers []string, minimum string) ([]triggerFloor, string, error) {
	if len(triggers) > len(backendMaterialityFloors) {
		return nil, "", fmt.Errorf("too many declared backend triggers")
	}
	floors := make([]triggerFloor, 0, len(triggers))
	for i, trigger := range triggers {
		level, known := backendMaterialityFloors[trigger]
		if !known || i > 0 && triggers[i-1] >= trigger {
			return nil, "", fmt.Errorf("declared backend triggers must be known, unique, and sorted")
		}
		floors = append(floors, triggerFloor{Materiality: level, Trigger: trigger, Workflow: routingProfileID(level)})
		// After normalization, nonempty levels are the closed L0-L4 vocabulary.
		minimum = max(minimum, level)
	}
	return floors, minimum, nil
}
