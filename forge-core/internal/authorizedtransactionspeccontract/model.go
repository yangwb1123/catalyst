package authorizedtransactionspeccontract

import (
	"encoding/json"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

type ApprovalRef struct {
	ApprovalID      string `json:"approval_id"`
	ApprovalSHA256  string `json:"approval_sha256"`
	AuthorityDomain string `json:"authority_domain"`
}

type ApprovalPolicy struct {
	AuthorityDomains        []string      `json:"authority_domains"`
	PolicyState             string        `json:"policy_state"`
	RecordRefs              []ApprovalRef `json:"record_refs"`
	RequiredThreshold       *int64        `json:"required_threshold"`
	SeparationOfDutiesProof *string       `json:"separation_of_duties_proof"`
}

type UnsignedProjection struct {
	AccountableOwner              op.Principal            `json:"accountable_owner"`
	Actor                         op.Principal            `json:"actor"`
	APIVersion                    string                  `json:"api_version"`
	ApprovalPolicy                ApprovalPolicy          `json:"approval_policy"`
	Attestations                  kd.DecisionAttestations `json:"attestations"`
	AuthorizationDecision         string                  `json:"authorization_decision"`
	AuthorizationReceiptID        *string                 `json:"authorization_receipt_id"`
	Bindings                      op.OperationalBindings  `json:"bindings"`
	Budget                        kd.Budget               `json:"budget"`
	Canonicalization              string                  `json:"canonicalization"`
	CapabilityGrantRef            op.CapabilityGrantRef   `json:"capability_grant_ref"`
	Compensation                  kd.Compensation         `json:"compensation"`
	CompletionCondition           kd.CompletionCondition  `json:"completion_condition"`
	CreatedAtUnixMS               int64                   `json:"created_at_unix_ms"`
	DecisionTransactionID         string                  `json:"decision_transaction_id"`
	GoalAtomRef                   kd.AtomRef              `json:"goal_atom_ref"`
	GrantIssuanceReceiptID        *string                 `json:"grant_issuance_receipt_id"`
	GuardAtomRefs                 []kd.AtomRef            `json:"guard_atom_refs"`
	IdempotencyKey                string                  `json:"idempotency_key"`
	KernelSignature               *string                 `json:"kernel_signature"`
	Kind                          string                  `json:"kind"`
	Options                       []kd.DecisionOption     `json:"options"`
	ProjectionMode                string                  `json:"projection_mode"`
	ProofObligations              []kd.ProofObligation    `json:"proof_obligations"`
	ProposalAuthorityBindingState string                  `json:"proposal_authority_binding_state"`
	ProposalSHA256                string                  `json:"proposal_sha256"`
	ReadArtifactReceiptRefs       []op.ArtifactReceiptRef `json:"read_artifact_receipt_refs"`
	SelectedOptionID              string                  `json:"selected_option_id"`
	SelectionBasisSHA256          string                  `json:"selection_basis_sha256"`
	SpecSHA256                    string                  `json:"spec_sha256"`
	TaskBinding                   op.TaskBinding          `json:"task_binding"`
	TriggerAtomRefs               []kd.AtomRef            `json:"trigger_atom_refs"`
	Verifier                      kd.Verifier             `json:"verifier"`
	WritePreconditions            []kd.WritePrecondition  `json:"write_preconditions"`
	WriteSlots                    []string                `json:"write_slots"`
}

type ProjectionClosure struct {
	APIVersion       string                  `json:"api_version"`
	ApprovalRecords  []json.RawMessage       `json:"approval_records"`
	Attestations     kd.DecisionAttestations `json:"attestations"`
	Canonicalization string                  `json:"canonicalization"`
	CapabilityGrant  json.RawMessage         `json:"capability_grant"`
	ClosureID        string                  `json:"closure_id"`
	ClosureSHA256    string                  `json:"closure_sha256"`
	Kind             string                  `json:"kind"`
	RequestedAction  json.RawMessage         `json:"requested_action"`
	Result           string                  `json:"result"`
	Transaction      kd.DecisionTransaction  `json:"transaction"`
	UnsignedSpec     UnsignedProjection      `json:"unsigned_spec"`
}
