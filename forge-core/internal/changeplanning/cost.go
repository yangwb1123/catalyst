package changeplanning

import (
	"fmt"
	"math"
	"strings"
)

const (
	costEstimated     = "estimated"
	costUnknown       = "unknown"
	costNotApplicable = "declared_not_applicable"
	costNA            = "not_applicable"
	costUnit          = "person_minutes"
)

// CandidateBands are caller-declared inclusive lower cutoffs in person-minutes.
type CandidateBands struct {
	CriticalAt int64 `json:"critical_at"`
	HighAt     int64 `json:"high_at"`
	MediumAt   int64 `json:"medium_at"`
}

// CostInput declares one category. Missing bounds are distinct from explicit zero.
type CostInput struct {
	Basis      string   `json:"basis"`
	BasisPath  string   `json:"basis_path"`
	Category   string   `json:"category"`
	Confidence string   `json:"confidence"`
	MaxMinutes *int64   `json:"max_minutes"`
	MinMinutes *int64   `json:"min_minutes"`
	Status     string   `json:"status"`
	Unknowns   []string `json:"unknowns"`
}

// CostRequest declares ranges and cites the captured source used for band calibration.
type CostRequest struct {
	BandThresholds  CandidateBands `json:"band_thresholds"`
	HorizonDays     int64          `json:"horizon_days"`
	Items           []CostInput    `json:"items"`
	PolicyBasisPath string         `json:"policy_basis_path"`
}

type costRange struct {
	MaxMinutes int64 `json:"max_minutes"`
	MinMinutes int64 `json:"min_minutes"`
}

type costItem struct {
	Band       string     `json:"band"`
	Basis      string     `json:"basis"`
	Category   string     `json:"category"`
	Confidence string     `json:"confidence"`
	Range      *costRange `json:"range"`
	Source     *Witness   `json:"source"`
	Status     string     `json:"status"`
	Unknowns   []string   `json:"unknowns"`
}

type costEstimate struct {
	Band             string         `json:"band"`
	BandPolicyStatus string         `json:"band_policy_status"`
	BandThresholds   CandidateBands `json:"band_thresholds"`
	EstimatedItems   int            `json:"estimated_items"`
	HorizonDays      int64          `json:"horizon_days"`
	Items            []costItem     `json:"items"`
	KnownSubtotal    costRange      `json:"known_subtotal"`
	PolicyBasis      Witness        `json:"policy_basis"`
	Status           string         `json:"status"`
	Total            *costRange     `json:"total"`
	Unit             string         `json:"unit"`
}

func projectCost(request CostRequest, proofs map[string]Witness) (costEstimate, error) {
	categories := [...]string{
		"cross_team_coordination", "future_maintenance", "implementation", "migration_backfill",
		"operations_support", "rollout_rollback", "test_review",
	}
	if len(request.Items) != len(categories) {
		return costEstimate{}, fmt.Errorf("cost requires exactly seven category rows")
	}
	policy, err := validateCostPolicy(request, proofs)
	if err != nil {
		return costEstimate{}, err
	}
	estimate := costEstimate{
		BandPolicyStatus: "caller_declared", BandThresholds: request.BandThresholds,
		HorizonDays: request.HorizonDays, Items: make([]costItem, 0, len(categories)),
		PolicyBasis: policy, Unit: costUnit,
	}
	hasUnknown := false
	for i, row := range request.Items {
		if row.Category != categories[i] {
			return costEstimate{}, fmt.Errorf("cost row %d must be %q", i, categories[i])
		}
		item, err := projectCostItem(row, request.BandThresholds, proofs)
		if err != nil {
			return costEstimate{}, fmt.Errorf("cost %s: %w", row.Category, err)
		}
		if err := estimate.add(item); err != nil {
			return costEstimate{}, fmt.Errorf("cost %s: %w", row.Category, err)
		}
		hasUnknown = hasUnknown || item.Status == costUnknown
	}
	return finishCost(estimate, hasUnknown), nil
}

func validateCostPolicy(request CostRequest, proofs map[string]Witness) (Witness, error) {
	if request.HorizonDays < 1 || request.HorizonDays > 36500 {
		return Witness{}, fmt.Errorf("cost horizon_days must be in [1, 36500]")
	}
	bands := request.BandThresholds
	if bands.MediumAt <= 0 || bands.MediumAt >= bands.HighAt || bands.HighAt >= bands.CriticalAt {
		return Witness{}, fmt.Errorf("cost band thresholds must be positive and strictly increasing")
	}
	if source := costSource(request.PolicyBasisPath, proofs); source != nil {
		return *source, nil
	}
	return Witness{}, fmt.Errorf("cost policy_basis_path must refer to captured evidence")
}

