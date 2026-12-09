mod closure;
mod model;
mod primitives;
mod profile;
mod projection;
mod relations;
mod wire;

use std::fmt;

pub use closure::{
    authorized_transaction_spec_projection_closure_digest,
    decode_authorized_transaction_spec_projection_closure,
    derive_authorized_transaction_spec_projection_closure,
    seal_authorized_transaction_spec_projection_closure,
    validate_authorized_transaction_spec_projection_closure,
};
pub use model::*;
pub use projection::{
    authorized_transaction_spec_unsigned_projection_digest,
    decode_authorized_transaction_spec_unsigned_projection,
    derive_authorized_transaction_spec_unsigned_projection,
    seal_authorized_transaction_spec_unsigned_projection,
    validate_authorized_transaction_spec_unsigned_projection,
};
pub use wire::canonical_json;

pub const MAX_PROJECTION_BYTES: usize = 2_097_152;
pub const MAX_REQUESTED_ACTION_BYTES: usize = 2_097_152;
pub const MAX_CLOSURE_BYTES: usize = 41_943_040;
pub const SUCCESS_MARKER: &str =
    "STRUCTURALLY_VALID_UNSIGNED_AUTHORIZED_TRANSACTION_SPEC_PROJECTION_V1";

pub(super) const CANONICALIZATION: &str = "forgeos.canonical-json/v1";
pub(super) const PROJECTION_API: &str =
    "forgeos.aadm.authorized-transaction-spec-unsigned-projection/v1";
pub(super) const PROJECTION_KIND: &str = "AuthorizedTransactionSpecUnsignedProjection";
pub(super) const PROJECTION_MODE: &str = "unsigned_pre_signing_structural_projection_only";
pub(super) const PROJECTION_DOMAIN: &[u8] =
    b"forgeos.aadm.authorized-transaction-spec-unsigned-projection.v1\0";
pub(super) const CLOSURE_API: &str =
    "forgeos.aadm.authorized-transaction-spec-projection-closure/v1";
pub(super) const CLOSURE_KIND: &str = "AuthorizedTransactionSpecProjectionClosure";
pub(super) const CLOSURE_PREFIX: &str = "authorized-transaction-spec-projection-closure-";
pub(super) const CLOSURE_DOMAIN: &[u8] =
    b"forgeos.aadm.authorized-transaction-spec-projection-closure.v1\0";

#[derive(Clone, Debug, Eq, PartialEq)]
pub struct AuthorizedTransactionSpecContractError {
    pub message: String,
}

impl fmt::Display for AuthorizedTransactionSpecContractError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.message)
    }
}

impl std::error::Error for AuthorizedTransactionSpecContractError {}

pub(super) fn invalid(message: impl Into<String>) -> AuthorizedTransactionSpecContractError {
    AuthorizedTransactionSpecContractError {
        message: message.into(),
    }
}

#[cfg(test)]
mod tests;
