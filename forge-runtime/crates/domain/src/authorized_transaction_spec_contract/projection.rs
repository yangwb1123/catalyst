use crate::{
    approval_record_contract::ApprovalRecord,
    capability_grant_contract::{CapabilityGrant, canonical_grant_json},
    kernel_decision_contract::{DecisionTransaction, validate_decision_transaction},
    kernel_operational_contract::CapabilityGrantRef,
};

use super::{
    ApprovalPolicyProjection, AuthorizedTransactionSpecContractError,
    AuthorizedTransactionSpecUnsignedProjection, CANONICALIZATION, MAX_PROJECTION_BYTES,
    PROJECTION_API, PROJECTION_DOMAIN, PROJECTION_KIND, PROJECTION_MODE, invalid, primitives,
    relations, wire,
};

fn reconstruct_transaction(
    value: &AuthorizedTransactionSpecUnsignedProjection,
) -> DecisionTransaction {
    DecisionTransaction {
        accountable_owner: value.accountable_owner.clone(),
        actor: value.actor.clone(),
        api_version: "forgeos.aadm.decision-transaction/v1".to_owned(),
        attestations: value.attestations.clone(),
        bindings: value.bindings.clone(),
        budget: value.budget.clone(),
        canonicalization: CANONICALIZATION.to_owned(),
        compensation: value.compensation.clone(),
        completion_condition: value.completion_condition.clone(),
        created_at_unix_ms: value.created_at_unix_ms,
        decision_transaction_id: value.decision_transaction_id.clone(),
        decision_transaction_sha256: value.proposal_sha256.clone(),
        goal_atom_ref: value.goal_atom_ref.clone(),
        guard_atom_refs: value.guard_atom_refs.clone(),
        idempotency_key: value.idempotency_key.clone(),
        kind: "DecisionTransaction".to_owned(),
        options: value.options.clone(),
        proof_obligations: value.proof_obligations.clone(),
        read_artifact_receipt_refs: value.read_artifact_receipt_refs.clone(),
        selected_option_id: value.selected_option_id.clone(),
        selection_basis_sha256: value.selection_basis_sha256.clone(),
        task_binding: value.task_binding.clone(),
        transaction_mode: "structural_proposal_only".to_owned(),
        trigger_atom_refs: value.trigger_atom_refs.clone(),
        verifier: value.verifier.clone(),
        write_preconditions: value.write_preconditions.clone(),
        write_slots: value.write_slots.clone(),
    }
}

fn validate_shape(
    value: &AuthorizedTransactionSpecUnsignedProjection,
    allow_blank: bool,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if value.api_version != PROJECTION_API
        || value.canonicalization != CANONICALIZATION
        || value.kind != PROJECTION_KIND
        || value.projection_mode != PROJECTION_MODE
        || value.authorization_decision != "none"
        || value.proposal_authority_binding_state != "unavailable_in_upstream_v1"
    {
        return Err(invalid("unsigned projection constants differ"));
    }
    if value.authorization_receipt_id.is_some()
        || value.grant_issuance_receipt_id.is_some()
        || value.kernel_signature.is_some()
    {
        return Err(invalid("receipts and Kernel signature must remain null"));
    }
    if value.compensation.applicability != "not_applicable"
        || value.compensation.capability.is_some()
        || value.compensation.requested_action_sha256.is_some()
    {
        return Err(invalid(
            "required compensation is unavailable in projection v1",
        ));
    }
    if allow_blank && value.spec_sha256.is_empty() {
    } else {
        primitives::hash(&value.spec_sha256, "spec_sha256")?;
    }
    primitives::attestations(&value.attestations)?;
    primitives::grant_ref(&value.capability_grant_ref)?;
    primitives::approval_policy(&value.approval_policy)?;
    validate_decision_transaction(&reconstruct_transaction(value))
        .map_err(|error| invalid(format!("projected DecisionTransaction: {}", error.message)))?;
    wire::canonical_with_max(value, MAX_PROJECTION_BYTES)?;
    Ok(())
}

fn blanked(
    value: &AuthorizedTransactionSpecUnsignedProjection,
) -> AuthorizedTransactionSpecUnsignedProjection {
    let mut blank = value.clone();
    blank.spec_sha256.clear();
    blank
}

