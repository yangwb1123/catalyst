use crate::{
    capability_grant_contract::{
        ApprovalRef, AuthorityClass, AuthorityProof, CapabilityGrant, GrantBindings, GrantValidity,
        IssuancePhase, Issuer, PrincipalType, canonical_grant_json, grant_sha256,
    },
    kernel_decision_contract::DecisionAttestations,
};

use super::{
    AUTHENTICATION_STATE, AUTHORIZATION_DECISION, CANONICALIZATION, MAX_APPROVAL_RECORDS,
    MAX_REQUEST_VALIDITY_MS, MAX_REQUESTED_TTL_MS, PROPOSAL_BINDING_STATE,
    ProposalBoundGrantRequest, ProposalBoundGrantRequestContractError, REQUEST_API, REQUEST_KIND,
    REQUEST_MODE, REQUEST_PREFIX, invalid, wire,
};

const EFFECT_VOCABULARY_SHA256: &str =
    "a45de832e43ccdbebcb22f183575039d451594bfbc9ec713105c657a6adda49f";

pub(super) fn hash(value: &str, label: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    if value.len() == 64
        && value
            .bytes()
            .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte))
    {
        Ok(())
    } else {
        Err(invalid(format!(
            "{label} must be 64 lowercase hexadecimal characters"
        )))
    }
}

