package planningconstraints

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

// RequestV2 adds explicitly declared frontend policy triggers. The original
// planning and assessment inputs still bind the exact same capture and change.
type RequestV2 struct {
	Planning   changeplanning.RequestV2
	Assessment assessmentinput.Request
}

// BuildV2 reconstructs a v2 planner projection and carries its frontend floor
// evidence into the inert constraints report. An empty selection remains
// not declared, rather than an exemption or an authorization.
func BuildV2(request RequestV2) ([]byte, error) {
	if err := checkSharedPreimages(Request{Planning: request.Planning.Request, Assessment: request.Assessment}); err != nil {
		return nil, err
	}
	planningRaw, err := changeplanning.BuildV2(request.Planning)
	if err != nil {
		return nil, fmt.Errorf("constraint planning input: %w", err)
	}
	report, err := projectConstraints(planningRaw, request.Assessment, planningAPIV2, request.Planning.FrontendTriggers)
	if err != nil {
		return nil, err
	}
	report.APIVersion = wireAPIV2
	return sealConstraintsInDomain(report, wireDomainV2)
}

// ReplayV2 verifies the exact constraints report from its v2 typed inputs.
func ReplayV2(expected []byte, request RequestV2) error {
	return replayConstraints(expected, func() ([]byte, error) { return BuildV2(request) })
}

type frontendEvidence struct {
	PolicyProof   *policyWitness         `json:"policy_proof"`
	Status        string                 `json:"status"`
	TriggerFloors []frontendTriggerFloor `json:"trigger_floors"`
}

type frontendTriggerFloor struct {
	Materiality string `json:"materiality"`
	Trigger     string `json:"trigger"`
	Workflow    string `json:"workflow"`
}

func decodeFrontendEvidence(plannerAPI string, raw json.RawMessage, triggers []string, minimum string) (*frontendEvidence, error) {
	if plannerAPI == planningAPI && len(raw) == 0 && len(triggers) == 0 {
		return nil, nil
	}
	if plannerAPI != planningAPIV2 || len(raw) == 0 {
		return nil, fmt.Errorf("constraint prerequisites have mismatched frontend evidence versions")
	}
	var evidence frontendEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return nil, fmt.Errorf("decode constraint frontend evidence: %w", err)
	}
	canonical, err := encodeWire(evidence)
	if err != nil || !bytes.Equal(canonical, raw) || !evidence.matches(triggers, minimum) {
		return nil, fmt.Errorf("constraint frontend evidence differs from the bound planner selection")
	}
	return &evidence, nil
}

func (e frontendEvidence) matches(triggers []string, minimum string) bool {
	if e.TriggerFloors == nil || len(e.TriggerFloors) != len(triggers) {
		return false
	}
	if len(triggers) == 0 {
		return e.Status == "not_declared" && e.PolicyProof == nil
	}
	if e.Status != "declared_bound" || e.PolicyProof == nil ||
		!wellFormedPolicyWitness(*e.PolicyProof, ".agent/engineering/frontend-design-gates.yml") {
		return false
	}
	for i, row := range e.TriggerFloors {
		expected, _, err := expectedProfileFloor(row.Materiality)
		if err != nil || row.Trigger == "" || row.Trigger != triggers[i] || i > 0 && e.TriggerFloors[i-1].Trigger >= row.Trigger ||
			row.Materiality < "L1" || row.Materiality > minimum || row.Workflow != expected {
			return false
		}
	}
	return true
}