fn exact_match(
    left: &AuthorizedTransactionSpecUnsignedProjection,
    right: &AuthorizedTransactionSpecUnsignedProjection,
) -> Result<bool, AuthorizedTransactionSpecContractError> {
    Ok(wire::canonical_with_max(left, MAX_PROJECTION_BYTES)?
        == wire::canonical_with_max(right, MAX_PROJECTION_BYTES)?)
}

/// Computes the projection-specific digest after local structural validation.
///
/// # Errors
///
/// Returns an error for invalid projected proposal fields or an oversized preimage.
pub fn authorized_transaction_spec_unsigned_projection_digest(
    value: &AuthorizedTransactionSpecUnsignedProjection,
) -> Result<String, AuthorizedTransactionSpecContractError> {
    validate_shape(value, true)?;
    wire::domain_digest(PROJECTION_DOMAIN, &blanked(value), MAX_PROJECTION_BYTES)
}

pub(super) fn validate_projection_local(
    value: &AuthorizedTransactionSpecUnsignedProjection,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    validate_shape(value, false)?;
    if value.spec_sha256
        != wire::domain_digest(PROJECTION_DOMAIN, &blanked(value), MAX_PROJECTION_BYTES)?
    {
        return Err(invalid("spec_sha256 does not match canonical preimage"));
    }
    Ok(())
}

fn seal_local(
    value: &AuthorizedTransactionSpecUnsignedProjection,
) -> Result<AuthorizedTransactionSpecUnsignedProjection, AuthorizedTransactionSpecContractError> {
    if !value.spec_sha256.is_empty() {
        return Err(invalid(
            "sealing unsigned projection requires blank spec_sha256",
        ));
    }
    validate_shape(value, true)?;
    let mut sealed = value.clone();
    sealed.spec_sha256 = wire::domain_digest(PROJECTION_DOMAIN, &sealed, MAX_PROJECTION_BYTES)?;
    validate_projection_local(&sealed)?;
    Ok(sealed)
}

/// Validates a projection against freshly derived source declarations.
///
/// # Errors
///
/// Returns an error for any local drift or source/projection mismatch.
pub fn validate_authorized_transaction_spec_unsigned_projection(
    value: &AuthorizedTransactionSpecUnsignedProjection,
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    approval_records: &[ApprovalRecord],
) -> Result<(), AuthorizedTransactionSpecContractError> {
    validate_projection_local(value)?;
    let expected = derive_authorized_transaction_spec_unsigned_projection(
        transaction,
        grant,
        approval_records,
    )?;
    if exact_match(value, &expected)? {
        Ok(())
    } else {
        Err(invalid(
            "unsigned projection differs from fresh source derivation",
        ))
    }
}

/// Seals an exact blank-digest source-derived projection.
///
/// # Errors
///
/// Returns an error for nonblank digest or any source/projection mismatch.
pub fn seal_authorized_transaction_spec_unsigned_projection(
    value: &AuthorizedTransactionSpecUnsignedProjection,
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    approval_records: &[ApprovalRecord],
) -> Result<AuthorizedTransactionSpecUnsignedProjection, AuthorizedTransactionSpecContractError> {
    if !value.spec_sha256.is_empty() {
        return Err(invalid(
            "sealing unsigned projection requires blank spec_sha256",
        ));
    }
    let expected = derive_authorized_transaction_spec_unsigned_projection(
        transaction,
        grant,
        approval_records,
    )?;
    if exact_match(value, &blanked(&expected))? {
        Ok(expected)
    } else {
        Err(invalid(
            "blank projection differs from fresh source derivation",
        ))
    }
}

