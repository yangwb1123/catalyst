use crate::{
    approval_record_contract::{ApprovalRecord, approval_ref, canonical_approval_record_json},
    capability_grant_contract::{
        ASSESSMENT_REQUEST_API_VERSION, CANONICALIZATION as GRANT_CANONICALIZATION,
        CapabilityGrant, DeclaredAssessmentRequest, EffectId, ExpectedGrantBinding, GrantBudget,
        PathMatch, RequestedAction, RequestedUsage, ScopeClause, ScopeResource,
        assessment_request_sha256, canonical_assessment_request_json, canonical_grant_json,
        requested_action_sha256,
    },
    kernel_decision_contract::{Budget, DecisionOption, DecisionTransaction},
};

use super::{AuthorizedTransactionSpecContractError, MAX_REQUESTED_ACTION_BYTES, invalid, wire};

pub(super) fn validate_transaction_grant(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    canonical_grant_json(grant).map_err(|error| upstream("CapabilityGrant", &error.message))?;
    let selected = selected_option(transaction)?;
    if grant.subject != transaction.actor
        || grant.task_binding != transaction.task_binding
        || grant.capability != selected.capability
    {
        return Err(invalid(
            "Grant subject, task, or capability differs from proposal",
        ));
    }
    validate_common_bindings(transaction, grant)?;
    if budget_at_or_below(&transaction.budget, &grant.budget) {
        Ok(())
    } else {
        Err(invalid("transaction budget exceeds Grant ceiling"))
    }
}

pub(super) fn validate_action_relations(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
    action: &RequestedAction,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    wire::premeasure(action, MAX_REQUESTED_ACTION_BYTES)?;
    validate_requested_action(grant, action)?;
    let selected = selected_option(transaction)?;
    let digest = requested_action_sha256(action)
        .map_err(|error| upstream("requested action", &error.message))?;
    if digest != selected.requested_action_sha256 {
        return Err(invalid(
            "requested action digest differs from selected option",
        ));
    }
    if !usage_within(&action.usage, &transaction.budget)
        || !usage_within_grant(&action.usage, &grant.budget)
    {
        return Err(invalid(
            "requested action usage exceeds a proposal or Grant ceiling",
        ));
    }
    if scope_covered(grant, action) {
        Ok(())
    } else {
        Err(invalid(
            "requested action is denied or outside declared Grant scope",
        ))
    }
}

pub(super) fn validate_approval_records(
    grant: &CapabilityGrant,
    records: &[ApprovalRecord],
) -> Result<(), AuthorizedTransactionSpecContractError> {
    if records.len() != grant.approval_refs.len() || records.len() > 32 {
        return Err(invalid(
            "ApprovalRecords do not exactly cover Grant approval_refs",
        ));
    }
    for (index, (record, reference)) in records.iter().zip(&grant.approval_refs).enumerate() {
        canonical_approval_record_json(record)
            .map_err(|error| upstream(&format!("approval_records[{index}]"), &error.message))?;
        let projected = approval_ref(record)
            .map_err(|error| upstream(&format!("approval_records[{index}]"), &error.message))?;
        if projected != *reference {
            return Err(invalid(format!(
                "approval_records[{index}] does not resolve the ordered Grant reference"
            )));
        }
    }
    Ok(())
}

fn validate_requested_action(
    grant: &CapabilityGrant,
    action: &RequestedAction,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    let mut request = DeclaredAssessmentRequest {
        api_version: ASSESSMENT_REQUEST_API_VERSION.to_owned(),
        canonicalization: GRANT_CANONICALIZATION.to_owned(),
        evaluated_at_unix_ms: 0,
        expected: ExpectedGrantBinding {
            bindings: grant.bindings.clone(),
            capability: grant.capability.clone(),
            subject: grant.subject.clone(),
            task_binding: grant.task_binding.clone(),
        },
        grant: grant.clone(),
        request_sha256: String::new(),
        requested_action: action.clone(),
    };
    request.request_sha256 = assessment_request_sha256(&request)
        .map_err(|error| upstream("requested action", &error.message))?;
    canonical_assessment_request_json(&request)
        .map_err(|error| upstream("requested action", &error.message))?;
    Ok(())
}

