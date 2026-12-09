use serde::{Deserialize, Serialize};

use crate::{
    authorized_transaction_spec_contract::AuthorizedTransactionSpecProjectionClosure,
    capability_grant_contract::{
        ApprovalRef, CapabilityIdentity, GrantBudget, GrantScope, GrantTaskBinding, IssuancePhase,
        Principal, SeparationOfDuty, UsagePolicy,
    },
    kernel_decision_contract::DecisionAttestations,
};

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ProposalReference {
    pub decision_transaction_id: String,
    pub decision_transaction_sha256: String,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ProposalRequestBindings {
    pub context_sha256: String,
    pub impact_sha256: String,
    pub plan_sha256: String,
    pub policy_sha256: String,
    pub risk_sha256: String,
    pub source_revision: String,
    pub source_tree_sha256: String,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ProposalBoundGrantRequest {
    pub api_version: String,
    pub approval_authentication_state: String,
    pub approval_refs: Vec<ApprovalRef>,
    pub attestations: DecisionAttestations,
    pub authorization_decision: String,
    pub bindings: ProposalRequestBindings,
    pub budget: GrantBudget,
    pub canonicalization: String,
    pub capability: CapabilityIdentity,
    pub expires_at_unix_ms: i64,
    pub grant_authentication_state: String,
    pub idempotency_key: String,
    pub issuance_phase: IssuancePhase,
    pub kind: String,
    pub proposal_binding_state: String,
    pub proposal_ref: ProposalReference,
    pub request_id: String,
    pub request_mode: String,
    pub request_sha256: String,
    pub requested_action_sha256: String,
    pub requested_at_unix_ms: i64,
    pub requested_ttl_ms: i64,
    pub requester_authentication_state: String,
    pub scope: GrantScope,
    pub selected_option_id: String,
    pub separation_of_duty: SeparationOfDuty,
    pub subject: Principal,
    pub task_binding: GrantTaskBinding,
    pub usage_policy: UsagePolicy,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct ProposalBoundGrantRequestClosure {
    pub api_version: String,
    pub approval_envelope_sha256s: Vec<String>,
    pub ats_projection_closure: AuthorizedTransactionSpecProjectionClosure,
    pub attestations: DecisionAttestations,
    pub canonicalization: String,
    pub closure_id: String,
    pub closure_sha256: String,
    pub grant_envelope_sha256: String,
    pub kind: String,
    pub proposal_bound_grant_request: ProposalBoundGrantRequest,
    pub result: String,
}
