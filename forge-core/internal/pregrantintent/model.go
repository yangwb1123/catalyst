// Package pregrantintent builds one canonical pre-Grant local-read intent.
// It does not resolve current state, read any resource or proof, authenticate
// a principal or issue an approval, Grant, signature, or effect.
package pregrantintent

import (
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

const (
	PlanAPI   = "forgeos.aadm.pre-grant-plan-payload/v1"
	IntentAPI = "forgeos.aadm.pre-grant-transaction-intent/v1"
	ReadOnly  = "repo_read_only"
	NoCAS     = "not_applicable_read_only"

	canonicalization   = "forgeos.canonical-json/v1"
	planDomain         = "forgeos.aadm.pre-grant-plan-payload.v1"
	intentDomain       = "forgeos.aadm.pre-grant-transaction-intent.v1"
	maxTransaction     = 256 << 10
	maxAction          = 32 << 10
	maxReceipt         = 16 << 10
	maxPayload         = 16 << 10
	maxIntent          = 64 << 10
	maxReadBytes       = int64(1 << 20)
	maxExpectedVersion = int64(1<<53 - 1)
	maxReceiptAgeMS    = int64(60_000)
	maxTimeoutMS       = int64(10_000)
	maxObligations     = 8
)

// Inputs contain four exact canonical preimages. Callers must keep them
// unchanged during a call. No Grant, Approval, post-Grant spec, or asserted
// proof result is an input to this profile.
type Inputs struct {
	DecisionTransactionJSON []byte
	RequestedActionJSON     []byte
	ReadArtifactReceiptJSON []byte
	PlanPayloadJSON         []byte
}

// PlanPayload contains expected versions, not an observed world. Its digest
// does not depend on a proposal, an issuer decision or a subsequent effect.
type PlanPayload struct {
	APIVersion           string            `json:"api_version"`
	Canonicalization     string            `json:"canonicalization"`
	CAS                  CASDeclaration    `json:"cas"`
	ExpectedWorldVersion int64             `json:"expected_world_version"`
	Mode                 string            `json:"mode"`
	Reads                []ReadExpectation `json:"reads"`
	VersionSourceRef     string            `json:"version_source_ref"`
	Writes               []string          `json:"writes"`
}

type CASDeclaration struct {
	Applicability string   `json:"applicability"`
	Preconditions []string `json:"preconditions"`
}

type ReadExpectation struct {
	ContentBytes            int64                 `json:"content_bytes"`
	ContentSHA256           string                `json:"content_sha256"`
	ExpectedResourceVersion int64                 `json:"expected_resource_version"`
	Path                    string                `json:"path"`
	Receipt                 op.ArtifactReceiptRef `json:"receipt"`
}

type causeRefs struct {
	GoalAtomRef          kd.AtomRef   `json:"goal_atom_ref"`
	GuardAtomRefs        []kd.AtomRef `json:"guard_atom_refs"`
	SelectionBasisSHA256 string       `json:"selection_basis_sha256"`
	TriggerAtomRefs      []kd.AtomRef `json:"trigger_atom_refs"`
}

type intent struct {
	AccountableOwner          op.Principal           `json:"accountable_owner"`
	Actor                     op.Principal           `json:"actor"`
	APIVersion                string                 `json:"api_version"`
	Authorization             string                 `json:"authorization"`
	Bindings                  op.OperationalBindings `json:"bindings"`
	Budget                    kd.Budget              `json:"budget"`
	Canonicalization          string                 `json:"canonicalization"`
	Capability                op.CapabilityIdentity  `json:"capability"`
	Causality                 causeRefs              `json:"causality"`
	Compensation              kd.Compensation        `json:"compensation"`
	CompletionCondition       kd.CompletionCondition `json:"completion_condition"`
	CreatedAtUnixMS           int64                  `json:"created_at_unix_ms"`
	DecisionTransactionID     string                 `json:"decision_transaction_id"`
	DecisionTransactionSHA256 string                 `json:"decision_transaction_sha256"`
	DeclaredGrantRecipient    op.Principal           `json:"declared_grant_recipient"`
	EffectState               string                 `json:"effect_state"`
	IdempotencyKey            string                 `json:"idempotency_key"`
	IntentSHA256              string                 `json:"intent_sha256"`
	Plan                      PlanPayload            `json:"plan"`
	PlanSHA256                string                 `json:"plan_sha256"`
	ProofObligations          []kd.ProofObligation   `json:"proof_obligations"`
	ProofState                string                 `json:"proof_state"`
	RequestedActionSHA256     string                 `json:"requested_action_sha256"`
	SelectedOptionID          string                 `json:"selected_option_id"`
	TaskBinding               op.TaskBinding         `json:"task_binding"`
	Verifier                  kd.Verifier            `json:"verifier"`
	WorldState                string                 `json:"world_state"`
}
