use serde::{Deserialize, Serialize};

use crate::{
    capability_grant_contract::{GrantBudget, IssuancePhase, RequestedAction},
    kernel_decision_contract::{DecisionAttestations, DecisionTransaction},
    proposal_bound_grant_request_contract::{ProposalBoundGrantRequest, ProposalRequestBindings},
};

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct GrantRequestSetEntry {
    pub proposal_bound_grant_request: ProposalBoundGrantRequest,
    pub requested_action: RequestedAction,
    pub transaction: DecisionTransaction,
}

#[derive(Clone, Copy, Debug, Deserialize, Eq, Ord, PartialEq, PartialOrd, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum RequestRole {
    Compensation,
    Primary,
    Verifier,
}

impl RequestRole {
    pub(super) const fn as_str(self) -> &'static str {
        match self {
            Self::Compensation => "compensation",
            Self::Primary => "primary",
            Self::Verifier => "verifier",
        }
    }
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct GrantRequestRelation {
    pub primary_request_sha256: String,
    pub request_role: RequestRole,
    pub request_sha256: String,
}

#[derive(Clone, Debug, Deserialize, Eq, PartialEq, Serialize)]
#[serde(deny_unknown_fields)]
pub struct GrantRequestSet {
    pub aggregate_budget: GrantBudget,
    pub api_version: String,
    pub approval_authentication_state: String,
    pub attestations: DecisionAttestations,
    pub authorization_decision: String,
    pub bindings: ProposalRequestBindings,
    pub budget_evaluation_state: String,
    pub canonicalization: String,
    pub entries: Vec<GrantRequestSetEntry>,
    pub expires_at_unix_ms: i64,
    pub final_risk_evaluation_state: String,
    pub grant_authentication_state: String,
    pub grant_issuance_state: String,
    pub grant_relation_matrix: Vec<GrantRequestRelation>,
    pub idempotency_key: String,
    pub issuance_phase: IssuancePhase,
    pub kind: String,
    pub persistence: String,
    pub policy_evaluation_state: String,
    pub proposal_binding_state: String,
    pub request_set_id: String,
    pub request_set_mode: String,
    pub request_set_sha256: String,
    pub requested_at_unix_ms: i64,
    pub requester_authentication_state: String,
    pub scope_evaluation_state: String,
    pub separation_of_duty_evaluation_state: String,
}