fn selected_option(
    transaction: &DecisionTransaction,
) -> Result<&DecisionOption, AuthorizedTransactionSpecContractError> {
    transaction
        .options
        .iter()
        .find(|option| option.option_id == transaction.selected_option_id)
        .ok_or_else(|| invalid("selected_option_id does not resolve"))
}

fn validate_common_bindings(
    transaction: &DecisionTransaction,
    grant: &CapabilityGrant,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    let source = &transaction.bindings;
    let target = &grant.bindings;
    if source.context_sha256 == target.context_sha256
        && source.policy_sha256 == target.policy_sha256
        && source.source_revision == target.source_revision
        && source.source_tree_sha256 == target.source_tree_sha256
    {
        Ok(())
    } else {
        Err(invalid(
            "Grant common bindings differ from proposal bindings",
        ))
    }
}

fn budget_at_or_below(value: &Budget, ceiling: &GrantBudget) -> bool {
    value.max_calls <= ceiling.max_calls
        && value.max_cost_usd_micros <= ceiling.max_cost_usd_micros
        && value.max_input_tokens <= ceiling.max_input_tokens
        && value.max_network_bytes <= ceiling.max_network_bytes
        && value.max_output_bytes <= ceiling.max_output_bytes
        && value.max_output_tokens <= ceiling.max_output_tokens
        && value.timeout_ms <= ceiling.timeout_ms
}

fn usage_within(value: &RequestedUsage, ceiling: &Budget) -> bool {
    value.call_count <= ceiling.max_calls
        && value.cost_usd_micros <= ceiling.max_cost_usd_micros
        && value.input_tokens <= ceiling.max_input_tokens
        && value.network_bytes <= ceiling.max_network_bytes
        && value.output_bytes <= ceiling.max_output_bytes
        && value.output_tokens <= ceiling.max_output_tokens
        && value.timeout_ms <= ceiling.timeout_ms
}

fn usage_within_grant(value: &RequestedUsage, ceiling: &GrantBudget) -> bool {
    value.call_count <= ceiling.max_calls
        && value.cost_usd_micros <= ceiling.max_cost_usd_micros
        && value.input_tokens <= ceiling.max_input_tokens
        && value.network_bytes <= ceiling.max_network_bytes
        && value.output_bytes <= ceiling.max_output_bytes
        && value.output_tokens <= ceiling.max_output_tokens
        && value.timeout_ms <= ceiling.timeout_ms
}

fn scope_covered(grant: &CapabilityGrant, action: &RequestedAction) -> bool {
    if grant.scope.effect_id != action.effect_id {
        return false;
    }
    if action
        .resources
        .iter()
        .any(|request| grant.scope.deny.iter().any(|deny| covers(deny, request)))
    {
        return false;
    }
    grant
        .scope
        .allow
        .iter()
        .any(|clause| clause_covers(grant.scope.effect_id, clause, action))
}

fn clause_covers(effect: EffectId, clause: &ScopeClause, action: &RequestedAction) -> bool {
    if effect == EffectId::MigrationGenerate
        && has_environment(&clause.resources) != has_environment(&action.resources)
    {
        return false;
    }
    action
        .resources
        .iter()
        .all(|request| clause.resources.iter().any(|allow| covers(allow, request)))
}

fn has_environment(values: &[ScopeResource]) -> bool {
    values
        .iter()
        .any(|value| matches!(value, ScopeResource::Environment { .. }))
}

fn covers(declared: &ScopeResource, requested: &ScopeResource) -> bool {
    match (declared, requested) {
        (
            ScopeResource::RepoPath {
                path_match: declared_match,
                path: declared_path,
            },
            ScopeResource::RepoPath {
                path_match: requested_match,
                path: requested_path,
            },
        ) => path_covers(
            *declared_match,
            declared_path,
            *requested_match,
            requested_path,
        ),
        _ => declared == requested,
    }
}

fn path_covers(
    declared_match: PathMatch,
    declared_path: &str,
    requested_match: PathMatch,
    requested_path: &str,
) -> bool {
    if declared_match == PathMatch::Exact {
        return requested_match == PathMatch::Exact && declared_path == requested_path;
    }
    declared_path == "."
        || requested_path == declared_path
        || requested_path
            .strip_prefix(declared_path)
            .is_some_and(|suffix| suffix.starts_with('/'))
}

fn upstream(label: &str, message: &str) -> AuthorizedTransactionSpecContractError {
    invalid(format!("{label}: {message}"))
}
