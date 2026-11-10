use crate::runtime_domain::{
    HubStoreError, MAX_HUB_ENTITY_ID_BYTES, PrepareIntentRun, RunStoreError, RuntimeEventKind,
};
use rusqlite::{Connection, TransactionBehavior};

use super::{bound_read, bound_run, conflict, selection, source, unavailable};
use crate::sqlite_hub::{owned_run_read, run_error_from_hub};

pub(super) fn validate_request(
    request: &PrepareIntentRun,
    run_id: &str,
) -> Result<(), RunStoreError> {
    super::validate_request(request)?;
    if run_id.is_empty()
        || run_id.len() > MAX_HUB_ENTITY_ID_BYTES
        || run_id.trim() != run_id
        || run_id.chars().any(char::is_control)
    {
        return Err(conflict("invalid local intent Run identity"));
    }
    Ok(())
}

/// A short read snapshot, never a durable authorization for a later invocation.
/// The execution caller retains its guard after this transaction has closed.
pub(super) fn check(
    connection: &mut Connection,
    request: &PrepareIntentRun,
    run_id: &str,
    clock: impl FnOnce() -> Result<u64, HubStoreError>,
) -> Result<(), RunStoreError> {
    validate_request(request, run_id)?;
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(unavailable)?;
    let source = source::load(&transaction, request, &request.profile.digest()?)?;
    let selected = selection(request);
    let (bound_id, prepared_at) = bound_run(&transaction, &request.intent_id)?
        .ok_or_else(|| conflict("local intent has no prepared Run"))?;
    if bound_id != run_id {
        return Err(conflict("local intent is bound to a different Run"));
    }
    bound_read::validate(&transaction, &selected, &source, run_id, prepared_at)?;
    reject_cancellation(&transaction, &request.intent_id)?;
    let latest =
        owned_run_read::bounded_latest_run_event(&transaction, &source.conversation_id, run_id)
            .map_err(run_error_from_hub)?;
    if latest.seq < 2
        || matches!(
            latest.kind,
            RuntimeEventKind::RunFinished { .. } | RuntimeEventKind::ToolStarted { .. }
        )
    {
        return Err(conflict(
            "local intent Run cannot release another invocation",
        ));
    }
    let now = clock().map_err(run_error_from_hub)?;
    if now < prepared_at || now < latest.emitted_at_ms {
        return Err(conflict("clock precedes local intent Run progress"));
    }
    source::validate_consent(&transaction, request, &source, now)?;
    transaction.commit().map_err(unavailable)
}

fn reject_cancellation(
    transaction: &rusqlite::Transaction<'_>,
    intent_id: &str,
) -> Result<(), RunStoreError> {
    let cancelled: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM local_intent_cancellations WHERE intent_id=?1)",
            [intent_id],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if cancelled {
        return Err(conflict("local intent was cancelled"));
    }
    Ok(())
}
