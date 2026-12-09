package aadmdiscretion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"unicode/utf8"

	"forgeos/forge-core/internal/changeplanning"
)

const (
	profileAPI      = "forgeos.governance.declared-discretion-task-profile/v1"
	ruleAPI         = "forgeos.governance.declared-discretion-rule-inventory/v1"
	maxProfileBytes = 8 << 10
	maxRuleBytes    = 64 << 10
	maxRules        = 128
)

var lowerDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
var profileID = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
var ruleID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)

// TaskProfile is a caller declaration about a selected change, not a
// detector, measured risk, resolved scope, or currentness claim.
type TaskProfile struct {
	APIVersion        string   `json:"api_version"`
	ChangeID          string   `json:"change_id"`
	ContextSHA256     string   `json:"context_sha256"`
	Coverage          string   `json:"coverage"`
	DesignSHA256      string   `json:"design_sha256"`
	Kind              string   `json:"kind"`
	Observability     string   `json:"observability"`
	ProjectID         string   `json:"project_id"`
	Reversibility     string   `json:"reversibility"`
	RuleCatalogSHA256 string   `json:"rule_catalog_sha256"`
	RunID             string   `json:"run_id"`
	Scope             string   `json:"scope"`
	Surfaces          []string `json:"surfaces"`
	Uncertainty       string   `json:"uncertainty"`
}

// RuleInventory declares a closed selected set, not all repository rules.
type RuleInventory struct {
	APIVersion string `json:"api_version"`
	Rules      []Rule `json:"rules"`
}

// Rule separates level from enforcement. No declared soft rule can be
// admitted as a hard gate.
type Rule struct {
	Area        string `json:"area"`
	Enforcement string `json:"enforcement"`
	ID          string `json:"id"`
	Level       string `json:"level"`
}

func selectedDeclarations(profileRaw, rulesRaw []byte, view planningSource, ruleProof changeplanning.Witness) (TaskProfile, RuleInventory, error) {
	var task TaskProfile
	var rules RuleInventory
	if err := exactCanonical(profileRaw, &task, CanonicalTaskProfileJSON); err != nil {
		return TaskProfile{}, RuleInventory{}, fmt.Errorf("task profile: %w", err)
	}
	if err := exactCanonical(rulesRaw, &rules, CanonicalRuleInventoryJSON); err != nil {
		return TaskProfile{}, RuleInventory{}, fmt.Errorf("rule inventory: %w", err)
	}
	if task.ChangeID != view.ChangeID || task.ProjectID != view.ProjectID || task.RunID != view.RunID ||
		task.ContextSHA256 != view.Context.ContentSHA256 || task.DesignSHA256 != view.Design.ContentSHA256 ||
		task.RuleCatalogSHA256 != ruleProof.ContentSHA256 {
		return TaskProfile{}, RuleInventory{}, fmt.Errorf("task profile does not bind the exact change, context, design and rule inventory")
	}
	return task, rules, nil
}

func exactCanonical[T any](raw []byte, out *T, encode func(T) ([]byte, error)) error {
	if !utf8.Valid(raw) || json.Unmarshal(raw, out) != nil {
		return fmt.Errorf("malformed or invalid UTF-8 JSON")
	}
	validated, err := encode(*out)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, validated) {
		return fmt.Errorf("document must use the exact closed canonical JSON shape")
	}
	return nil
}

// CanonicalTaskProfileJSON serializes the closed authored input. It does not
// witness the returned bytes; Build requires their actual capture entry.
func CanonicalTaskProfileJSON(task TaskProfile) ([]byte, error) {
	if task.APIVersion != profileAPI || !known(task.Kind, "ui_adjustment", "data_migration", "other") ||
		!known(task.Coverage, "complete", "partial", "unknown") || !known(task.Observability, "scoped", "unknown") ||
		!known(task.Reversibility, "reversible", "partially_reversible", "irreversible", "unknown") ||
		!known(task.Scope, "local_component", "system", "unknown") || !known(task.Uncertainty, "bounded", "high", "unknown") {
		return nil, fmt.Errorf("unsupported task profile version or declared category")
	}
	for _, id := range []string{task.ChangeID, task.ProjectID, task.RunID} {
		if len(id) > 160 || !profileID.MatchString(id) {
			return nil, fmt.Errorf("invalid task scope identity")
		}
	}
	for _, d := range []string{task.ContextSHA256, task.DesignSHA256, task.RuleCatalogSHA256} {
		if len(d) != 64 || !lowerDigest.MatchString(d) {
			return nil, fmt.Errorf("invalid task document digest")
		}
	}
	if task.Surfaces == nil || len(task.Surfaces) > 8 || task.Coverage == "complete" && len(task.Surfaces) == 0 {
		return nil, fmt.Errorf("declared surfaces are missing or outside bounds")
	}
	for i, surface := range task.Surfaces {
		if !known(surface, "api", "backend", "data", "distributed", "operations", "policy", "security", "ui") ||
			(i > 0 && task.Surfaces[i-1] >= surface) {
			return nil, fmt.Errorf("surfaces must be exact, known, unique and sorted")
		}
	}
	return json.Marshal(task)
}

// CanonicalRuleInventoryJSON serializes the selected bounded inventory.
func CanonicalRuleInventoryJSON(inventory RuleInventory) ([]byte, error) {
	if inventory.APIVersion != ruleAPI || len(inventory.Rules) == 0 || len(inventory.Rules) > maxRules {
		return nil, fmt.Errorf("unsupported rule inventory version or size")
	}
	hasInvariant := false
	for i, rule := range inventory.Rules {
		if len(rule.ID) > 96 || !ruleID.MatchString(rule.ID) || (i > 0 && inventory.Rules[i-1].ID >= rule.ID) || !rule.valid() {
			return nil, fmt.Errorf("invalid, duplicate or unordered scoped rule")
		}
		hasInvariant = hasInvariant || rule.Level == "invariant"
	}
	if !hasInvariant {
		return nil, fmt.Errorf("selected rule inventory must retain an invariant")
	}
	return json.Marshal(inventory)
}

func (rule Rule) valid() bool {
	if !known(rule.Area, "accessibility", "data_integrity", "data_migration", "design_system", "distributed",
		"domain_modeling", "local_engineering", "release_recovery", "security_privacy") ||
		!known(rule.Level, "invariant", "contract", "policy", "heuristic", "suggestion") ||
		!known(rule.Enforcement, "hard_gate", "review_trigger", "guidance") {
		return false
	}
	if rule.Level == "invariant" {
		return rule.Enforcement == "hard_gate"
	}
	return !rule.advisory() || rule.Enforcement != "hard_gate"
}

func (rule Rule) advisory() bool {
	return rule.Level == "heuristic" || rule.Level == "suggestion"
}

func known[T comparable](value T, options ...T) bool { return slices.Contains(options, value) }
