package aadmdiscretion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"forgeos/forge-core/internal/minimalunsatisfiedcore"
)

const (
	conflictWireAPI      = "forgeos.governance.source-bound-rule-conflict-preview/v1"
	conflictWireDomain   = "forgeos.governance.source-bound-rule-conflict-preview.v1\x00"
	conflictRuleDomain   = "forgeos.governance.source-bound-rule-conflict-rule.v1\x00"
	conflictPolicyDomain = "forgeos.governance.source-bound-rule-conflict-policy-identity.v1\x00"
	maxConflictRequest   = 384 << 10
	maxConflictReport    = 640 << 10
	maxConflictRules     = 32
)

// HardRuleSubject is a declared finite constraint subject reconstructed from
// the selected Rule Field. Task and world identity are explicit caller values.
type HardRuleSubject struct {
	Binding     minimalunsatisfiedcore.Binding
	Constraints []minimalunsatisfiedcore.Constraint
	RuleRefs    []HardRuleRef
}

// HardRuleRef maps one exact digest-domain matrix constraint to its original
// literal Rule Field ID, without folding names or resolving external rules.
type HardRuleRef struct {
	ConstraintID string `json:"constraint_id"`
	RuleID       string `json:"rule_id"`
	Selection    string `json:"selection"`
}

type conflictPreview struct {
	APIVersion        string          `json:"api_version"`
	Authorization     string          `json:"authorization"`
	Canonicalization  string          `json:"canonicalization"`
	DiscretionPreview json.RawMessage `json:"discretion_preview"`
	FiniteConflict    json.RawMessage `json:"finite_conflict"`
	HardRuleRefs      []HardRuleRef   `json:"hard_rule_refs"`
	ReportSHA256      string          `json:"report_sha256"`
	Scope             string          `json:"scope"`
}

// PrepareHardRuleSubject returns the exact selected hard inventory for matrix
// authors. Inapplicability has not been proven for a retained hard gate: its
// cells must stay UNKNOWN. Nothing here evaluates the declared constraints.
func PrepareHardRuleSubject(request Request, taskID, worldSHA256 string) (HardRuleSubject, error) {
	_, subject, err := ruleSubject(request, taskID, worldSHA256)
	return subject, err
}

// BuildHardConflict rebuilds the source-bound Rule Field and requires the
// exact corresponding closed core matrix. No caller output or flat policy
// ordering may select a different or smaller hard inventory.
func BuildHardConflict(request Request, matrixJSON []byte) ([]byte, error) {
	if len(matrixJSON) == 0 || len(matrixJSON) > maxConflictRequest {
		return nil, fmt.Errorf("selected conflict matrix is outside bounds")
	}
	var matrix minimalunsatisfiedcore.Request
	if err := json.Unmarshal(matrixJSON, &matrix); err != nil {
		return nil, fmt.Errorf("selected conflict matrix is malformed")
	}
	previewRaw, subject, err := ruleSubject(request, matrix.Binding.TaskID, matrix.Binding.WorldSHA256)
	if err != nil {
		return nil, err
	}
	if matrix.Binding != subject.Binding || !slices.Equal(matrix.Constraints, subject.Constraints) {
		return nil, fmt.Errorf("conflict matrix does not bind the exact selected design, scope and hard rule inventory")
	}
	if err := checkPendingHardRules(matrix, subject.RuleRefs); err != nil {
		return nil, err
	}
	core, err := minimalunsatisfiedcore.Build(matrixJSON)
	if err != nil {
		return nil, err
	}
	return sealConflict(conflictPreview{APIVersion: conflictWireAPI, Authorization: "none",
		Canonicalization: "forgeos.canonical-json/v1", DiscretionPreview: previewRaw,
		FiniteConflict: core, HardRuleRefs: subject.RuleRefs, Scope: "selected_design_and_declared_matrix_only"})
}

// ReplayHardConflict compares the exact rebuilt preview and never reads inputs
// or decisions from the expected result.
func ReplayHardConflict(expected []byte, request Request, matrixJSON []byte) error {
	if len(expected) == 0 || len(expected) > maxConflictReport {
		return fmt.Errorf("expected conflict report is outside bounds")
	}
	raw, err := BuildHardConflict(request, matrixJSON)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, expected) {
		return fmt.Errorf("conflict report differs from exact reconstruction")
	}
	return nil
}

