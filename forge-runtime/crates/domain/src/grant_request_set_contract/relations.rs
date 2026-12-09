use std::collections::HashSet;

use crate::{
    capability_grant_contract::{GrantBudget, IssuancePhase, RequestedUsage},
    kernel_decision_contract::{
        Budget, DecisionAttestations, DecisionTransaction, validate_decision_transaction,
    },
    proposal_bound_grant_request_contract::{
        ProposalBoundGrantRequest, ProposalRequestBindings, validate_proposal_bound_grant_request,
    },
};

use super::{
    CANONICALIZATION, GrantRequestSet, GrantRequestSetContractError, GrantRequestSetEntry,
    MAX_ENTRIES, MAX_VALIDITY_MS, NOT_EVALUATED, PROPOSAL_BINDING_STATE, SET_API, SET_KIND,
    SET_MODE, SET_PREFIX, action, invalid, matrix, wire,
};

pub(super) fn validate_body(
    value: &GrantRequestSet,
    allow_blank: bool,
) -> Result<(), GrantRequestSetContractError> {
    validate_shape(value, allow_blank)?;
    for entry in &value.entries {
        validate_entry(entry)?;
    }
    validate_entry_order_and_uniqueness(&value.entries)?;
    if value.aggregate_budget != aggregate_budget(&value.entries)? {
        return Err(invalid(
            "aggregate_budget must equal the component-wise request sum",
        ));
    }
    validate_cohort(value)?;
    matrix::validate_matrix(&value.entries, &value.grant_relation_matrix)
}

fn validate_shape(
    value: &GrantRequestSet,
    allow_blank: bool,
) -> Result<(), GrantRequestSetContractError> {
    validate_fixed_vocabulary(value)?;
    validate_identity(value, allow_blank)?;
    validate_attestations(&value.attestations)?;
    validate_bindings(&value.bindings)?;
    validate_budget(&value.aggregate_budget)?;
    validate_cardinalities(value)?;
    validate_idempotency_key(&value.idempotency_key)?;
    validate_times(value.requested_at_unix_ms, value.expires_at_unix_ms)
}

fn validate_fixed_vocabulary(value: &GrantRequestSet) -> Result<(), GrantRequestSetContractError> {
    let valid = value.api_version == SET_API
        && value.approval_authentication_state == NOT_EVALUATED
        && value.authorization_decision == "none"
        && value.budget_evaluation_state == NOT_EVALUATED
        && value.canonicalization == CANONICALIZATION
        && value.final_risk_evaluation_state == NOT_EVALUATED
        && value.grant_authentication_state == NOT_EVALUATED
        && value.grant_issuance_state == "not_performed"
        && value.issuance_phase == IssuancePhase::PlanFinalization
        && value.kind == SET_KIND
        && value.persistence == "none"
        && value.policy_evaluation_state == NOT_EVALUATED
        && value.proposal_binding_state == PROPOSAL_BINDING_STATE
        && value.request_set_mode == SET_MODE
        && value.requester_authentication_state == NOT_EVALUATED
        && value.scope_evaluation_state == NOT_EVALUATED
        && value.separation_of_duty_evaluation_state == NOT_EVALUATED;
    valid
        .then_some(())
        .ok_or_else(|| invalid("GrantRequestSet fixed authority-neutral vocabulary drifted"))
}

fn validate_identity(
    value: &GrantRequestSet,
    allow_blank: bool,
) -> Result<(), GrantRequestSetContractError> {
    if allow_blank && value.request_set_id.is_empty() && value.request_set_sha256.is_empty() {
        return Ok(());
    }
    validate_hash(&value.request_set_sha256, "request_set_sha256")?;
    if value.request_set_id == format!("{SET_PREFIX}{}", value.request_set_sha256) {
        Ok(())
    } else {
        Err(invalid("request_set_id must bind request_set_sha256"))
    }
}

