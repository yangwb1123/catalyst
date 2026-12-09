use crate::{
    approval_record_contract::{
        ApprovalArtifact, ApprovalDecision, ApprovalRecord, ApprovalScopeType,
        canonical_approval_record_json,
    },
    authorized_transaction_spec_contract::{
        AuthorizedTransactionSpecProjectionClosure,
        validate_authorized_transaction_spec_projection_closure,
    },
    capability_grant_contract::{CapabilityGrant, IssuancePhase, canonical_grant_json},
};

use super::{
    APPROVAL_ENVELOPE_DOMAIN, AUTHENTICATION_STATE, AUTHORIZATION_DECISION, CANONICALIZATION,
    GRANT_ENVELOPE_DOMAIN, MAX_APPROVAL_RECORDS, PROPOSAL_ARTIFACT_KIND, PROPOSAL_BINDING_STATE,
    ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError, ProposalReference,
    ProposalRequestBindings, REQUEST_API, REQUEST_KIND, REQUEST_MODE, invalid, primitives,
    seal_proposal_bound_grant_request, validate_proposal_bound_grant_request, wire,
};

fn validate_ats(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_authorized_transaction_spec_projection_closure(value).map_err(|error| {
        invalid(format!(
            "ATS projection closure is invalid: {}",
            error.message
        ))
    })
}

