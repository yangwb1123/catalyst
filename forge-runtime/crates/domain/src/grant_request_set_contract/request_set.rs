use super::{
    GrantRequestSet, GrantRequestSetContractError, MAX_SET_BYTES, SET_DOMAIN, SET_PREFIX, invalid,
    relations, wire,
};

fn blanked(value: &GrantRequestSet) -> GrantRequestSet {
    let mut blank = value.clone();
    blank.request_set_id.clear();
    blank.request_set_sha256.clear();
    blank
}

/// Computes the set self digest over its blank-identity canonical form.
///
/// # Errors
///
/// Returns an error when the set declaration is invalid or oversized.
pub fn grant_request_set_digest(
    value: &GrantRequestSet,
) -> Result<String, GrantRequestSetContractError> {
    let blank = blanked(value);
    relations::validate_body(&blank, true)?;
    wire::domain_digest(SET_DOMAIN, &blank, MAX_SET_BYTES)
}

/// Validates one sealed authority-neutral `GrantRequestSet`.
///
/// # Errors
///
/// Returns an error for invalid shape, relations, vocabulary, profile, or identity.
pub fn validate_grant_request_set(
    value: &GrantRequestSet,
) -> Result<(), GrantRequestSetContractError> {
    relations::validate_body(value, false)?;
    wire::canonical_with_max(value, MAX_SET_BYTES)?;
    if value.request_set_sha256 == grant_request_set_digest(value)? {
        Ok(())
    } else {
        Err(invalid(
            "request_set_sha256 does not match the canonical preimage",
        ))
    }
}

/// Seals a set whose identity fields are both blank.
///
/// # Errors
///
/// Returns an error for nonblank identity or any invalid declaration.
pub fn seal_grant_request_set(
    value: &GrantRequestSet,
) -> Result<GrantRequestSet, GrantRequestSetContractError> {
    if !value.request_set_id.is_empty() || !value.request_set_sha256.is_empty() {
        return Err(invalid(
            "sealing GrantRequestSet requires blank identity fields",
        ));
    }
    relations::validate_body(value, true)?;
    let mut sealed = value.clone();
    let digest = grant_request_set_digest(&sealed)?;
    sealed.request_set_id = format!("{SET_PREFIX}{digest}");
    sealed.request_set_sha256 = digest;
    validate_grant_request_set(&sealed)?;
    Ok(sealed)
}

/// Decodes exact compact canonical bytes and validates the sealed set.
///
/// # Errors
///
/// Returns an error for malformed, noncanonical, oversized, or invalid input.
pub fn decode_grant_request_set(
    bytes: &[u8],
) -> Result<GrantRequestSet, GrantRequestSetContractError> {
    let value = wire::decode_typed(bytes, MAX_SET_BYTES)?;
    validate_grant_request_set(&value)?;
    Ok(value)
}