func costSource(path string, proofs map[string]Witness) *Witness {
	if len(path) == 0 || len(path) > maxPathBytes {
		return nil
	}
	if proof, ok := proofs[path]; ok && proof.Path == path && proof.Bytes > 0 {
		return &proof
	}
	return nil
}

func projectCostItem(row CostInput, bands CandidateBands, proofs map[string]Witness) (costItem, error) {
	item := costItem{
		Basis: row.Basis, Category: row.Category, Confidence: row.Confidence, Status: row.Status,
		Unknowns: []string{},
	}
	item.Source = costSource(row.BasisPath, proofs)
	if row.Status == costUnknown {
		if err := validateUnknownCost(row, item.Source); err != nil {
			return costItem{}, err
		}
		item.Band = costUnknown
		item.Unknowns = append(item.Unknowns, row.Unknowns...)
		return item, nil
	}
	if row.Status != costEstimated && row.Status != costNotApplicable {
		return costItem{}, fmt.Errorf("unrecognized status")
	}
	if item.Source == nil || !validCostBasis(row.Basis) || len(row.Unknowns) != 0 {
		return costItem{}, fmt.Errorf("requires bounded basis, captured basis_path, and no unknown reasons")
	}
	if row.Status == costNotApplicable {
		if row.Confidence != costNA || row.MinMinutes != nil || row.MaxMinutes != nil {
			return costItem{}, fmt.Errorf("declared_not_applicable requires not_applicable confidence and absent bounds")
		}
		item.Band = costNA
		return item, nil
	}
	if row.Confidence != "low" && row.Confidence != "medium" && row.Confidence != "high" {
		return costItem{}, fmt.Errorf("estimated confidence must be low, medium or high")
	}
	if row.MinMinutes == nil || row.MaxMinutes == nil || *row.MinMinutes < 0 || *row.MinMinutes > *row.MaxMinutes {
		return costItem{}, fmt.Errorf("estimated requires a nonnegative ordered range")
	}
	item.Range = &costRange{MaxMinutes: *row.MaxMinutes, MinMinutes: *row.MinMinutes}
	item.Band = costBand(item.Range.MaxMinutes, bands)
	return item, nil
}

func validateUnknownCost(row CostInput, source *Witness) error {
	if row.Confidence != costUnknown || row.MinMinutes != nil || row.MaxMinutes != nil {
		return fmt.Errorf("unknown requires unknown confidence and absent bounds")
	}
	if len(row.Unknowns) < 1 || len(row.Unknowns) > 16 {
		return fmt.Errorf("unknown requires 1 to 16 reason labels")
	}
	for i, reason := range row.Unknowns {
		if !validLabel(reason) || (i > 0 && reason <= row.Unknowns[i-1]) {
			return fmt.Errorf("unknown reasons must be valid, distinct, and lexicographically ordered labels")
		}
	}
	if (row.Basis != "" || row.BasisPath != "") && (source == nil || !validCostBasis(row.Basis)) {
		return fmt.Errorf("an optional unknown basis requires a captured basis_path and bounded basis")
	}
	return nil
}

func validCostBasis(basis string) bool {
	return safeText(basis, 512) && strings.TrimSpace(basis) != ""
}

func (estimate *costEstimate) add(item costItem) error {
	if item.Range != nil {
		subtotal := &estimate.KnownSubtotal
		if item.Range.MaxMinutes > math.MaxInt64-subtotal.MaxMinutes || item.Range.MinMinutes > math.MaxInt64-subtotal.MinMinutes {
			return fmt.Errorf("known subtotal exceeds signed 64-bit range")
		}
		subtotal.MaxMinutes += item.Range.MaxMinutes
		subtotal.MinMinutes += item.Range.MinMinutes
		estimate.EstimatedItems++
	}
	estimate.Items = append(estimate.Items, item)
	return nil
}

func finishCost(estimate costEstimate, hasUnknown bool) costEstimate {
	switch {
	case hasUnknown:
		estimate.Status, estimate.Band = costUnknown, costUnknown
	case estimate.EstimatedItems == 0:
		estimate.Status, estimate.Band = costNotApplicable, costNA
	default:
		total := estimate.KnownSubtotal
		estimate.Status, estimate.Total = "declared", &total
		estimate.Band = costBand(total.MaxMinutes, estimate.BandThresholds)
	}
	return estimate
}

func costBand(maxMinutes int64, bands CandidateBands) string {
	switch {
	case maxMinutes >= bands.CriticalAt:
		return "critical"
	case maxMinutes >= bands.HighAt:
		return "high"
	case maxMinutes >= bands.MediumAt:
		return "medium"
	default:
		return "low"
	}
}
