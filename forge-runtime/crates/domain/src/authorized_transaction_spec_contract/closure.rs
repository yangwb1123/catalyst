use crate::{
    approval_record_contract::ApprovalRecord,
    capability_grant_contract::{CapabilityGrant, RequestedAction},
    kernel_decision_contract::DecisionTransaction,
};

use super::{
    AuthorizedTransactionSpecContractError, AuthorizedTransactionSpecProjectionClosure,
    CANONICALIZATION, CLOSURE_API, CLOSURE_DOMAIN, CLOSURE_KIND, CLOSURE_PREFIX, MAX_CLOSURE_BYTES,
    SUCCESS_MARKER, invalid, primitives, projection, relations, wire,
};

fn validate_local(
    value: &AuthorizedTransactionSpecProjectionClosure,
    allow_blank: bool,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if value.api_version != CLOSURE_API
        || value.canonicalization != CANONICALIZATION
        || value.kind != CLOSURE_KIND
        || value.result != SUCCESS_MARKER
    {
        return Err(invalid("projection closure constants differ"));
    }
    primitives::identity(&value.closure_id, &value.closure_sha256, allow_blank)?;
    primitives::attestations(&value.attestations)?;
    if value.attestations != value.transaction.attestations {
        return Err(invalid(
            "closure attestations differ from transaction attestations",
        ));
    }
    wire::canonical_with_max(value, MAX_CLOSURE_BYTES)?;
    Ok(())
}

fn validate_components(
    value: &AuthorizedTransactionSpecProjectionClosure,
    allow_blank: bool,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    validate_local(value, allow_blank)?;
    let expected = projection::derive_authorized_transaction_spec_unsigned_projection(
        &value.transaction,
        &value.capability_grant,
        &value.approval_records,
    )?;
    relations::validate_action_relations(
        &value.transaction,
        &value.capability_grant,
        &value.requested_action,
    )?;
    relations::validate_approval_records(&value.capability_grant, &value.approval_records)?;
    projection::validate_projection_local(&value.unsigned_spec)?;
    if value.unsigned_spec != expected {
        return Err(invalid(
            "unsigned_spec differs from exact deterministic projection",
        ));
    }
    Ok(())
}

fn blanked(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> AuthorizedTransactionSpecProjectionClosure {
    let mut blank = value.clone();
    blank.closure_id.clear();
    blank.closure_sha256.clear();
    blank
}

/// Computes the outer structural closure digest.
///
/// # Errors
///
/// Returns an error for incompatible inputs or an oversized canonical preimage.
pub fn authorized_transaction_spec_projection_closure_digest(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<String, AuthorizedTransactionSpecContractError> {
    let blank = blanked(value);
    validate_components(&blank, true)?;
    wire::domain_digest(CLOSURE_DOMAIN, &blank, MAX_CLOSURE_BYTES)
}

/// Validates one sealed exact unsigned projection closure.
///
/// # Errors
///
/// Returns an error for any invalid upstream contract, relation, projection, or digest.
pub fn validate_authorized_transaction_spec_projection_closure(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    validate_components(value, false)?;
    let digest = wire::domain_digest(CLOSURE_DOMAIN, &blanked(value), MAX_CLOSURE_BYTES)?;
    if value.closure_sha256 == digest {
        Ok(())
    } else {
        Err(invalid("closure_sha256 does not match canonical preimage"))
    }
}

/// Seals a blank-identity structural closure.
///
/// # Errors
///
/// Returns an error for nonblank identity or any incompatible declaration.
pub fn seal_authorized_transaction_spec_projection_closure(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    if !value.closure_id.is_empty() || !value.closure_sha256.is_empty() {
        return Err(invalid(
            "sealing projection closure requires blank identity",
        ));
    }
    validate_components(value, true)?;
    let mut sealed = value.clone();
    let digest = wire::domain_digest(CLOSURE_DOMAIN, &sealed, MAX_CLOSURE_BYTES)?;
    sealed.closure_id = format!("{CLOSURE_PREFIX}{digest}");
    sealed.closure_sha256 = digest;
    validate_authorized_transaction_spec_projection_closure(&sealed)?;
    Ok(sealed)
}

/// Derives and seals the complete authority-neutral structural closure.
///
/// # Errors
///
/// Returns an error when any supplied declaration is invalid or incompatible.
pub fn derive_authorized_transaction_spec_projection_closure(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    requested_action: &RequestedAction,
    approval_records: &[ApprovalRecord],
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    let unsigned_spec = projection::derive_authorized_transaction_spec_unsigned_projection(
        transaction,
        grant,
        approval_records,
    )?;
    relations::validate_action_relations(transaction, grant, requested_action)?;
    let candidate = AuthorizedTransactionSpecProjectionClosure {
        api_version: CLOSURE_API.to_owned(),
        approval_records: approval_records.to_vec(),
        attestations: transaction.attestations.clone(),
        canonicalization: CANONICALIZATION.to_owned(),
        capability_grant: grant.clone(),
        closure_id: String::new(),
        closure_sha256: String::new(),
        kind: CLOSURE_KIND.to_owned(),
        requested_action: requested_action.clone(),
        result: SUCCESS_MARKER.to_owned(),
        transaction: transaction.clone(),
        unsigned_spec,
    };
    seal_authorized_transaction_spec_projection_closure(&candidate)
}

/// Decodes exact compact canonical closure bytes.
///
/// # Errors
///
/// Returns an error for malformed, noncanonical, oversized, or invalid input.
pub fn decode_authorized_transaction_spec_projection_closure(
    bytes: &[u8],
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    let value = wire::decode_typed(bytes, MAX_CLOSURE_BYTES)?;
    validate_authorized_transaction_spec_projection_closure(&value)?;
    Ok(value)
}
