use crate::{
    capability_grant_contract::ApprovalRef, kernel_decision_contract::DecisionAttestations,
    kernel_operational_contract::CapabilityGrantRef,
};

use super::{ApprovalPolicyProjection, AuthorizedTransactionSpecContractError, invalid, wire};

pub(super) fn hash(value: &str, label: &str) -> Result<(), AuthorizedTransactionSpecContractError> {
    if value.len() == 64
        && value
            .bytes()
            .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte))
    {
        Ok(())
    } else {
        Err(invalid(format!("{label} must be lowercase SHA-256")))
    }
}

pub(super) fn short_text(
    value: &str,
    label: &str,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if !value.is_empty() && value.len() <= 160 {
        Ok(())
    } else {
        Err(invalid(format!("{label} must contain 1..=160 UTF-8 bytes")))
    }
}

pub(super) fn attestations(
    value: &DecisionAttestations,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if value == &false_attestations() {
        Ok(())
    } else {
        Err(invalid(
            "all twenty-two projection attestations must be false",
        ))
    }
}

pub(super) fn false_attestations() -> DecisionAttestations {
    DecisionAttestations {
        approval_authentication_attestation: false,
        authority_attestation: false,
        authorization_attestation: false,
        binding_authentication_attestation: false,
        cas_attestation: false,
        completion_attestation: false,
        content_provenance_attestation: false,
        effect_attestation: false,
        event_append_attestation: false,
        execution_attestation: false,
        grant_authentication_attestation: false,
        hard_guard_attestation: false,
        instruction_attestation: false,
        outcome_attestation: false,
        permission_attestation: false,
        persistence_attestation: false,
        principal_authentication_attestation: false,
        source_resolution_attestation: false,
        transition_attestation: false,
        truth_attestation: false,
        usage_measurement_attestation: false,
        verifier_independence_attestation: false,
    }
}

pub(super) fn grant_ref(
    value: &CapabilityGrantRef,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    short_text(
        &value.authority_domain,
        "capability_grant_ref.authority_domain",
    )?;
    hash(&value.grant_sha256, "capability_grant_ref.grant_sha256")?;
    if value.grant_id == format!("capability-grant-{}", value.grant_sha256) {
        Ok(())
    } else {
        Err(invalid(
            "capability_grant_ref identity does not bind its digest",
        ))
    }
}

pub(super) fn approval_policy(
    value: &ApprovalPolicyProjection,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if value.policy_state != "not_evaluated"
        || value.required_threshold.is_some()
        || value.separation_of_duties_proof.is_some()
        || value.record_refs.len() > 32
    {
        return Err(invalid("approval_policy must remain unevaluated"));
    }
    validate_approval_refs(&value.record_refs)?;
    let expected = authority_domains(&value.record_refs);
    if value.authority_domains == expected {
        Ok(())
    } else {
        Err(invalid(
            "approval_policy authority_domains projection differs",
        ))
    }
}

fn validate_approval_refs(
    values: &[ApprovalRef],
) -> Result<(), AuthorizedTransactionSpecContractError> {
    let mut encoded = Vec::with_capacity(values.len());
    for value in values {
        short_text(&value.approval_id, "approval ref id")?;
        hash(&value.approval_sha256, "approval ref digest")?;
        short_text(&value.authority_domain, "approval ref authority_domain")?;
        if value.approval_id != format!("approval-record-{}", value.approval_sha256) {
            return Err(invalid("approval ref identity does not bind its digest"));
        }
        encoded.push(wire::canonical_with_max(
            value,
            super::MAX_PROJECTION_BYTES,
        )?);
    }
    if encoded.windows(2).all(|pair| pair[0] < pair[1]) {
        Ok(())
    } else {
        Err(invalid(
            "approval_policy record_refs must be sorted and unique",
        ))
    }
}

pub(super) fn authority_domains(values: &[ApprovalRef]) -> Vec<String> {
    let mut domains = values
        .iter()
        .map(|value| value.authority_domain.clone())
        .collect::<Vec<_>>();
    domains.sort_by(|left, right| left.as_bytes().cmp(right.as_bytes()));
    domains.dedup();
    domains
}

pub(super) fn identity(
    identity: &str,
    digest: &str,
    allow_blank: bool,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if allow_blank && identity.is_empty() && digest.is_empty() {
        return Ok(());
    }
    hash(digest, "closure_sha256")?;
    if identity == format!("{}{}", super::CLOSURE_PREFIX, digest) {
        Ok(())
    } else {
        Err(invalid("closure_id must bind closure_sha256"))
    }
}