fn selected_option(
    value: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<&crate::kernel_decision_contract::DecisionOption, ProposalBoundGrantRequestContractError>
{
    value
        .transaction
        .options
        .iter()
        .find(|option| option.option_id == value.transaction.selected_option_id)
        .ok_or_else(|| invalid("selected_option_id does not resolve"))
}

fn request_bindings(
    grant: &CapabilityGrant,
) -> Result<ProposalRequestBindings, ProposalBoundGrantRequestContractError> {
    Ok(ProposalRequestBindings {
        context_sha256: grant.bindings.context_sha256.clone(),
        impact_sha256: grant
            .bindings
            .impact_sha256
            .clone()
            .ok_or_else(|| invalid("plan-finalization Grant lacks impact_sha256"))?,
        plan_sha256: grant
            .bindings
            .plan_sha256
            .clone()
            .ok_or_else(|| invalid("plan-finalization Grant lacks plan_sha256"))?,
        policy_sha256: grant.bindings.policy_sha256.clone(),
        risk_sha256: grant
            .bindings
            .risk_sha256
            .clone()
            .ok_or_else(|| invalid("plan-finalization Grant lacks risk_sha256"))?,
        source_revision: grant.bindings.source_revision.clone(),
        source_tree_sha256: grant.bindings.source_tree_sha256.clone(),
    })
}

/// Derives and seals the deterministic proposal-bound request projection.
///
/// The caller supplies only the request lifetime and idempotency values that are not present in
/// the upstream proposal closure.
///
/// # Errors
///
/// Returns an error when the ATS closure is invalid or its records do not satisfy this profile.
pub fn derive_proposal_bound_grant_request(
    ats: &AuthorizedTransactionSpecProjectionClosure,
    requested_at_unix_ms: i64,
    expires_at_unix_ms: i64,
    requested_ttl_ms: i64,
    idempotency_key: &str,
) -> Result<ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError> {
    validate_ats(ats)?;
    let transaction = &ats.transaction;
    let grant = &ats.capability_grant;
    let selected = selected_option(ats)?;
    let candidate = ProposalBoundGrantRequest {
        api_version: REQUEST_API.into(),
        approval_authentication_state: AUTHENTICATION_STATE.into(),
        approval_refs: grant.approval_refs.clone(),
        attestations: primitives::false_attestations(),
        authorization_decision: AUTHORIZATION_DECISION.into(),
        bindings: request_bindings(grant)?,
        budget: grant.budget.clone(),
        canonicalization: CANONICALIZATION.into(),
        capability: grant.capability.clone(),
        expires_at_unix_ms,
        grant_authentication_state: AUTHENTICATION_STATE.into(),
        idempotency_key: idempotency_key.into(),
        issuance_phase: IssuancePhase::PlanFinalization,
        kind: REQUEST_KIND.into(),
        proposal_binding_state: PROPOSAL_BINDING_STATE.into(),
        proposal_ref: ProposalReference {
            decision_transaction_id: transaction.decision_transaction_id.clone(),
            decision_transaction_sha256: transaction.decision_transaction_sha256.clone(),
        },
        request_id: String::new(),
        request_mode: REQUEST_MODE.into(),
        request_sha256: String::new(),
        requested_action_sha256: selected.requested_action_sha256.clone(),
        requested_at_unix_ms,
        requested_ttl_ms,
        requester_authentication_state: AUTHENTICATION_STATE.into(),
        scope: grant.scope.clone(),
        selected_option_id: transaction.selected_option_id.clone(),
        separation_of_duty: grant.separation_of_duty.clone(),
        subject: grant.subject.clone(),
        task_binding: grant.task_binding.clone(),
        usage_policy: grant.usage_policy.clone(),
    };
    let request = seal_proposal_bound_grant_request(&candidate)?;
    validate_approval_profile(ats, &request)?;
    Ok(request)
}

/// Validates that a request is the exact deterministic projection of an ATS closure.
///
/// # Errors
///
/// Returns an error for any upstream validation, projection, Grant-slot, validity, or Approval
/// relation mismatch.
pub fn validate_proposal_bound_grant_request_relations(
    ats: &AuthorizedTransactionSpecProjectionClosure,
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_ats(ats)?;
    validate_proposal_bound_grant_request(request)?;
    let expected = derive_proposal_bound_grant_request(
        ats,
        request.requested_at_unix_ms,
        request.expires_at_unix_ms,
        request.requested_ttl_ms,
        &request.idempotency_key,
    )?;
    if request != &expected {
        return Err(invalid(
            "request is not the exact deterministic proposal projection",
        ));
    }
    let grant = &ats.capability_grant;
    if grant.bindings.grant_request_sha256 != request.request_sha256 {
        return Err(invalid(
            "CapabilityGrant does not bind the exact request digest",
        ));
    }
    validate_grant_validity(grant, request)
}

fn validate_grant_validity(
    grant: &CapabilityGrant,
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let validity = &grant.validity;
    if validity.issued_at_unix_ms < request.requested_at_unix_ms
        || validity.issued_at_unix_ms >= request.expires_at_unix_ms
    {
        return Err(invalid("Grant issuance time is outside request validity"));
    }
    if validity.expires_at_unix_ms - validity.issued_at_unix_ms > request.requested_ttl_ms {
        return Err(invalid("Grant validity exceeds requested_ttl_ms"));
    }
    Ok(())
}

fn validate_approval_profile(
    ats: &AuthorizedTransactionSpecProjectionClosure,
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let transaction = &ats.transaction;
    let expected_artifacts = vec![ApprovalArtifact {
        artifact_kind: PROPOSAL_ARTIFACT_KIND.into(),
        artifact_ref: transaction.decision_transaction_id.clone(),
        artifact_sha256: transaction.decision_transaction_sha256.clone(),
    }];
    for record in &ats.approval_records {
        validate_one_approval(record, request, &expected_artifacts)?;
    }
    Ok(())
}

fn validate_one_approval(
    record: &ApprovalRecord,
    request: &ProposalBoundGrantRequest,
    expected_artifacts: &[ApprovalArtifact],
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if record.decision != ApprovalDecision::Approve || record.subject != request.subject {
        return Err(invalid(
            "ApprovalRecord must declare approval for the request subject",
        ));
    }
    if record.bindings.artifacts != expected_artifacts {
        return Err(invalid(
            "ApprovalRecord must bind the exact DecisionTransaction proposal",
        ));
    }
    let approved = &record.bindings;
    let requested = &request.bindings;
    if approved.context_sha256 != requested.context_sha256
        || approved.impact_sha256 != requested.impact_sha256
        || approved.plan_sha256 != requested.plan_sha256
        || approved.policy_sha256 != requested.policy_sha256
        || approved.risk_sha256 != requested.risk_sha256
        || approved.source_revision != requested.source_revision
        || approved.source_tree_sha256 != requested.source_tree_sha256
    {
        return Err(invalid(
            "ApprovalRecord bindings differ from the proposal-bound request",
        ));
    }
    validate_approval_scope(record, request)
}

fn validate_approval_scope(
    record: &ApprovalRecord,
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let scope = &record.scope;
    let task = &request.task_binding;
    let valid = scope.change_id == task.change_id
        && scope.effect_id == Some(request.scope.effect_id)
        && scope.environment_class == task.environment_class
        && scope.environment_id == task.environment_id
        && scope.gate_id.is_none()
        && scope.project_id == task.project_id
        && scope.scope_type == ApprovalScopeType::Effect;
    if valid {
        Ok(())
    } else {
        Err(invalid(
            "ApprovalRecord scope differs from the proposal-bound request",
        ))
    }
}

/// Computes a domain-separated digest over the complete validated Grant envelope, including its
/// authority proof bytes.
///
/// # Errors
///
/// Returns an error when the Grant is invalid.
pub fn grant_envelope_digest(
    grant: &CapabilityGrant,
) -> Result<String, ProposalBoundGrantRequestContractError> {
    let canonical = canonical_grant_json(grant)
        .map_err(|error| invalid(format!("CapabilityGrant is invalid: {}", error.message)))?;
    Ok(wire::digest_canonical(GRANT_ENVELOPE_DOMAIN, &canonical))
}

/// Computes ordered domain-separated digests over complete validated Approval envelopes,
/// including both proof byte strings.
///
/// # Errors
///
/// Returns an error when any `ApprovalRecord` is invalid.
pub fn approval_envelope_digests(
    values: &[ApprovalRecord],
) -> Result<Vec<String>, ProposalBoundGrantRequestContractError> {
    if values.len() > MAX_APPROVAL_RECORDS {
        return Err(invalid("approval_records cardinality must be 0..32"));
    }
    values
        .iter()
        .enumerate()
        .map(|(index, record)| {
            let canonical = canonical_approval_record_json(record).map_err(|error| {
                invalid(format!(
                    "ApprovalRecord[{index}] is invalid: {}",
                    error.message
                ))
            })?;
            Ok(wire::digest_canonical(APPROVAL_ENVELOPE_DOMAIN, &canonical))
        })
        .collect()
}
