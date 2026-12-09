use super::{
    MAX_REQUEST_BYTES, ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError,
    REQUEST_DOMAIN, REQUEST_PREFIX, invalid, primitives, wire,
};

fn blanked(value: &ProposalBoundGrantRequest) -> ProposalBoundGrantRequest {
    let mut blank = value.clone();
    blank.request_id.clear();
    blank.request_sha256.clear();
    blank
}

/// Computes the request self digest over its blank-identity canonical form.
///
/// # Errors
///
/// Returns an error when the request declaration is invalid or oversized.
pub fn proposal_bound_grant_request_digest(
    value: &ProposalBoundGrantRequest,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    let blank = blanked(value);
    primitives::validate_request_shape(&blank, true)?;
    wire::domain_digest(REQUEST_DOMAIN, &blank, MAX_REQUEST_BYTES)
}

/// Validates one sealed proposal-bound Grant request.
///
/// # Errors
///
/// Returns an error for invalid shape, vocabulary, canonical profile, or identity.
pub fn validate_proposal_bound_grant_request(
    value: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    primitives::validate_request_shape(value, false)?;
    wire::canonical_with_max(value, MAX_REQUEST_BYTES)?;
    let digest = proposal_bound_grant_request_digest(value)?;
    if value.request_sha256 == digest {
        Ok(())
    } else {
        Err(invalid(
            "request_sha256 does not match the canonical preimage",
        ))
    }
}

/// Seals a request whose identity fields are both blank.
///
/// # Errors
///
/// Returns an error for nonblank identity or any invalid request declaration.
pub fn seal_proposal_bound_grant_request(
    value: &ProposalBoundGrantRequest,
) -> Result<ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError> {
    if !value.request_id.is_empty() || !value.request_sha256.is_empty() {
        return Err(invalid("sealing a request requires blank identity fields"));
    }
    primitives::validate_request_shape(value, true)?;
    let mut sealed = value.clone();
    let digest = proposal_bound_grant_request_digest(&sealed)?;
    sealed.request_id = format!("{REQUEST_PREFIX}{digest}");
    sealed.request_sha256 = digest;
    validate_proposal_bound_grant_request(&sealed)?;
    Ok(sealed)
}

/// Decodes exact compact canonical request bytes and validates the sealed request.
///
/// # Errors
///
/// Returns an error for malformed, noncanonical, oversized, or invalid input.
pub fn decode_proposal_bound_grant_request(
    bytes: &[u8],
) -> Result<ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError> {
    let value = wire::decode_typed(bytes, MAX_REQUEST_BYTES)?;
    validate_proposal_bound_grant_request(&value)?;
    Ok(value)
}
