// Package roleceiling detects explicit role/effect ceiling conflicts in
// detached declarations. It does not authenticate a role or inventory, inspect
// a checkout, calculate a permission or act as a runtime enforcement point.
package roleceiling

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/capabilitygrantcontract"
)

const apiVersion = "forgeos.governance.declared-role-ceiling/v1"
const reportDomain = "forgeos.governance.declared-role-ceiling.v1\x00"
const maxSelectedAction = 192 << 10
const maxReport = 16 << 10

// Bindings are selected declaration identities, not verification of their
// provenance, currentness or authenticity.
type Bindings struct {
	ContextSHA256 string `json:"context_sha256"`
	PolicySHA256  string `json:"policy_sha256"`
	RunID         string `json:"run_id"`
	SourceSHA256  string `json:"source_tree_sha256"`
	TaskID        string `json:"task_id"`
}

// ClassifiedPath declares the classification of one exact lexical write
// target. It is not physical path, production topology or symlink evidence.
type ClassifiedPath struct {
	Class string
	Path  string
}

// Request declares one task role, one exact ADR-0056 action and optional
// output classifications. References must not be altered during projection.
type Request struct {
	ActionJSON    []byte
	ActorID       string
	Bindings      Bindings
	ImplementerID string
	Role          string
	Outputs       []ClassifiedPath
}

type projection struct {
	ActionSHA256           string   `json:"action_sha256"`
	ActorID                string   `json:"actor_id"`
	APIVersion             string   `json:"api_version"`
	Authorization          string   `json:"authorization"`
	Bindings               Bindings `json:"bindings"`
	Canonicalization       string   `json:"canonicalization"`
	CeilingStatus          string   `json:"ceiling_status"`
	DeclaredInputsSHA256   string   `json:"declared_inputs_sha256"`
	Effect                 string   `json:"effect"`
	IdentityAuthentication string   `json:"identity_authentication"`
	ReportSHA256           string   `json:"report_sha256"`
	Role                   string   `json:"role"`
	Rule                   string   `json:"rule"`
	RuntimeEnforcement     string   `json:"runtime_enforcement"`
}

// Build reuses the frozen requested-action vocabulary and compares only the
// declared role ceiling. No result is an allow decision.
func Build(input Request) ([]byte, error) {
	if err := validateRoleRequest(input); err != nil {
		return nil, err
	}
	action, err := capabilitygrantcontract.DecodeCanonicalRequestedAction(input.ActionJSON)
	if err != nil {
		return nil, fmt.Errorf("role ceiling requires an exact requested action: %w", err)
	}
	actionDigest, err := capabilitygrantcontract.RequestedActionSHA256(action)
	if err != nil {
		return nil, err
	}
	effect := action["effect_id"].(string)
	status, rule, err := applyRules(input, effect, action["resources"].([]any))
	if err != nil {
		return nil, err
	}
	binding, err := digestDeclaredInputs(input)
	if err != nil {
		return nil, err
	}
	report := projection{APIVersion: apiVersion, ActionSHA256: actionDigest, ActorID: input.ActorID,
		Authorization: "none", Bindings: input.Bindings, Canonicalization: "forgeos.canonical-json/v1",
		CeilingStatus: status, DeclaredInputsSHA256: binding, Effect: effect,
		IdentityAuthentication: "not_evaluated", Role: input.Role, Rule: rule, RuntimeEnforcement: "not_performed"}
	return seal(report)
}

// Replay requires exact reconstruction. Expected bytes never steer evaluation.
func Replay(expected []byte, input Request) error {
	if len(expected) == 0 || len(expected) > maxReport {
		return fmt.Errorf("role ceiling expected report is outside its byte bound")
	}
	raw, err := Build(input)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, expected) {
		return fmt.Errorf("role ceiling report is not the exact input reconstruction")
	}
	return nil
}

func seal(value projection) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainSHA(reportDomain, preimage)
	return json.Marshal(value)
}

func domainSHA(domain string, preimage []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(preimage)
	return hex.EncodeToString(h.Sum(nil))
}
