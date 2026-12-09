mod closure;
mod model;
mod primitives;
mod profile;
mod relations;
mod request;
mod wire;

use std::fmt;

pub use closure::{
    decode_proposal_bound_grant_request_closure, derive_proposal_bound_grant_request_closure,
    proposal_bound_grant_request_closure_digest, seal_proposal_bound_grant_request_closure,
    validate_proposal_bound_grant_request_closure,
};
pub use model::*;
pub use relations::{
    approval_envelope_digests, derive_proposal_bound_grant_request, grant_envelope_digest,
    validate_proposal_bound_grant_request_relations,
};
pub use request::{
    decode_proposal_bound_grant_request, proposal_bound_grant_request_digest,
    seal_proposal_bound_grant_request, validate_proposal_bound_grant_request,
};
pub use wire::canonical_json;

pub const MAX_REQUEST_BYTES: usize = 4_194_304;
pub const MAX_CLOSURE_BYTES: usize = 50_331_648;
pub const MAX_JSON_NODES: usize = 1_000_000;
pub const MAX_REQUEST_VALIDITY_MS: i64 = 300_000;
pub const MAX_REQUESTED_TTL_MS: i64 = 86_400_000;
pub const MAX_APPROVAL_RECORDS: usize = 32;
pub const SUCCESS_MARKER: &str = "STRUCTURALLY_VALID_PROPOSAL_BOUND_GRANT_REQUEST_V1";

pub(super) const CANONICALIZATION: &str = "forgeos.canonical-json/v1";
pub(super) const REQUEST_API: &str = "forgeos.aadm.proposal-bound-grant-request/v1";
pub(super) const REQUEST_KIND: &str = "ProposalBoundGrantRequest";
pub(super) const REQUEST_DOMAIN: &[u8] = b"forgeos.aadm.proposal-bound-grant-request.v1\0";
pub(super) const REQUEST_PREFIX: &str = "proposal-bound-grant-request-";
pub(super) const REQUEST_MODE: &str = "authority_neutral_structural_proposal_binding_only";
pub(super) const CLOSURE_API: &str = "forgeos.aadm.proposal-bound-grant-request-closure/v1";
pub(super) const CLOSURE_KIND: &str = "ProposalBoundGrantRequestClosure";
pub(super) const CLOSURE_DOMAIN: &[u8] = b"forgeos.aadm.proposal-bound-grant-request-closure.v1\0";
pub(super) const CLOSURE_PREFIX: &str = "proposal-bound-grant-request-closure-";
pub(super) const GRANT_ENVELOPE_DOMAIN: &[u8] =
    b"forgeos.aadm.proposal-bound-grant-request.grant-envelope.v1\0";
pub(super) const APPROVAL_ENVELOPE_DOMAIN: &[u8] =
    b"forgeos.aadm.proposal-bound-grant-request.approval-envelope.v1\0";
pub(super) const PROPOSAL_BINDING_STATE: &str = "structurally_bound_unauthenticated";
pub(super) const AUTHENTICATION_STATE: &str = "not_evaluated";
pub(super) const AUTHORIZATION_DECISION: &str = "none";
pub(super) const PROPOSAL_ARTIFACT_KIND: &str = "decision-transaction-proposal-v1";

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct ProposalBoundGrantRequestContractError {
    pub message: String,
}

impl fmt::Display for ProposalBoundGrantRequestContractError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for ProposalBoundGrantRequestContractError {}

pub(super) fn invalid(message: impl Into<String>) -> ProposalBoundGrantRequestContractError {
    ProposalBoundGrantRequestContractError {
        message: message.into(),
    }
}

#[cfg(test)]
mod tests;