fn false_attestations() -> DecisionAttestations {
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

fn validate_attestations(value: &DecisionAttestations) -> Result<(), GrantRequestSetContractError> {
    if value == &false_attestations() {
        Ok(())
    } else {
        Err(invalid("all twenty-two attestations must remain false"))
    }
}

fn validate_bindings(value: &ProposalRequestBindings) -> Result<(), GrantRequestSetContractError> {
    for (label, digest) in [
        ("bindings.context_sha256", value.context_sha256.as_str()),
        ("bindings.impact_sha256", value.impact_sha256.as_str()),
        ("bindings.plan_sha256", value.plan_sha256.as_str()),
        ("bindings.policy_sha256", value.policy_sha256.as_str()),
        ("bindings.risk_sha256", value.risk_sha256.as_str()),
        (
            "bindings.source_tree_sha256",
            value.source_tree_sha256.as_str(),
        ),
    ] {
        validate_hash(digest, label)?;
    }
    if value.source_revision.is_empty() || value.source_revision.len() > 160 {
        Err(invalid(
            "bindings.source_revision must contain 1..=160 UTF-8 bytes",
        ))
    } else {
        Ok(())
    }
}

fn validate_hash(value: &str, label: &str) -> Result<(), GrantRequestSetContractError> {
    let valid = value.len() == 64
        && value
            .bytes()
            .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte));
    valid.then_some(()).ok_or_else(|| {
        invalid(format!(
            "{label} must be 64 lowercase hexadecimal characters"
        ))
    })
}

fn validate_budget(value: &GrantBudget) -> Result<(), GrantRequestSetContractError> {
    let valid = (1..=1_000_000_000).contains(&value.max_calls)
        && (0..=1_000_000_000_000_000).contains(&value.max_cost_usd_micros)
        && (0..=1_000_000_000).contains(&value.max_input_tokens)
        && (0..=1_073_741_824).contains(&value.max_network_bytes)
        && (0..=1_073_741_824).contains(&value.max_output_bytes)
        && (0..=1_000_000_000).contains(&value.max_output_tokens)
        && (1..=86_400_000).contains(&value.timeout_ms);
    valid
        .then_some(())
        .ok_or_else(|| invalid("aggregate_budget is outside its admitted range"))
}

fn validate_cardinalities(value: &GrantRequestSet) -> Result<(), GrantRequestSetContractError> {
    if value.entries.is_empty() || value.entries.len() > MAX_ENTRIES {
        return Err(invalid("entries cardinality must be 1..64"));
    }
    if value.grant_relation_matrix.len() != value.entries.len() {
        return Err(invalid("grant_relation_matrix must have one row per entry"));
    }
    for row in &value.grant_relation_matrix {
        validate_hash(&row.primary_request_sha256, "primary_request_sha256")?;
        validate_hash(&row.request_sha256, "request_sha256")?;
    }
    Ok(())
}

fn validate_idempotency_key(value: &str) -> Result<(), GrantRequestSetContractError> {
    let valid = (16..=128).contains(&value.len())
        && value.bytes().all(|byte| {
            byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b':' | b'@' | b'+' | b'-')
        });
    valid
        .then_some(())
        .ok_or_else(|| invalid("idempotency_key must be 16..128 closed visible ASCII bytes"))
}

fn validate_times(start: i64, end: i64) -> Result<(), GrantRequestSetContractError> {
    if start < 0 || end < 0 {
        return Err(invalid(
            "request-set times must be non-negative signed int64",
        ));
    }
    if start >= end || end - start > MAX_VALIDITY_MS {
        Err(invalid(
            "request-set validity must be ordered within five minutes",
        ))
    } else {
        Ok(())
    }
}

fn validate_entry(entry: &GrantRequestSetEntry) -> Result<(), GrantRequestSetContractError> {
    let request = &entry.proposal_bound_grant_request;
    let transaction = &entry.transaction;
    validate_proposal_bound_grant_request(request).map_err(|error| {
        invalid(format!(
            "ProposalBoundGrantRequest is invalid: {}",
            error.message
        ))
    })?;
    validate_decision_transaction(transaction)
        .map_err(|error| invalid(format!("DecisionTransaction is invalid: {}", error.message)))?;
    let digest = action::validate_action(&entry.requested_action, request)?;
    validate_entry_identity(request, transaction, &digest)?;
    validate_entry_projection(request, transaction)?;
    validate_entry_budgets(entry)
}

