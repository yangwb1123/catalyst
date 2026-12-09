package changeplanning

import (
	"fmt"
	"strings"
)

const maxHazardUnknownReasons = 16

// HazardInput records a caller-declared scenario and its metadata. The two
// ordinals range from 1 through 4; 0 is unknown, never a numeric score. Unknown
// reasons are sorted unique labels and can also qualify fully rated hazards.
// A present severity floor can strengthen but never discount a numeric band.
type HazardInput struct {
	BasisPath             string
	BlastRadius           string
	Detectability         string
	Exposure              string
	ID                    string
	Impact                int64
	InherentSeverityFloor string
	Likelihood            int64
	Mitigation            *RiskMitigationInput
	Reversibility         string
	RiskOwner             string
	Scenario              string
	SecurityPrivacyData   string
	UnknownReasons        []string
}

// RiskMitigationInput is proposal metadata, never current proof or acceptance.
// Optional supplied evidence bytes are bound but never used to lower risk.
type RiskMitigationInput struct {
	DueTrigger   string
	EvidencePath string
	Owner        string
	Target       string
}

type riskHazard struct {
	Basis                 Witness         `json:"basis"`
	BlastRadius           string          `json:"blast_radius"`
	Detectability         string          `json:"detectability"`
	Exposure              string          `json:"exposure"`
	ID                    string          `json:"id"`
	Impact                int64           `json:"impact"`
	InherentSeverity      string          `json:"inherent_severity"`
	InherentSeverityFloor string          `json:"inherent_severity_floor"`
	KnownSeverityFloor    string          `json:"known_severity_floor"`
	Likelihood            int64           `json:"likelihood"`
	Mitigation            *riskMitigation `json:"mitigation"`
	ResidualSeverity      string          `json:"residual_severity"`
	Reversibility         string          `json:"reversibility"`
	RiskOwner             string          `json:"risk_owner"`
	Scenario              string          `json:"scenario"`
	Score                 *int64          `json:"score"`
	SecurityPrivacyData   string          `json:"security_privacy_data"`
	UnknownReasons        []string        `json:"unknown_reasons"`
}

type riskMitigation struct {
	DueTrigger       string   `json:"due_trigger"`
	Evidence         *Witness `json:"evidence"`
	Owner            string   `json:"owner"`
	Status           string   `json:"status"`
	Target           string   `json:"target"`
	ValidationStatus string   `json:"validation_status"`
}

func projectHazard(input HazardInput, bands RiskBands, proofs map[string]Witness) (riskHazard, riskLevel, error) {
	floor, err := validateHazard(input)
	if err != nil {
		return riskHazard{}, riskUnknown, err
	}
	basis, err := riskBasis(input.BasisPath, proofs)
	if err != nil {
		return riskHazard{}, riskUnknown, err
	}
	mitigation, err := projectMitigation(input.Mitigation, proofs)
	if err != nil {
		return riskHazard{}, riskUnknown, err
	}
	result := riskHazard{
		Basis: basis, BlastRadius: input.BlastRadius, Detectability: input.Detectability, Exposure: input.Exposure,
		ID: input.ID, Impact: input.Impact, InherentSeverity: riskUnknown.name(),
		InherentSeverityFloor: input.InherentSeverityFloor, Likelihood: input.Likelihood,
		Mitigation: mitigation, Reversibility: input.Reversibility, RiskOwner: input.RiskOwner,
		Scenario: input.Scenario, SecurityPrivacyData: input.SecurityPrivacyData,
		UnknownReasons: append(make([]string, 0, len(input.UnknownReasons)), input.UnknownReasons...),
	}
	if input.Likelihood > 0 && input.Impact > 0 {
		score := input.Likelihood * input.Impact
		result.Score = &score
		floor = max(floor, bands.classify(score))
		if len(input.UnknownReasons) == 0 {
			result.InherentSeverity = floor.name()
		}
	}
	result.KnownSeverityFloor = floor.name()
	result.ResidualSeverity = result.InherentSeverity
	return result, floor, nil
}

func validateHazard(input HazardInput) (riskLevel, error) {
	floor, valid := declaredRiskFloor(input.InherentSeverityFloor)
	if !valid || input.Likelihood < 0 || input.Likelihood > maxRiskOrdinal || input.Impact < 0 || input.Impact > maxRiskOrdinal {
		return riskUnknown, fmt.Errorf("risk requires bounded ordinals and a valid optional severity floor")
	}
	if !validHazardReasons(input.UnknownReasons, input.Likelihood == 0 || input.Impact == 0) {
		return riskUnknown, fmt.Errorf("risk requires sorted unique unknown reasons for unavailable ordinals")
	}
	if !validRiskText(input.Scenario, 1024) || !validRiskText(input.RiskOwner, 256) ||
		!validRiskText(input.BlastRadius, 512) || !validRiskText(input.Reversibility, 512) ||
		!validRiskText(input.Exposure, 512) || !validRiskText(input.Detectability, 512) ||
		!validRiskText(input.SecurityPrivacyData, 512) {
		return riskUnknown, fmt.Errorf("risk requires bounded scenario, hazard descriptors and owner metadata")
	}
	return floor, nil
}

func validHazardReasons(reasons []string, required bool) bool {
	if required && len(reasons) == 0 || len(reasons) > maxHazardUnknownReasons {
		return false
	}
	for i, reason := range reasons {
		if !validLabel(reason) || i > 0 && reasons[i-1] >= reason {
			return false
		}
	}
	return true
}

func projectMitigation(input *RiskMitigationInput, proofs map[string]Witness) (*riskMitigation, error) {
	if input == nil {
		return nil, nil
	}
	if input.Owner != "" && !validRiskText(input.Owner, 256) ||
		input.DueTrigger != "" && !validRiskText(input.DueTrigger, 512) ||
		input.Target != "" && !validRiskText(input.Target, 512) {
		return nil, fmt.Errorf("mitigation proposal metadata must be bounded")
	}
	result := riskMitigation{
		DueTrigger: input.DueTrigger, Owner: input.Owner, Status: "proposed",
		Target: input.Target, ValidationStatus: "not_evaluated",
	}
	if input.EvidencePath != "" {
		proof, err := riskBasis(input.EvidencePath, proofs)
		if err != nil {
			return nil, fmt.Errorf("mitigation evidence: %w", err)
		}
		result.Evidence = &proof
	}
	return &result, nil
}

func validRiskText(value string, maxBytes int) bool {
	return safeText(value, maxBytes) && strings.TrimSpace(value) != ""
}
