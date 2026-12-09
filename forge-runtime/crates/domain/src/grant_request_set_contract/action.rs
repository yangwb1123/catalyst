use crate::capability_grant_contract::{
    EffectId, GrantBudget, GrantScope, PathMatch, RequestedAction, RequestedUsage, ScopeClause,
    ScopeResource, requested_action_sha256,
};
use crate::proposal_bound_grant_request_contract::{
    ProposalBoundGrantRequest, seal_proposal_bound_grant_request,
};

use super::{GrantRequestSetContractError, invalid, wire};

pub(super) fn validate_action(
    action: &RequestedAction,
    request: &ProposalBoundGrantRequest,
) -> Result<String, GrantRequestSetContractError> {
    if action.resources.is_empty() || action.resources.len() > 32 {
        return Err(invalid(
            "requested action resources must contain 1..32 entries",
        ));
    }
    validate_usage(&action.usage)?;
    validate_resource_order(&action.resources)?;
    if action.resources.iter().any(|resource| {
        matches!(
            resource,
            ScopeResource::RepoPath {
                path_match: PathMatch::Subtree,
                ..
            }
        )
    }) {
        return Err(invalid(
            "requested repository paths must use exact matching",
        ));
    }
    if action.effect_id != request.scope.effect_id || !scope_covers(&request.scope, action) {
        return Err(invalid("RequestedAction is outside request scope"));
    }
    let digest = requested_action_sha256(action)
        .map_err(|error| invalid(format!("RequestedAction is invalid: {}", error.message)))?;
    validate_semantics(action, request, &digest)?;
    validate_timeout_binding(action)?;
    Ok(digest)
}

fn validate_semantics(
    action: &RequestedAction,
    request: &ProposalBoundGrantRequest,
    digest: &str,
) -> Result<(), GrantRequestSetContractError> {
    let mut probe = request.clone();
    probe.request_id.clear();
    probe.request_sha256.clear();
    digest.clone_into(&mut probe.requested_action_sha256);
    probe.scope = GrantScope {
        allow: vec![ScopeClause {
            resources: action.resources.clone(),
        }],
        deny: Vec::new(),
        effect_id: action.effect_id,
    };
    seal_proposal_bound_grant_request(&probe)
        .map(|_| ())
        .map_err(|error| invalid(format!("RequestedAction is invalid: {}", error.message)))
}

fn validate_timeout_binding(action: &RequestedAction) -> Result<(), GrantRequestSetContractError> {
    if action.effect_id != EffectId::ProcessExec {
        return Ok(());
    }
    let Some(ScopeResource::Command { timeout_ms, .. }) = action.resources.first() else {
        return Err(invalid("process.exec action requires exactly one command"));
    };
    if *timeout_ms == action.usage.timeout_ms {
        Ok(())
    } else {
        Err(invalid(
            "process.exec command timeout must equal requested usage timeout",
        ))
    }
}

fn validate_usage(value: &RequestedUsage) -> Result<(), GrantRequestSetContractError> {
    let valid = (1..=1_000_000_000).contains(&value.call_count)
        && (0..=1_000_000_000_000_000).contains(&value.cost_usd_micros)
        && (0..=1_000_000_000).contains(&value.input_tokens)
        && (0..=1_073_741_824).contains(&value.network_bytes)
        && (0..=1_073_741_824).contains(&value.output_bytes)
        && (0..=1_000_000_000).contains(&value.output_tokens)
        && (1..=86_400_000).contains(&value.timeout_ms);
    if valid {
        Ok(())
    } else {
        Err(invalid("RequestedAction usage is outside admitted ranges"))
    }
}

fn validate_resource_order(values: &[ScopeResource]) -> Result<(), GrantRequestSetContractError> {
    let encoded = values
        .iter()
        .map(|value| wire::canonical_with_max(value, 1_048_576))
        .collect::<Result<Vec<_>, _>>()?;
    if encoded.windows(2).all(|pair| pair[0] < pair[1]) {
        Ok(())
    } else {
        Err(invalid(
            "requested action resources must be strictly canonical sorted and unique",
        ))
    }
}

fn scope_covers(scope: &GrantScope, action: &RequestedAction) -> bool {
    if scope.deny.iter().any(|declared| {
        action
            .resources
            .iter()
            .any(|requested| resource_covers(declared, requested))
    }) {
        return false;
    }
    scope
        .allow
        .iter()
        .any(|clause| clause_covers(scope, &clause.resources, action))
}

fn clause_covers(scope: &GrantScope, declared: &[ScopeResource], action: &RequestedAction) -> bool {
    if scope.effect_id == EffectId::MigrationGenerate
        && has_environment(declared) != has_environment(&action.resources)
    {
        return false;
    }
    action.resources.iter().all(|requested| {
        declared
            .iter()
            .any(|candidate| resource_covers(candidate, requested))
    })
}

fn has_environment(values: &[ScopeResource]) -> bool {
    values
        .iter()
        .any(|value| matches!(value, ScopeResource::Environment { .. }))
}

fn resource_covers(declared: &ScopeResource, requested: &ScopeResource) -> bool {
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
        ) => repo_covers(
            *declared_match,
            declared_path,
            *requested_match,
            requested_path,
        ),
        _ => declared == requested,
    }
}

fn repo_covers(
    declared_match: PathMatch,
    declared: &str,
    requested_match: PathMatch,
    requested: &str,
) -> bool {
    if requested_match != PathMatch::Exact {
        return false;
    }
    match declared_match {
        PathMatch::Exact => declared == requested,
        PathMatch::Subtree => {
            declared == "."
                || declared == requested
                || requested
                    .strip_prefix(declared)
                    .is_some_and(|suffix| suffix.starts_with('/'))
        }
    }
}

pub(super) fn usage_at_or_below(value: &RequestedUsage, budget: &GrantBudget) -> bool {
    value.call_count <= budget.max_calls
        && value.cost_usd_micros <= budget.max_cost_usd_micros
        && value.input_tokens <= budget.max_input_tokens
        && value.network_bytes <= budget.max_network_bytes
        && value.output_bytes <= budget.max_output_bytes
        && value.output_tokens <= budget.max_output_tokens
        && value.timeout_ms <= budget.timeout_ms
}