fn validate_entry_identity(
    request: &ProposalBoundGrantRequest,
    transaction: &DecisionTransaction,
    action_digest: &str,
) -> Result<(), GrantRequestSetContractError> {
    let selected = selected_option(transaction)?;
    let reference_matches = request.proposal_ref.decision_transaction_id
        == transaction.decision_transaction_id
        && request.proposal_ref.decision_transaction_sha256
            == transaction.decision_transaction_sha256;
    if !reference_matches {
        return Err(invalid(
            "request proposal_ref differs from DecisionTransaction",
        ));
    }
    if request.requested_action_sha256 != action_digest
        || selected.requested_action_sha256 != action_digest
    {
        return Err(invalid(
            "request, option, and RequestedAction digests differ",
        ));
    }
    Ok(())
}

fn validate_entry_projection(
    request: &ProposalBoundGrantRequest,
    transaction: &DecisionTransaction,
) -> Result<(), GrantRequestSetContractError> {
    let selected = selected_option(transaction)?;
    let selected_matches = request.selected_option_id == transaction.selected_option_id
        && same_json(&request.capability, &selected.capability)?
        && same_json(&request.subject, &transaction.actor)?
        && same_json(&request.task_binding, &transaction.task_binding)?;
    if !selected_matches {
        return Err(invalid(
            "request and DecisionTransaction selected declarations differ",
        ));
    }
    let left = &request.bindings;
    let right = &transaction.bindings;
    if left.context_sha256 != right.context_sha256
        || left.policy_sha256 != right.policy_sha256
        || left.source_revision != right.source_revision
        || left.source_tree_sha256 != right.source_tree_sha256
    {
        return Err(invalid(
            "request and DecisionTransaction common bindings differ",
        ));
    }
    Ok(())
}

fn validate_entry_budgets(
    entry: &GrantRequestSetEntry,
) -> Result<(), GrantRequestSetContractError> {
    let request = &entry.proposal_bound_grant_request;
    let transaction = &entry.transaction;
    if !transaction_budget_at_or_below(&transaction.budget, &request.budget) {
        return Err(invalid(
            "DecisionTransaction budget exceeds request ceiling",
        ));
    }
    let usage = &entry.requested_action.usage;
    if !usage_at_or_below_transaction(usage, &transaction.budget)
        || !action::usage_at_or_below(usage, &request.budget)
    {
        return Err(invalid(
            "RequestedAction usage exceeds transaction or request budget",
        ));
    }
    Ok(())
}

fn selected_option(
    transaction: &DecisionTransaction,
) -> Result<&crate::kernel_decision_contract::DecisionOption, GrantRequestSetContractError> {
    transaction
        .options
        .iter()
        .find(|option| option.option_id == transaction.selected_option_id)
        .ok_or_else(|| invalid("selected_option_id does not resolve"))
}

fn transaction_budget_at_or_below(value: &Budget, ceiling: &GrantBudget) -> bool {
    value.max_calls <= ceiling.max_calls
        && value.max_cost_usd_micros <= ceiling.max_cost_usd_micros
        && value.max_input_tokens <= ceiling.max_input_tokens
        && value.max_network_bytes <= ceiling.max_network_bytes
        && value.max_output_bytes <= ceiling.max_output_bytes
        && value.max_output_tokens <= ceiling.max_output_tokens
        && value.timeout_ms <= ceiling.timeout_ms
}

fn usage_at_or_below_transaction(value: &RequestedUsage, ceiling: &Budget) -> bool {
    value.call_count <= ceiling.max_calls
        && value.cost_usd_micros <= ceiling.max_cost_usd_micros
        && value.input_tokens <= ceiling.max_input_tokens
        && value.network_bytes <= ceiling.max_network_bytes
        && value.output_bytes <= ceiling.max_output_bytes
        && value.output_tokens <= ceiling.max_output_tokens
        && value.timeout_ms <= ceiling.timeout_ms
}

