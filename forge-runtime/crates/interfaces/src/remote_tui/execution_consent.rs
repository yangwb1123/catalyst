use std::{
    io::Write,
    time::{SystemTime, UNIX_EPOCH},
};

use super::super::execution_consent_mutation::{
    self, ValidatedGrantExecutionConsent, ValidatedRevokeExecutionConsent,
};
use super::state::{
    ExecutionConsentPreview, PendingExecutionConsent, PendingExecutionConsentGrant,
    PendingExecutionConsentRevoke, TuiState, io_error, json_text, new_idempotency_key,
};
use super::{RemoteClient, RemoteError};

#[path = "execution_consent/projection.rs"]
mod projection;
#[path = "execution_consent/recovery.rs"]
mod recovery;
pub(super) use recovery::write_pending_recovery;

const MAX_SAFE_JSON_INTEGER: u64 = 9_007_199_254_740_991;

/// Reads and retains the selected session's strict confirmation anchors.
pub(super) async fn preview<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    argument: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if !argument.trim().is_empty() {
        return write_preview_usage(writer);
    }
    let Some(conversation_id) = selected_conversation_id(state, writer)?.map(str::to_owned) else {
        return Ok(());
    };
    if !super::commands::ensure_conversation_visible_to_client_instance(
        state,
        &conversation_id,
        writer,
    )? {
        return Ok(());
    }
    state.execution_consent_preview = None;
    let response = match client.preview_execution_consent(&conversation_id).await {
        Ok(response) => response,
        Err(error) => return report_preview_error(state, &error, writer),
    };
    let validated = match super::super::execution_consent_preview::validate_response(
        &response,
        &conversation_id,
    ) {
        Ok(validated) => validated,
        Err(error) => {
            writeln!(
                writer,
                "Execution-consent preview response failed validation: {error}"
            )
            .map_err(io_error)?;
            return Ok(());
        }
    };
    super::super::execution_consent_preview::render_human(&response, &conversation_id, writer)?;
    state.execution_consent_preview = Some(validated);
    Ok(())
}

/// Starts one explicit grant using only the last validated preview anchors.
pub(super) async fn grant<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    argument: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if super::writes::pending_write_blocks(state, writer)? {
        return Ok(());
    }
    let Some(expires_at_ms) = parse_grant_argument(argument, writer)? else {
        return Ok(());
    };
    let Some(preview) = confirmed_preview(state, writer)? else {
        return Ok(());
    };
    let now_ms = current_time_ms()?;
    if !valid_initial_expiry(expires_at_ms, preview.maximum_ttl_ms, now_ms) {
        writeln!(
            writer,
            "Consent expiry must be a future JSON-safe timestamp within the preview maximum TTL."
        )
        .map_err(io_error)?;
        return Ok(());
    }
    state.pending_execution_consent = Some(PendingExecutionConsent::Grant(
        PendingExecutionConsentGrant {
            conversation_id: preview.conversation_id,
            project_id: preview.project_id,
            profile_id: preview.profile_id,
            profile_sha256: preview.profile_sha256,
            expires_at_ms,
            idempotency_key: new_idempotency_key()?,
            client_instance_id: state.client_instance_filter.clone(),
        },
    ));
    retry_pending(client, state, writer).await
}

/// Starts one explicit revocation for the exact supplied grant identifier.
pub(super) async fn revoke<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    argument: &str,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if super::writes::pending_write_blocks(state, writer)? {
        return Ok(());
    }
    let grant_id = argument.trim();
    if grant_id.is_empty()
        || grant_id.split_whitespace().count() != 1
        || super::super::validation::validate_entity_id(grant_id, "execution consent grant")
            .is_err()
    {
        writeln!(writer, "Use execution-consent-revoke GRANT_ID.").map_err(io_error)?;
        return Ok(());
    }
    state.pending_execution_consent = Some(PendingExecutionConsent::Revoke(
        PendingExecutionConsentRevoke {
            grant_id: grant_id.to_owned(),
            idempotency_key: new_idempotency_key()?,
        },
    ));
    retry_pending(client, state, writer).await
}

pub(super) async fn retry_pending<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    writer: &mut W,
) -> Result<(), RemoteError> {
    match state.pending_execution_consent.clone() {
        Some(PendingExecutionConsent::Grant(pending)) => {
            retry_grant(client, state, &pending, writer).await
        }
        Some(PendingExecutionConsent::Revoke(pending)) => {
            retry_revoke(client, state, &pending, writer).await
        }
        None => Ok(()),
    }
}