/// Derives the unique unsigned projection from a proposal and declared Grant.
///
/// This performs no authentication, policy decision, or authorization.
///
/// # Errors
///
/// Returns an error for invalid inputs or incompatible proposal/Grant declarations.
pub fn derive_authorized_transaction_spec_unsigned_projection(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    approval_records: &[ApprovalRecord],
) -> Result<AuthorizedTransactionSpecUnsignedProjection, AuthorizedTransactionSpecContractError> {
    validate_decision_transaction(transaction)
        .map_err(|error| invalid(format!("DecisionTransaction: {}", error.message)))?;
    canonical_grant_json(grant)
        .map_err(|error| invalid(format!("CapabilityGrant: {}", error.message)))?;
    relations::validate_transaction_grant(transaction, grant)?;
    relations::validate_approval_records(grant, approval_records)?;
    if transaction.compensation.applicability != "not_applicable" {
        return Err(invalid(
            "required compensation is unavailable in projection v1",
        ));
    }
    let candidate = candidate(transaction, grant);
    seal_local(&candidate)
}

fn candidate(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
) -> AuthorizedTransactionSpecUnsignedProjection {
    AuthorizedTransactionSpecUnsignedProjection {
        accountable_owner: transaction.accountable_owner.clone(),
        actor: transaction.actor.clone(),
        api_version: PROJECTION_API.to_owned(),
        approval_policy: approval_policy(grant),
        attestations: transaction.attestations.clone(),
        authorization_decision: "none".to_owned(),
        authorization_receipt_id: None,
        bindings: transaction.bindings.clone(),
        budget: transaction.budget.clone(),
        canonicalization: CANONICALIZATION.to_owned(),
        capability_grant_ref: grant_ref(grant),
        compensation: transaction.compensation.clone(),
        completion_condition: transaction.completion_condition.clone(),
        created_at_unix_ms: transaction.created_at_unix_ms,
        decision_transaction_id: transaction.decision_transaction_id.clone(),
        goal_atom_ref: transaction.goal_atom_ref.clone(),
        grant_issuance_receipt_id: None,
        guard_atom_refs: transaction.guard_atom_refs.clone(),
        idempotency_key: transaction.idempotency_key.clone(),
        kernel_signature: None,
        kind: PROJECTION_KIND.to_owned(),
        options: transaction.options.clone(),
        projection_mode: PROJECTION_MODE.to_owned(),
        proof_obligations: transaction.proof_obligations.clone(),
        proposal_authority_binding_state: "unavailable_in_upstream_v1".to_owned(),
        proposal_sha256: transaction.decision_transaction_sha256.clone(),
        read_artifact_receipt_refs: transaction.read_artifact_receipt_refs.clone(),
        selected_option_id: transaction.selected_option_id.clone(),
        selection_basis_sha256: transaction.selection_basis_sha256.clone(),
        spec_sha256: String::new(),
        task_binding: transaction.task_binding.clone(),
        trigger_atom_refs: transaction.trigger_atom_refs.clone(),
        verifier: transaction.verifier.clone(),
        write_preconditions: transaction.write_preconditions.clone(),
        write_slots: transaction.write_slots.clone(),
    }
}

fn approval_policy(grant: &CapabilityGrant) -> ApprovalPolicyProjection {
    ApprovalPolicyProjection {
        authority_domains: primitives::authority_domains(&grant.approval_refs),
        policy_state: "not_evaluated".to_owned(),
        record_refs: grant.approval_refs.clone(),
        required_threshold: None,
        separation_of_duties_proof: None,
    }
}

fn grant_ref(grant: &CapabilityGrant) -> CapabilityGrantRef {
    CapabilityGrantRef {
        authority_domain: grant.authority_proof.issuer.authority_domain.clone(),
        grant_id: grant.grant_id.clone(),
        grant_sha256: grant.grant_sha256.clone(),
    }
}

/// Decodes exact compact canonical unsigned projection bytes.
///
/// # Errors
///
/// Returns an error for malformed, noncanonical, oversized, or invalid input.
pub fn decode_authorized_transaction_spec_unsigned_projection(
    bytes: &[u8],
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    approval_records: &[ApprovalRecord],
) -> Result<AuthorizedTransactionSpecUnsignedProjection, AuthorizedTransactionSpecContractError> {
    let value = wire::decode_typed(bytes, MAX_PROJECTION_BYTES)?;
    validate_authorized_transaction_spec_unsigned_projection(
        &value,
        transaction,
        grant,
        approval_records,
    )?;
    Ok(value)
}