fn validate_entry_order_and_uniqueness(
    entries: &[GrantRequestSetEntry],
) -> Result<(), GrantRequestSetContractError> {
    let request_ids = entries
        .iter()
        .map(|entry| entry.proposal_bound_grant_request.request_sha256.as_str())
        .collect::<Vec<_>>();
    if !request_ids.windows(2).all(|pair| pair[0] < pair[1]) {
        return Err(invalid(
            "entries must be strictly request_sha256-sorted and unique",
        ));
    }
    ensure_unique(
        entries
            .iter()
            .map(|entry| entry.transaction.decision_transaction_sha256.as_str()),
        "entries contain duplicate transaction decision_transaction_sha256",
    )?;
    ensure_unique(
        entries
            .iter()
            .map(|entry| entry.transaction.idempotency_key.as_str()),
        "entries contain duplicate transaction idempotency_key",
    )?;
    ensure_unique(
        entries
            .iter()
            .map(|entry| entry.proposal_bound_grant_request.idempotency_key.as_str()),
        "entries contain duplicate request idempotency_key",
    )
}

fn ensure_unique<'a>(
    values: impl Iterator<Item = &'a str>,
    message: &'static str,
) -> Result<(), GrantRequestSetContractError> {
    let mut seen = HashSet::new();
    if values.into_iter().all(|value| seen.insert(value)) {
        Ok(())
    } else {
        Err(invalid(message))
    }
}

fn aggregate_budget(
    entries: &[GrantRequestSetEntry],
) -> Result<GrantBudget, GrantRequestSetContractError> {
    let mut total = GrantBudget {
        max_calls: 0,
        max_cost_usd_micros: 0,
        max_input_tokens: 0,
        max_network_bytes: 0,
        max_output_bytes: 0,
        max_output_tokens: 0,
        timeout_ms: 0,
    };
    for entry in entries {
        add_budget(&mut total, &entry.proposal_bound_grant_request.budget)?;
    }
    Ok(total)
}

fn add_budget(
    total: &mut GrantBudget,
    value: &GrantBudget,
) -> Result<(), GrantRequestSetContractError> {
    let add = |left: i64, right: i64| {
        left.checked_add(right)
            .ok_or_else(|| invalid("aggregate budget sum exceeds signed int64"))
    };
    total.max_calls = add(total.max_calls, value.max_calls)?;
    total.max_cost_usd_micros = add(total.max_cost_usd_micros, value.max_cost_usd_micros)?;
    total.max_input_tokens = add(total.max_input_tokens, value.max_input_tokens)?;
    total.max_network_bytes = add(total.max_network_bytes, value.max_network_bytes)?;
    total.max_output_bytes = add(total.max_output_bytes, value.max_output_bytes)?;
    total.max_output_tokens = add(total.max_output_tokens, value.max_output_tokens)?;
    total.timeout_ms = add(total.timeout_ms, value.timeout_ms)?;
    Ok(())
}

fn validate_cohort(value: &GrantRequestSet) -> Result<(), GrantRequestSetContractError> {
    let first = &value.entries[0].proposal_bound_grant_request;
    for entry in &value.entries {
        let request = &entry.proposal_bound_grant_request;
        if request.bindings != value.bindings {
            return Err(invalid("every request must copy the request-set bindings"));
        }
        if request.requested_at_unix_ms != value.requested_at_unix_ms
            || request.expires_at_unix_ms != value.expires_at_unix_ms
        {
            return Err(invalid("every request must copy the request-set window"));
        }
        if !same_cohort_task(request, first) {
            return Err(invalid(
                "request cohort run/change/project/environment differs",
            ));
        }
    }
    Ok(())
}

fn same_cohort_task(left: &ProposalBoundGrantRequest, right: &ProposalBoundGrantRequest) -> bool {
    let left = &left.task_binding;
    let right = &right.task_binding;
    left.change_id == right.change_id
        && left.environment_class == right.environment_class
        && left.environment_id == right.environment_id
        && left.project_id == right.project_id
        && left.run_id == right.run_id
}

fn same_json<L: serde::Serialize, R: serde::Serialize>(
    left: &L,
    right: &R,
) -> Result<bool, GrantRequestSetContractError> {
    Ok(wire::canonical_with_max(left, 1_048_576)? == wire::canonical_with_max(right, 1_048_576)?)
}