async fn retry_grant<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    pending: &PendingExecutionConsentGrant,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if !projection::refresh_before_grant(client, state, pending, writer).await? {
        return Ok(());
    }
    let request = execution_consent_mutation::build_grant_request(
        &pending.project_id,
        &pending.profile_id,
        &pending.profile_sha256,
        pending.expires_at_ms,
    )?;
    let result = client
        .grant_execution_consent(&pending.conversation_id, &pending.idempotency_key, &request)
        .await;
    let validated = match result {
        Ok((status, response)) => {
            execution_consent_mutation::validate_grant_response(status, &response, &request)
        }
        Err(error) => Err(error),
    };
    match validated {
        Ok(receipt) => report_grant_success(state, &receipt, writer),
        Err(error) => report_grant_error(state, &error, writer),
    }
}

async fn retry_revoke<W: Write>(
    client: &RemoteClient,
    state: &mut TuiState,
    pending: &PendingExecutionConsentRevoke,
    writer: &mut W,
) -> Result<(), RemoteError> {
    let result = client
        .revoke_execution_consent(&pending.grant_id, &pending.idempotency_key)
        .await;
    let validated = match result {
        Ok((status, response)) => execution_consent_mutation::validate_revoke_response(
            status,
            &response,
            &pending.grant_id,
        ),
        Err(error) => Err(error),
    };
    match validated {
        Ok(receipt) => report_revoke_success(state, &receipt, writer),
        Err(error) => report_revoke_error(state, &error, writer),
    }
}

fn report_grant_success<W: Write>(
    state: &mut TuiState,
    receipt: &ValidatedGrantExecutionConsent,
    writer: &mut W,
) -> Result<(), RemoteError> {
    state.pending_execution_consent = None;
    state.execution_consent_preview = None;
    if receipt.replayed {
        writeln!(writer, "Execution-consent grant replayed historical receipt for {}. The receipt does not prove that consent is currently active.", json_text(&receipt.grant_id))
            .map_err(io_error)?;
    } else {
        writeln!(
            writer,
            "Execution consent granted as {}.",
            json_text(&receipt.grant_id)
        )
        .map_err(io_error)?;
    }
    write_no_execution_effects(writer)
}

fn report_revoke_success<W: Write>(
    state: &mut TuiState,
    receipt: &ValidatedRevokeExecutionConsent,
    writer: &mut W,
) -> Result<(), RemoteError> {
    state.pending_execution_consent = None;
    if receipt.replayed {
        writeln!(writer, "Execution-consent revoke replayed historical receipt {} for grant {}. The receipt does not assert any current consent state.", json_text(&receipt.event_id), json_text(&receipt.grant_id))
            .map_err(io_error)?;
    } else {
        writeln!(
            writer,
            "Execution consent revoked for grant {} (event {}).",
            json_text(&receipt.grant_id),
            json_text(&receipt.event_id)
        )
        .map_err(io_error)?;
    }
    write_no_execution_effects(writer)
}

fn report_grant_error<W: Write>(
    state: &mut TuiState,
    error: &RemoteError,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if super::response_status(error).is_some_and(|status| matches!(status, 401 | 403)) {
        state.clear_remote_session_view();
        writeln!(writer, "Execution-consent grant was rejected: {error}").map_err(io_error)?;
        return writeln!(
            writer,
            "Local session view cleared after authorization failure."
        )
        .map_err(io_error);
    }
    if super::response_status(error) == Some(409) {
        state.pending_execution_consent = None;
        state.execution_consent_preview = None;
        return writeln!(writer, "Execution-consent grant binding changed: {error}. Run execution-consent-preview again; no automatic retry was attempted.")
            .map_err(io_error);
    }
    if super::response_status(error).is_some_and(super::definitive_client_rejection) {
        state.pending_execution_consent = None;
        return writeln!(writer, "Execution-consent grant was rejected: {error}").map_err(io_error);
    }
    writeln!(writer, "Execution-consent grant outcome is unconfirmed: {error}. Enter retry to resend the identical request and idempotency key; no automatic retry was attempted.")
        .map_err(io_error)
}

fn report_revoke_error<W: Write>(
    state: &mut TuiState,
    error: &RemoteError,
    writer: &mut W,
) -> Result<(), RemoteError> {
    if super::response_status(error).is_some_and(|status| matches!(status, 401 | 403)) {
        state.clear_remote_session_view();
        writeln!(writer, "Execution-consent revoke was rejected: {error}").map_err(io_error)?;
        return writeln!(
            writer,
            "Local session view cleared after authorization failure."
        )
        .map_err(io_error);
    }
    if super::response_status(error).is_some_and(super::definitive_client_rejection) {
        state.pending_execution_consent = None;
        return writeln!(writer, "Execution-consent revoke was rejected: {error}")
            .map_err(io_error);
    }
    writeln!(writer, "Execution-consent revoke outcome is unconfirmed: {error}. Enter retry to resend the identical grant and idempotency key; no automatic retry was attempted.")
        .map_err(io_error)
}

