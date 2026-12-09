package changeplanning

import "fmt"

const (
	maxRiskHazards = 64
	maxRiskOrdinal = 4
)

// RiskBands defines inclusive, ascending caller-declared thresholds on the
// product of separate likelihood and impact ordinals. Low is below MediumAt.
// The thresholds are not adopted policy and the score is not a probability.
type RiskBands struct {
	CriticalAt int64 `json:"critical_at"`
	HighAt     int64 `json:"high_at"`
	MediumAt   int64 `json:"medium_at"`
}

// RiskRequest supplies sorted, unique hazard IDs and an exact captured source
// path for the caller-declared threshold basis. Sources do not prove claims.
type RiskRequest struct {
	Bands           RiskBands
	Hazards         []HazardInput
	PolicyBasisPath string
}

type riskAssessment struct {
	AcceptanceStatus     string       `json:"acceptance_status"`
	Bands                RiskBands    `json:"bands"`
	DeclarationStatus    string       `json:"declaration_status"`
	Hazards              []riskHazard `json:"hazards"`
	HighestKnownSeverity string       `json:"highest_known_severity"`
	InherentSeverity     string       `json:"inherent_severity"`
	MitigationApplied    bool         `json:"mitigation_applied"`
	PolicyBasis          Witness      `json:"policy_basis"`
	ResidualSeverity     string       `json:"residual_severity"`
	ScoringModel         string       `json:"scoring_model"`
	Status               string       `json:"status"`
}

func projectRisk(request RiskRequest, proofs map[string]Witness) (riskAssessment, error) {
	basis, err := riskBasis(request.PolicyBasisPath, proofs)
	if err != nil {
		return riskAssessment{}, fmt.Errorf("risk threshold basis: %w", err)
	}
	if !request.Bands.valid() || len(request.Hazards) > maxRiskHazards {
		return riskAssessment{}, fmt.Errorf("risk requires increasing bounded thresholds and at most %d hazards", maxRiskHazards)
	}
	result := riskAssessment{
		AcceptanceStatus: "not_evaluated", Bands: request.Bands, DeclarationStatus: "declared_unverified",
		Hazards: make([]riskHazard, 0, len(request.Hazards)), PolicyBasis: basis,
		ScoringModel: "declared_ordinal_product_1_to_4", Status: "declared",
	}
	var strongest riskLevel
	if len(request.Hazards) == 0 {
		result.Status = "provisional"
	}
	for i, input := range request.Hazards {
		if !validLabel(input.ID) || i > 0 && request.Hazards[i-1].ID >= input.ID {
			return riskAssessment{}, fmt.Errorf("risk hazard IDs must be valid, unique and sorted")
		}
		hazard, floor, err := projectHazard(input, request.Bands, proofs)
		if err != nil {
			return riskAssessment{}, fmt.Errorf("risk hazard %s: %w", input.ID, err)
		}
		result.Hazards = append(result.Hazards, hazard)
		if hazard.InherentSeverity == riskUnknown.name() {
			result.Status = "provisional"
		}
		strongest = max(strongest, floor)
	}
	result.HighestKnownSeverity = strongest.name()
	result.InherentSeverity = riskUnknown.name()
	if result.Status == "declared" {
		result.InherentSeverity = strongest.name()
	}
	result.ResidualSeverity = result.InherentSeverity
	return result, nil
}

// riskBasis only resolves proofs produced by the captured-source binder. A
// nonempty witness binds the bytes, not their meaning, currency, or authority.
func riskBasis(path string, proofs map[string]Witness) (Witness, error) {
	proof, found := proofs[path]
	if path == "" || !found || proof.Path != path || proof.Bytes <= 0 {
		return Witness{}, fmt.Errorf("risk evidence requires an exact nonempty captured source")
	}
	return proof, nil
}

type riskLevel uint8

const (
	riskUnknown riskLevel = iota
	riskLow
	riskMedium
	riskHigh
	riskCritical
)

func (level riskLevel) name() string {
	return [...]string{"unknown", "low", "medium", "high", "critical"}[level]
}

func declaredRiskFloor(floor string) (riskLevel, bool) {
	if floor == "" {
		return riskUnknown, true
	}
	for level := riskLow; level <= riskCritical; level++ {
		if floor == level.name() {
			return level, true
		}
	}
	return riskUnknown, false
}

func (bands RiskBands) valid() bool {
	return 2 <= bands.MediumAt && bands.MediumAt < bands.HighAt && bands.HighAt < bands.CriticalAt &&
		bands.CriticalAt <= maxRiskOrdinal*maxRiskOrdinal
}

func (bands RiskBands) classify(score int64) riskLevel {
	switch {
	case score >= bands.CriticalAt:
		return riskCritical
	case score >= bands.HighAt:
		return riskHigh
	case score >= bands.MediumAt:
		return riskMedium
	default:
		return riskLow
	}
}
