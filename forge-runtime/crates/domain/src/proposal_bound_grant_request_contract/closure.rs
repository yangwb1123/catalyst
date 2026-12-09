use super::{
    CANONICALIZATION, CLOSURE_API, CLOSURE_DOMAIN, CLOSURE_KIND, CLOSURE_PREFIX,
    MAX_APPROVAL_RECORDS, MAX_CLOSURE_BYTES, ProposalBoundGrantRequest,
    ProposalBoundGrantRequestClosure, ProposalBoundGrantRequestContractError, SUCCESS_MARKER,
    approval_envelope_digests, grant_envelope_digest, invalid, primitives,
    validate_proposal_bound_grant_request_relations, wire,
};
use crate::authorized_transaction_spec_contract::AuthorizedTransactionSpecProjectionClosure;

fn validate_local(
    value: &ProposalBoundGrantRequestClosure,
    allow_blank: bool,
    ignore_identity: bool,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if value.api_version != CLOSURE_API
        || value.canonicalization != CANONICALIZATION
        || value.kind != CLOSURE_KIND
        || value.result != SUCCESS_MARKER
    {
        return Err(invalid("proposal binding closure fixed vocabulary drifted"));
    }
    if !ignore_identity {
        primitives::identity(
            &value.closure_id,
            &value.closure_sha256,
            CLOSURE_PREFIX,
            "closure",
            allow_blank,
        )?;
    }
    primitives::attestations(&value.attestations)?;
    primitives::hash(&value.grant_envelope_sha256, "grant_envelope_sha256")?;
    if value.approval_envelope_sha256s.len() > MAX_APPROVAL_RECORDS {
        return Err(invalid(
            "approval_envelope_sha256s cardinality must be 0..32",
        ));
    }
    for (index, digest) in value.approval_envelope_sha256s.iter().enumerate() {
        primitives::hash(digest, &format!("approval_envelope_sha256s[{index}]"))?;
    }
    wire::canonical_with_max(value, MAX_CLOSURE_BYTES)?;
    Ok(())
}

fn validate_components(
    value: &ProposalBoundGrantRequestClosure,
    allow_blank: bool,
    ignore_identity: bool,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_local(value, allow_blank, ignore_identity)?;
    let ats = &value.ats_projection_closure;
    validate_proposal_bound_grant_request_relations(ats, &value.proposal_bound_grant_request)?;
    let expected_grant = grant_envelope_digest(&ats.capability_grant)?;
    if value.grant_envelope_sha256 != expected_grant {
        return Err(invalid(
            "grant_envelope_sha256 does not bind the complete Grant",
        ));
    }
    let expected_approvals = approval_envelope_digests(&ats.approval_records)?;
    if value.approval_envelope_sha256s != expected_approvals {
        return Err(invalid(
            "approval envelope digests do not bind the ordered records",
        ));
    }
    if value.attestations != value.proposal_bound_grant_request.attestations {
        return Err(invalid(
            "closure attestations must exactly copy request attestations",
        ));
    }
    Ok(())
}

fn blanked(value: &ProposalBoundGrantRequestClosure) -> ProposalBoundGrantRequestClosure {
    let mut blank = value.clone();
    blank.closure_id.clear();
    blank.closure_sha256.clear();
    blank
}

/// Computes the closure self digest over its blank-identity canonical form.
///
/// # Errors
///
/// Returns an error for invalid components, relations, envelope digests, or oversize.
pub fn proposal_bound_grant_request_closure_digest(
    value: &ProposalBoundGrantRequestClosure,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    validate_components(value, false, true)?;
    wire::domain_digest(CLOSURE_DOMAIN, &blanked(value), MAX_CLOSURE_BYTES)
}

/// Validates one sealed proposal-bound Grant request closure.
///
/// # Errors
///
/// Returns an error for any invalid upstream contract, relation, envelope digest, or self digest.
pub fn validate_proposal_bound_grant_request_closure(
    value: &ProposalBoundGrantRequestClosure,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_components(value, false, false)?;
    let digest = proposal_bound_grant_request_closure_digest(value)?;
    if value.closure_sha256 == digest {
        Ok(())
    } else {
        Err(invalid(
            "closure_sha256 does not match the canonical preimage",
        ))
    }
}

/// Seals a blank-identity proposal-binding closure.
///
/// # Errors
///
/// Returns an error for nonblank identity or invalid closure content.
pub fn seal_proposal_bound_grant_request_closure(
    value: &ProposalBoundGrantRequestClosure,
) -> Result<ProposalBoundGrantRequestClosure, ProposalBoundGrantRequestContractError> {
    if !value.closure_id.is_empty() || !value.closure_sha256.is_empty() {
        return Err(invalid("sealing a closure requires blank identity fields"));
    }
    validate_components(value, true, false)?;
    let mut sealed = value.clone();
    let digest = proposal_bound_grant_request_closure_digest(&sealed)?;
    sealed.closure_id = format!("{CLOSURE_PREFIX}{digest}");
    sealed.closure_sha256 = digest;
    validate_proposal_bound_grant_request_closure(&sealed)?;
    Ok(sealed)
}

/// Derives and seals the complete outer proposal-binding closure.
///
/// # Errors
///
/// Returns an error when the request is not the exact bound projection or an envelope is invalid.
pub fn derive_proposal_bound_grant_request_closure(
    ats: &AuthorizedTransactionSpecProjectionClosure,
    request: &ProposalBoundGrantRequest,
) -> Result<ProposalBoundGrantRequestClosure, ProposalBoundGrantRequestContractError> {
    validate_proposal_bound_grant_request_relations(ats, request)?;
    let candidate = ProposalBoundGrantRequestClosure {
        api_version: CLOSURE_API.into(),
        approval_envelope_sha256s: approval_envelope_digests(&ats.approval_records)?,
        ats_projection_closure: ats.clone(),
        attestations: primitives::false_attestations(),
        canonicalization: CANONICALIZATION.into(),
        closure_id: String::new(),
        closure_sha256: String::new(),
        grant_envelope_sha256: grant_envelope_digest(&ats.capability_grant)?,
        kind: CLOSURE_KIND.into(),
        proposal_bound_grant_request: request.clone(),
        result: SUCCESS_MARKER.into(),
    };
    seal_proposal_bound_grant_request_closure(&candidate)
}

/// Decodes exact compact canonical closure bytes and validates all nested relations.
///
/// # Errors
///
/// Returns an error for malformed, noncanonical, oversized, or invalid input.
pub fn decode_proposal_bound_grant_request_closure(
    bytes: &[u8],
) -> Result<ProposalBoundGrantRequestClosure, ProposalBoundGrantRequestContractError> {
    let value = wire::decode_typed(bytes, MAX_CLOSURE_BYTES)?;
    validate_proposal_bound_grant_request_closure(&value)?;
    Ok(value)
}