fn parse_grant_argument<W: Write>(
    argument: &str,
    writer: &mut W,
) -> Result<Option<u64>, RemoteError> {
    let mut expires_at_ms = None;
    let mut confirmed = false;
    let mut tokens = argument.split_whitespace();
    while let Some(token) = tokens.next() {
        match token {
            "--expires-at-ms" if expires_at_ms.is_none() => {
                expires_at_ms = tokens.next().and_then(|value| value.parse::<u64>().ok());
                if expires_at_ms.is_none() {
                    return write_grant_usage(writer).map(|()| None);
                }
            }
            "--confirm-execution-profile" if !confirmed => confirmed = true,
            _ => return write_grant_usage(writer).map(|()| None),
        }
    }
    if !confirmed || expires_at_ms.is_none() {
        return write_grant_usage(writer).map(|()| None);
    }
    Ok(expires_at_ms)
}

fn valid_initial_expiry(expires_at_ms: u64, maximum_ttl_ms: u64, now_ms: u64) -> bool {
    expires_at_ms <= MAX_SAFE_JSON_INTEGER
        && expires_at_ms > now_ms
        && expires_at_ms - now_ms <= maximum_ttl_ms
}

fn current_time_ms() -> Result<u64, RemoteError> {
    let millis = SystemTime::now()
        .duration_since(UNIX_EPOCH)
        .map_err(|_| RemoteError("system clock is before the Unix epoch".into()))?
        .as_millis();
    u64::try_from(millis)
        .ok()
        .filter(|value| *value <= MAX_SAFE_JSON_INTEGER)
        .ok_or_else(|| RemoteError("system clock exceeds the JSON-safe range".into()))
}

fn preview_matches_selected(state: &TuiState, conversation_id: &str) -> bool {
    state.selected_id.as_deref() == Some(conversation_id) && state.selected_conversation().is_some()
}

fn confirmed_preview<W: Write>(
    state: &mut TuiState,
    writer: &mut W,
) -> Result<Option<ExecutionConsentPreview>, RemoteError> {
    let Some(preview) = state.execution_consent_preview.clone() else {
        writeln!(
            writer,
            "Run execution-consent-preview before granting consent."
        )
        .map_err(io_error)?;
        return Ok(None);
    };
    if preview_matches_selected(state, &preview.conversation_id) {
        return Ok(Some(preview));
    }
    state.execution_consent_preview = None;
    writeln!(
        writer,
        "The consent preview is stale; preview the selected session again."
    )
    .map_err(io_error)?;
    Ok(None)
}

fn selected_conversation_id<'a, W: Write>(
    state: &'a TuiState,
    writer: &mut W,
) -> Result<Option<&'a str>, RemoteError> {
    let Some(conversation_id) = state.selected_id.as_deref() else {
        writeln!(
            writer,
            "Open a session before viewing its execution-consent preview."
        )
        .map_err(io_error)?;
        return Ok(None);
    };
    if state.selected_conversation().is_none() {
        writeln!(
            writer,
            "Refresh or open the selected session before viewing its execution-consent preview."
        )
        .map_err(io_error)?;
        return Ok(None);
    }
    Ok(Some(conversation_id))
}

fn report_preview_error<W: Write>(
    state: &mut TuiState,
    error: &RemoteError,
    writer: &mut W,
) -> Result<(), RemoteError> {
    let cleared = super::clear_session_view_after_authorization_error(state, error);
    writeln!(writer, "Execution-consent preview request failed: {error}").map_err(io_error)?;
    if cleared {
        writeln!(
            writer,
            "Local session view cleared after authorization failure."
        )
        .map_err(io_error)?;
    }
    Ok(())
}

fn write_preview_usage<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(writer, "Use execution-consent-preview with the selected session and no arguments. It is read-only and does not grant consent or start a Run.")
        .map_err(io_error)
}

fn write_grant_usage<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(writer, "Use execution-consent-grant --expires-at-ms MS --confirm-execution-profile after a successful preview.")
        .map_err(io_error)
}

fn write_no_execution_effects<W: Write>(writer: &mut W) -> Result<(), RemoteError> {
    writeln!(writer, "Consent admission did not create or start a Run, select a device, acquire a lease, dispatch work, or contact a Runner.")
        .map_err(io_error)
}

#[cfg(test)]
mod tests {
    use super::{MAX_SAFE_JSON_INTEGER, valid_initial_expiry};

    #[test]
    fn initial_expiry_is_future_safe_and_bounded_by_preview() {
        assert!(valid_initial_expiry(1_500, 500, 1_000));
        assert!(!valid_initial_expiry(1_000, 500, 1_000));
        assert!(!valid_initial_expiry(1_501, 500, 1_000));
        assert!(!valid_initial_expiry(MAX_SAFE_JSON_INTEGER + 1, 500, 1_000));
    }
}
