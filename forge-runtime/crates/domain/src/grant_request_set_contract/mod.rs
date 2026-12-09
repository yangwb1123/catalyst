mod action;
mod matrix;
mod model;
mod profile;
mod relations;
mod request_set;
mod wire;

use std::fmt;

pub use model::*;
pub use request_set::{
    decode_grant_request_set, grant_request_set_digest, seal_grant_request_set,
    validate_grant_request_set,
};
pub use wire::canonical_json;

pub const MAX_SET_BYTES: usize = 67_108_864;
pub const MAX_JSON_NODES: usize = 1_000_000;
pub const MAX_ENTRIES: usize = 64;
pub const MAX_VALIDITY_MS: i64 = 300_000;
pub const SUCCESS_MARKER: &str = "STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1";

pub(super) const CANONICALIZATION: &str = "forgeos.canonical-json/v1";
pub(super) const SET_API: &str = "forgeos.aadm.grant-request-set/v1";
pub(super) const SET_KIND: &str = "GrantRequestSet";
pub(super) const SET_MODE: &str = "authority_neutral_proposal_bound_preissuance_aggregation_only";
pub(super) const SET_DOMAIN: &[u8] = b"forgeos.aadm.grant-request-set.v1\0";
pub(super) const SET_PREFIX: &str = "grant-request-set-";
pub(super) const NOT_EVALUATED: &str = "not_evaluated";
pub(super) const PROPOSAL_BINDING_STATE: &str = "structurally_bound_unauthenticated";

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct GrantRequestSetContractError {
    pub message: String,
}

impl fmt::Display for GrantRequestSetContractError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for GrantRequestSetContractError {}

pub(super) fn invalid(message: impl Into<String>) -> GrantRequestSetContractError {
    GrantRequestSetContractError {
        message: message.into(),
    }
}

#[cfg(test)]
mod tests;
