use crate::runtime_domain::{
    LocalIntentPreparation, LocalIntentSelection, LocalIntentSummary, MAX_RUN_EVENT_JSON_BYTES,
    OwnedRunStatus, OwnedRunSummary, PendingRunIntent, RunStoreError,
};
use crate::sqlite_hub::{owned_run_read, run_error_from_hub};
use rusqlite::{OptionalExtension, Transaction, params};

use super::super::{bound_read, bound_run, corrupt, run_key, source, timestamp, unavailable};
use super::{MAX_SAFE_INTEGER, MAX_SOURCE_EVENT_BYTES};

pub(super) fn project(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
    admission: PendingRunIntent,
    source: &source::IntentSource,
    source_bytes: &mut usize,
) -> Result<Option<LocalIntentSummary>, RunStoreError> {
    let binding = bound_run(transaction, &selection.intent_id)?;
    let run = if let Some((run_id, prepared_at)) = &binding {
        bound_read::validate(transaction, selection, source, run_id, *prepared_at)?;
        let maximum_source_bytes = source_byte_limit(*source_bytes);
        let Some(summary) = owned_run_read::bounded_run_summary(
            transaction,
            &source.conversation_id,
            run_id,
            source_bytes,
            maximum_source_bytes,
        )
        .map_err(run_error_from_hub)?
        else {
            return Ok(None);
        };
        if summary.latest_sequence < 2 || summary.latest_sequence > MAX_SAFE_INTEGER {
            return Err(corrupt("local intent Run has no complete journal seed"));
        }
        Some(summary)
    } else {
        validate_unprepared(transaction, selection)?;
        None
    };
    let prepared_at_ms = binding.as_ref().map(|(_, timestamp)| *timestamp);
    let cancelled_at_ms = cancellation(transaction, selection, source, run.as_ref())?;
    let preparation = if cancelled_at_ms.is_some() {
        LocalIntentPreparation::Cancelled
    } else if run.is_some() {
        LocalIntentPreparation::Prepared
    } else {
        LocalIntentPreparation::Unprepared
    };
    Ok(Some(LocalIntentSummary {
        admission,
        preparation,
        run,
        prepared_at_ms,
        cancelled_at_ms,
    }))
}

fn source_byte_limit(source_bytes: usize) -> usize {
    // One valid durable event may exceed the usual aggregate page budget.
    // Unprepared rows charge no bytes; later bound payloads use the normal cap.
    if source_bytes == 0 {
        MAX_RUN_EVENT_JSON_BYTES
    } else {
        MAX_SOURCE_EVENT_BYTES
    }
}

fn validate_unprepared(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
) -> Result<(), RunStoreError> {
    let unbound: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM runs WHERE idempotency_key=?1)",
            [run_key(&selection.intent_id)],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if unbound {
        Err(corrupt("local intent Run exists without its binding"))
    } else {
        Ok(())
    }
}

fn cancellation(
    transaction: &Transaction<'_>,
    selection: &LocalIntentSelection,
    source: &source::IntentSource,
    run: Option<&OwnedRunSummary>,
) -> Result<Option<u64>, RunStoreError> {
    let row = transaction
        .query_row(
            "SELECT issuer,subject,tenant_id,project_id,run_id,cancelled_at_ms
         FROM local_intent_cancellations WHERE intent_id=?1",
            [&selection.intent_id],
            |row| {
                Ok((
                    row.get::<_, String>(0)?,
                    row.get::<_, String>(1)?,
                    row.get::<_, String>(2)?,
                    row.get::<_, String>(3)?,
                    row.get::<_, Option<String>>(4)?,
                    timestamp(row, 5)?,
                ))
            },
        )
        .optional()
        .map_err(unavailable)?;
    let Some((issuer, subject, tenant, project, run_id, cancelled_at)) = row else {
        return Ok(None);
    };
    if issuer != selection.owner.issuer
        || subject != selection.owner.subject
        || tenant != selection.owner.tenant_id
        || project != selection.project_id
        || cancelled_at < source.submitted_at
        || cancelled_at > MAX_SAFE_INTEGER
    {
        return Err(corrupt(
            "local cancellation differs from its immutable source",
        ));
    }
    validate_cancelled_run(transaction, run_id, run, cancelled_at)?;
    Ok(Some(cancelled_at))
}

fn validate_cancelled_run(
    transaction: &Transaction<'_>,
    run_id: Option<String>,
    run: Option<&OwnedRunSummary>,
    cancelled_at: u64,
) -> Result<(), RunStoreError> {
    match (run_id, run) {
        (None, None) => {}
        (Some(run_id), Some(run))
            if run_id == run.run_id
                && run.status == OwnedRunStatus::Cancelled
                && run.latest_sequence == 3
                && cancelled_at >= run.created_at_ms =>
        {
            let timestamp_matches: bool = transaction
                .query_row(
                    "SELECT json_extract(event_json,'$.emitted_at_ms')=?2
                 FROM run_events WHERE run_id=?1 AND seq=3",
                    params![run_id, i64::try_from(cancelled_at).map_err(unavailable)?],
                    |row| row.get(0),
                )
                .map_err(|_| corrupt("local cancellation event is invalid"))?;
            if !timestamp_matches {
                return Err(corrupt("local cancellation differs from its Run event"));
            }
        }
        _ => return Err(corrupt("local cancellation differs from its bound Run")),
    }
    Ok(())
}