fn text(value: &str, label: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    if !value.is_empty() && value.len() <= 160 {
        Ok(())
    } else {
        Err(invalid(format!("{label} must contain 1..=160 UTF-8 bytes")))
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

pub(super) fn attestations(
    value: &DecisionAttestations,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if value == &false_attestations() {
        Ok(())
    } else {
        Err(invalid("all twenty-two attestations must remain false"))
    }
}

pub(super) fn validate_request_shape(
    request: &ProposalBoundGrantRequest,
    allow_blank: bool,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    validate_constants(request)?;
    identity(
        &request.request_id,
        &request.request_sha256,
        REQUEST_PREFIX,
        "request",
        allow_blank,
    )?;
    attestations(&request.attestations)?;
    validate_proposal_ref(request)?;
    hash(&request.requested_action_sha256, "requested_action_sha256")?;
    validate_bindings(request)?;
    validate_approval_refs(&request.approval_refs)?;
    validate_times(request)?;
    validate_idempotency_key(&request.idempotency_key)?;
    identifier(&request.selected_option_id, "selected_option_id")?;
    validate_budget_ranges(request)?;
    validate_grant_derived_shapes(request)
}

fn validate_constants(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let valid = request.api_version == REQUEST_API
        && request.canonicalization == CANONICALIZATION
        && request.kind == REQUEST_KIND
        && request.request_mode == REQUEST_MODE
        && request.proposal_binding_state == PROPOSAL_BINDING_STATE
        && request.requester_authentication_state == AUTHENTICATION_STATE
        && request.grant_authentication_state == AUTHENTICATION_STATE
        && request.approval_authentication_state == AUTHENTICATION_STATE
        && request.authorization_decision == AUTHORIZATION_DECISION
        && request.issuance_phase == IssuancePhase::PlanFinalization;
    if valid {
        Ok(())
    } else {
        Err(invalid("proposal-bound request fixed vocabulary drifted"))
    }
}

fn validate_proposal_ref(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let reference = &request.proposal_ref;
    hash(
        &reference.decision_transaction_sha256,
        "proposal_ref.decision_transaction_sha256",
    )?;
    if reference.decision_transaction_id
        == format!(
            "decision-transaction-{}",
            reference.decision_transaction_sha256
        )
    {
        Ok(())
    } else {
        Err(invalid(
            "proposal_ref decision_transaction_id must bind its digest",
        ))
    }
}

fn validate_bindings(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let bindings = &request.bindings;
    for (label, value) in [
        ("bindings.context_sha256", bindings.context_sha256.as_str()),
        ("bindings.impact_sha256", bindings.impact_sha256.as_str()),
        ("bindings.plan_sha256", bindings.plan_sha256.as_str()),
        ("bindings.policy_sha256", bindings.policy_sha256.as_str()),
        ("bindings.risk_sha256", bindings.risk_sha256.as_str()),
        (
            "bindings.source_tree_sha256",
            bindings.source_tree_sha256.as_str(),
        ),
    ] {
        hash(value, label)?;
    }
    text(&bindings.source_revision, "bindings.source_revision")
}

fn validate_approval_refs(
    values: &[ApprovalRef],
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if values.len() > MAX_APPROVAL_RECORDS {
        return Err(invalid("approval_refs cardinality must be 0..32"));
    }
    let mut encoded = Vec::with_capacity(values.len());
    for (index, value) in values.iter().enumerate() {
        hash(
            &value.approval_sha256,
            &format!("approval_refs[{index}].approval_sha256"),
        )?;
        text(
            &value.authority_domain,
            &format!("approval_refs[{index}].authority_domain"),
        )?;
        if value.approval_id != format!("approval-record-{}", value.approval_sha256) {
            return Err(invalid("approval_ref identity must bind approval_sha256"));
        }
        encoded.push(wire::canonical_with_max(value, super::MAX_REQUEST_BYTES)?);
    }
    if encoded.windows(2).all(|pair| pair[0] < pair[1]) {
        Ok(())
    } else {
        Err(invalid(
            "approval_refs must be strictly canonical-byte sorted and unique",
        ))
    }
}

fn validate_times(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let start = request.requested_at_unix_ms;
    let end = request.expires_at_unix_ms;
    let ttl = request.requested_ttl_ms;
    if start < 0 || end < 0 || ttl < 0 {
        return Err(invalid(
            "request time fields must be non-negative signed int64 integers",
        ));
    }
    if start >= end || end - start > MAX_REQUEST_VALIDITY_MS {
        return Err(invalid(
            "request validity must be ordered within five minutes",
        ));
    }
    if !(1..=MAX_REQUESTED_TTL_MS).contains(&ttl) {
        return Err(invalid("requested_ttl_ms must be within one day"));
    }
    Ok(())
}

fn validate_idempotency_key(value: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    let valid = (16..=128).contains(&value.len())
        && value.bytes().all(|byte| {
            byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b':' | b'@' | b'+' | b'-')
        });
    if valid {
        Ok(())
    } else {
        Err(invalid(
            "idempotency_key must be 16..128 closed visible ASCII bytes",
        ))
    }
}

fn identifier(value: &str, label: &str) -> Result<(), ProposalBoundGrantRequestContractError> {
    let mut bytes = value.bytes();
    let first = bytes
        .next()
        .is_some_and(|byte| byte.is_ascii_lowercase() || byte.is_ascii_digit());
    let rest = bytes.all(|byte| {
        byte.is_ascii_lowercase()
            || byte.is_ascii_digit()
            || matches!(byte, b'.' | b'_' | b':' | b'/' | b'-')
    });
    if value.len() <= 160 && first && rest {
        Ok(())
    } else {
        Err(invalid(format!(
            "{label} must match the frozen identifier grammar"
        )))
    }
}

fn validate_budget_ranges(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let budget = &request.budget;
    let valid = (1..=1_000_000_000).contains(&budget.max_calls)
        && (0..=1_000_000_000_000_000).contains(&budget.max_cost_usd_micros)
        && (0..=1_000_000_000).contains(&budget.max_input_tokens)
        && (0..=1_073_741_824).contains(&budget.max_network_bytes)
        && (0..=1_073_741_824).contains(&budget.max_output_bytes)
        && (0..=1_000_000_000).contains(&budget.max_output_tokens)
        && (1..=86_400_000).contains(&budget.timeout_ms);
    if valid {
        Ok(())
    } else {
        Err(invalid("request budget is outside its admitted range"))
    }
}

fn validate_grant_derived_shapes(
    request: &ProposalBoundGrantRequest,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    let mut grant = validation_grant(request);
    grant.grant_sha256 = grant_sha256(&grant).map_err(|error| {
        invalid(format!(
            "request Grant projection is invalid: {}",
            error.message
        ))
    })?;
    grant.grant_id = format!("capability-grant-{}", grant.grant_sha256);
    canonical_grant_json(&grant).map_err(|error| {
        invalid(format!(
            "request Grant projection is invalid: {}",
            error.message
        ))
    })?;
    Ok(())
}

fn validation_grant(request: &ProposalBoundGrantRequest) -> CapabilityGrant {
    let mut approval_refs = request.approval_refs.clone();
    if approval_refs.is_empty() && production_execution_scope(request) {
        let digest = "0".repeat(64);
        approval_refs.push(ApprovalRef {
            approval_id: format!("approval-record-{digest}"),
            approval_sha256: digest,
            authority_domain: "forgeos.proposal-binding.validation".into(),
        });
    }
    let mut budget = request.budget.clone();
    if request.usage_policy.consumption_mode
        == crate::capability_grant_contract::ConsumptionMode::SingleUse
    {
        budget.max_calls = 1;
    }
    CapabilityGrant {
        api_version: crate::capability_grant_contract::CAPABILITY_GRANT_API_VERSION.into(),
        approval_refs,
        authority_proof: validation_authority_proof(request),
        bindings: validation_bindings(request),
        budget,
        canonicalization: crate::capability_grant_contract::CANONICALIZATION.into(),
        capability: request.capability.clone(),
        effect_vocabulary_sha256: EFFECT_VOCABULARY_SHA256.into(),
        grant_id: String::new(),
        grant_sha256: String::new(),
        issuance_phase: request.issuance_phase,
        kind: crate::capability_grant_contract::CAPABILITY_GRANT_KIND.into(),
        scope: request.scope.clone(),
        separation_of_duty: request.separation_of_duty.clone(),
        subject: request.subject.clone(),
        task_binding: request.task_binding.clone(),
        usage_policy: request.usage_policy.clone(),
        validity: GrantValidity {
            expires_at_unix_ms: 1,
            issued_at_unix_ms: 0,
            not_before_unix_ms: 0,
            transferable: false,
        },
    }
}

fn validation_bindings(request: &ProposalBoundGrantRequest) -> GrantBindings {
    GrantBindings {
        context_sha256: request.bindings.context_sha256.clone(),
        grant_request_sha256: "0".repeat(64),
        impact_sha256: Some(request.bindings.impact_sha256.clone()),
        plan_sha256: Some(request.bindings.plan_sha256.clone()),
        policy_sha256: request.bindings.policy_sha256.clone(),
        risk_sha256: Some(request.bindings.risk_sha256.clone()),
        source_revision: request.bindings.source_revision.clone(),
        source_tree_sha256: request.bindings.source_tree_sha256.clone(),
    }
}

fn validation_authority_proof(request: &ProposalBoundGrantRequest) -> AuthorityProof {
    let domain = "forgeos.proposal-binding.validation".to_owned();
    let mut principal_id = "proposal-binding-validator".to_owned();
    while conflicts_with_request(request, &domain, &principal_id) {
        principal_id.push_str("-next");
    }
    AuthorityProof {
        issuer: Issuer {
            authority_class: AuthorityClass::ExternalOperator,
            authority_domain: domain.clone(),
            principal_id,
            principal_type: PrincipalType::Operator,
        },
        key_id: "proposal-binding-validation-key".into(),
        proof_base64url: "QUFBQUFBQUFBQUFB".into(),
        proof_profile_id: "proposal-binding-validation-profile".into(),
        proof_profile_sha256: "0".repeat(64),
        trust_domain: domain,
        trust_epoch: 0,
    }
}

fn conflicts_with_request(
    request: &ProposalBoundGrantRequest,
    domain: &str,
    principal_id: &str,
) -> bool {
    let same = |principal: &crate::capability_grant_contract::Principal| {
        principal.authority_domain == domain
            && principal.principal_id == principal_id
            && principal.principal_type == PrincipalType::Operator
    };
    same(&request.subject) || same(&request.separation_of_duty.requester)
}

fn production_execution_scope(request: &ProposalBoundGrantRequest) -> bool {
    use crate::capability_grant_contract::{EffectId, EnvironmentClass, ScopeResource};
    matches!(
        request.scope.effect_id,
        EffectId::MigrationApply | EffectId::ReleaseExecute
    ) && request.scope.allow.iter().any(|clause| {
        clause.resources.iter().any(|resource| {
            matches!(
                resource,
                ScopeResource::Environment {
                    environment_class: EnvironmentClass::Production,
                    ..
                }
            )
        })
    })
}

pub(super) fn identity(
    identifier: &str,
    digest: &str,
    prefix: &str,
    label: &str,
    allow_blank: bool,
) -> Result<(), ProposalBoundGrantRequestContractError> {
    if allow_blank && identifier.is_empty() && digest.is_empty() {
        return Ok(());
    }
    hash(digest, &format!("{label}_sha256"))?;
    if identifier == format!("{prefix}{digest}") {
        Ok(())
    } else {
        Err(invalid(format!("{label}_id must bind {label}_sha256")))
    }
}
