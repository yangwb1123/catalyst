use std::io::Write;

use serde_json::{Value, json};

use crate::client_instance_session_scope;

use super::super::state::{PendingExecutionConsentGrant, TuiState, io_error, json_text};
use super::super::{RemoteClient, RemoteError};

pub(super) async fn refresh_before_grant<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    pending: &PendingExecutionConsentGrant,
    writer: &mut W,
) -> Result<bool, RemoteError> {
    if let Some(expected) = pending.client_instance_id.as_deref()
        && state.client_instance_filter.as_deref() != Some(expected)
    {
        writeln!(writer, "Execution-consent grant retry requires the original client-instance filter {}. No mutation request was sent.", json_text(expected))
            .map_err(io_error)?;
        return Ok(false);
    }
    let Some(instance_id) = required_instance(state, pending) else {
        return Ok(true);
    };
    let response = match client.read_converged_client_instance_views().await {
        Ok(response) => response,
        Err(error) => return report_refresh_failure(state, &error, writer),
    };
    let Some((session_view, resource_view)) = pair_from_response(&response) else {
        state.mark_client_instance_observations_not_converged();
        writeln!(writer, "Execution-consent grant projection refresh returned an invalid pair. No mutation request was sent.")
            .map_err(io_error)?;
        return Ok(false);
    };
    commit_pair(state, session_view.clone(), resource_view);
    if !conversation_visible(&session_view, &instance_id, &pending.conversation_id) {
        state.reconcile_client_instance_selection();
        writeln!(writer, "Execution-consent grant blocked: conversation {} is not declared for client instance {}. No mutation request was sent.", json_text(&pending.conversation_id), json_text(&instance_id))
            .map_err(io_error)?;
        return Ok(false);
    }
    state.reconcile_client_instance_selection();
    Ok(true)
}

fn required_instance(state: &TuiState, pending: &PendingExecutionConsentGrant) -> Option<String> {
    pending
        .client_instance_id
        .clone()
        .or_else(|| state.client_instance_filter.clone())
}

fn pair_from_response(response: &Value) -> Option<(Value, Value)> {
    Some((
        response.get("session_view")?.clone(),
        response.get("resource_view")?.clone(),
    ))
}

fn commit_pair(state: &mut TuiState, session_view: Value, resource_view: Value) {
    state.client_instance_session_view_observed = Some(session_view);
    state.client_instance_resource_view_observed = Some(resource_view);
    state.mark_client_instance_observations_converged();
}

fn conversation_visible(session_view: &Value, instance_id: &str, conversation_id: &str) -> bool {
    client_instance_session_scope::matches_conversation(
        &json!({"id": conversation_id}),
        Some(session_view),
        Some(instance_id),
    )
}

fn report_refresh_failure<W: Write>(
    state: &mut TuiState,
    error: &RemoteError,
    writer: &mut W,
) -> Result<bool, RemoteError> {
    let pending = state.pending_execution_consent.clone();
    let instance_filter = state.client_instance_filter.clone();
    let cleared = super::super::clear_session_view_after_authorization_error(state, error);
    if cleared {
        state.pending_execution_consent = pending;
        state.client_instance_filter = instance_filter;
    } else {
        state.mark_client_instance_observations_not_converged();
    }
    writeln!(
        writer,
        "Execution-consent grant projection refresh failed: {error}. No mutation request was sent."
    )
    .map_err(io_error)?;
    if cleared {
        writeln!(writer, "Local session view cleared after authorization failure; pending recovery metadata was retained.")
            .map_err(io_error)?;
    }
    Ok(false)
}