func ruleSubject(request Request, taskID, world string) ([]byte, HardRuleSubject, error) {
	// Apply the existing core-binding constraints before exposing an author
	// result, without requiring a fabricated candidate or world proof.
	if len(taskID) > 96 || !profileID.MatchString(taskID) || !lowerDigest.MatchString(world) {
		return nil, HardRuleSubject{}, fmt.Errorf("conflict subject requires bounded declared task and world identities")
	}
	previewRaw, err := Build(request)
	if err != nil {
		return nil, HardRuleSubject{}, err
	}
	var preview report
	if err := json.Unmarshal(previewRaw, &preview); err != nil || len(preview.ChangeID) > 96 || len(preview.ProjectID) > 96 {
		return nil, HardRuleSubject{}, fmt.Errorf("source-bound rule preview is not usable as a core subject")
	}
	subject := HardRuleSubject{Binding: minimalunsatisfiedcore.Binding{
		ArtifactSHA256: planningFileSHA(request, request.Planning.DesignPath),
		ChangeID:       preview.ChangeID, ContextSHA256: planningFileSHA(request, request.Planning.ContextPath),
		PolicySHA256: rawSHA([]byte(conflictPolicyDomain + preview.ReportSHA256)), ProjectID: preview.ProjectID,
		SourceSHA256: preview.SourceManifestSHA256, TaskID: taskID, WorldSHA256: world,
	}}
	addHardRules(&subject, preview.RuleField.Activated, "activated")
	addHardRules(&subject, preview.RuleField.RetainedHard, "pending_applicability")
	if len(subject.Constraints) == 0 || len(subject.Constraints) > maxConflictRules {
		return nil, HardRuleSubject{}, fmt.Errorf("selected Rule Field has no hard rules or exceeds the finite matrix bound")
	}
	slices.SortFunc(subject.Constraints, func(a, b minimalunsatisfiedcore.Constraint) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(subject.RuleRefs, func(a, b HardRuleRef) int { return strings.Compare(a.ConstraintID, b.ConstraintID) })
	return previewRaw, subject, nil
}

func planningFileSHA(request Request, path string) string {
	for _, file := range request.Planning.Evidence {
		if file.Path == path {
			return rawSHA(file.Content) // Build already verified exact preimages.
		}
	}
	return ""
}

func addHardRules(subject *HardRuleSubject, rules []ruleSelection, state string) {
	for _, selected := range rules {
		if selected.Enforcement != "hard_gate" {
			continue
		}
		// All four fields were validated against closed ASCII text vocabularies.
		exact, _ := json.Marshal(Rule{selected.Area, selected.Enforcement, selected.ID, selected.Level})
		binding := rawSHA(append([]byte(conflictRuleDomain+subject.Binding.PolicySHA256+"\x00"), exact...))
		id := "rule-" + binding
		subject.Constraints = append(subject.Constraints, minimalunsatisfiedcore.Constraint{
			AuthorityLevel: selected.Level, ID: id, SHA256: binding, Enforcement: "hard_gate"})
		subject.RuleRefs = append(subject.RuleRefs, HardRuleRef{ConstraintID: id, RuleID: selected.ID, Selection: state})
	}
}

func checkPendingHardRules(matrix minimalunsatisfiedcore.Request, refs []HardRuleRef) error {
	pending := make(map[string]bool)
	for _, ref := range refs {
		if ref.Selection == "pending_applicability" {
			pending[ref.ConstraintID] = true
		}
	}
	for _, row := range matrix.Evaluations {
		for _, cell := range row.Results {
			if pending[cell.ConstraintID] && cell.Status != minimalunsatisfiedcore.Unknown {
				return fmt.Errorf("hard rule whose applicability is pending requires UNKNOWN for every candidate")
			}
		}
	}
	return nil
}

func sealConflict(value conflictPreview) ([]byte, error) {
	value.ReportSHA256 = ""
	raw, err := canonicalWire(value)
	if err != nil || len(raw) > maxConflictReport-64 {
		return nil, fmt.Errorf("bound conflict report is outside its byte limit")
	}
	value.ReportSHA256 = rawSHA(append([]byte(conflictWireDomain), raw...))
	return canonicalWire(value)
}
