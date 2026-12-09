use serde::{Deserialize, Serialize};

use crate::{
    approval_record_contract::ApprovalRecord,
    capability_grant_contract::{ApprovalRef, CapabilityGrant, RequestedAction},
    kernel_decision_contract::{
        AtomRef, Budget, Compensation, CompletionCondition, DecisionAttestations, DecisionOption,
        DecisionTransaction, ProofObligation, Verifier, WritePrecondition,
    },
    kernel_operational_contract::{
        ArtifactReceiptRef, CapabilityGrantRef, OperationalBindings, Principal, TaskBinding,
    },
};

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ApprovalPolicyProjection {
    pub authority_domains: Vec<String>,
    pub policy_state: String,
    pub record_refs: Vec<ApprovalRef>,
    pub required_threshold: Option<i64>,
    pub separation_of_duties_proof: Option<()>,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct AuthorizedTransactionSpecUnsignedProjection {
    pub accountable_owner: Principal,
    pub actor: Principal,
    pub api_version: String,
    pub approval_policy: ApprovalPolicyProjection,
    pub attestations: DecisionAttestations,
    pub authorization_decision: String,
    pub authorization_receipt_id: Option<String>,
    pub bindings: OperationalBindings,
    pub budget: Budget,
    pub canonicalization: String,
    pub capability_grant_ref: CapabilityGrantRef,
    pub compensation: Compensation,
    pub completion_condition: CompletionCondition,
    pub created_at_unix_ms: i64,
    pub decision_transaction_id: String,
    pub goal_atom_ref: AtomRef,
    pub grant_issuance_receipt_id: Option<String>,
    pub guard_atom_refs: Vec<AtomRef>,
    pub idempotency_key: String,
    pub kernel_signature: Option<()>,
    pub kind: String,
    pub options: Vec<DecisionOption>,
    pub projection_mode: String,
    pub proof_obligations: Vec<ProofObligation>,
    pub proposal_authority_binding_state: String,
    pub proposal_sha256: String,
    pub read_artifact_receipt_refs: Vec<ArtifactReceiptRef>,
    pub selected_option_id: String,
    pub selection_basis_sha256: String,
    pub spec_sha256: String,
    pub task_binding: TaskBinding,
    pub trigger_atom_refs: Vec<AtomRef>,
    pub verifier: Verifier,
    pub write_preconditions: Vec<WritePrecondition>,
    pub write_slots: Vec<String>,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct AuthorizedTransactionSpecProjectionClosure {
    pub api_version: String,
    pub approval_records: Vec<ApprovalRecord>,
    pub attestations: DecisionAttestations,
    pub canonicalization: String,
    pub capability_grant: CapabilityGrant,
    pub closure_id: String,
    pub closure_sha256: String,
    pub kind: String,
    pub requested_action: RequestedAction,
    pub result: String,
    pub transaction: DecisionTransaction,
    pub unsigned_spec: AuthorizedTransactionSpecUnsignedProjection,
}
