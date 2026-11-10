use crate::runtime_domain::{
    LOCAL_INTENT_RUN_PROFILE_VERSION, LocalIntentCancellation, LocalIntentCancellationDisposition,
    LocalIntentRunProfile, LocalIntentSelection, PROTOCOL_VERSION, PrepareIntentRun, RunInspection,
    RunOutcome, RunResumePoint, RunStoreError, RuntimeEvent, RuntimeEventKind,
};
use rusqlite::{Connection, OptionalExtension, Transaction, params};

use super::{
    bound_run, conflict, corrupt, replay, run_key, run_read, run_write, source, timestamp,
    unavailable, validate_selection,
};

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(super) enum CancelStage {
    Event,
    Receipt,
}

/// The public store entry point holds the Hub execution guard for this entire call.
pub(super) fn cancel_with_hooks(
    connection: &mut Connection,
    request: &LocalIntentSelection,
    clock: impl FnOnce() -> Result<u64, crate::runtime_domain::HubStoreError>,
    mut after_stage: impl FnMut(CancelStage) -> Result<(), RunStoreError>,
) -> Result<LocalIntentCancellation, RunStoreError> {
    validate_selection(request)?;
    let transaction = run_write::immediate(connection)?;
    let source = source::load_selected(&transaction, request)?;
    if let Some(receipt) = existing(&transaction, request, &source)? {
        transaction.commit().map_err(unavailable)?;
        return Ok(receipt);
    }
    let inspection = inspect_binding(&transaction, request, &source)?;
    if let Some(inspection) = &inspection {
        ensure_unexecuted(inspection)?;
    }
    let cancelled_at_ms = clock().map_err(super::super::run_error_from_hub)?;
    if cancelled_at_ms < source.submitted_at
        || inspection
            .as_ref()
            .is_some_and(|run| cancelled_at_ms < run.run.created_at_ms)
    {
        return Err(conflict(
            "clock precedes local intent preparation or submission",
        ));
    }
    let receipt = LocalIntentCancellation {
        intent_id: request.intent_id.clone(),
        run_id: inspection.as_ref().map(|run| run.run.run_id.clone()),
        cancelled_at_ms,
        disposition: LocalIntentCancellationDisposition::Cancelled,
    };
    if let Some(inspection) = &inspection {
        run_write::append_event_locked(&transaction, &terminal_event(inspection, cancelled_at_ms))?;
        after_stage(CancelStage::Event)?;
    }
    insert_receipt(&transaction, request, &receipt)?;
    after_stage(CancelStage::Receipt)?;
    transaction.commit().map_err(unavailable)?;
    Ok(receipt)
}

/// Validates historical cancellation evidence without consulting live consent or time.
pub(super) fn existing(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    source: &source::IntentSource,
) -> Result<Option<LocalIntentCancellation>, RunStoreError> {
    let Some(receipt) = load_receipt(transaction, request, source)? else {
        return Ok(None);
    };
    let inspection = inspect_binding(transaction, request, source)?;
    match (&receipt.run_id, &inspection) {
        (None, None) => {}
        (Some(run_id), Some(inspection))
            if *run_id == inspection.run.run_id
                && receipt.cancelled_at_ms >= inspection.run.created_at_ms
                && inspection.events.len() == 3
                && inspection.events[2] == terminal_event(inspection, receipt.cancelled_at_ms) => {}
        _ => {
            return Err(corrupt(
                "local cancellation differs from its bound Run journal",
            ));
        }
    }
    Ok(Some(receipt))
}

fn load_receipt(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    source: &source::IntentSource,
) -> Result<Option<LocalIntentCancellation>, RunStoreError> {
    let row = transaction
        .query_row(
            "SELECT issuer,subject,tenant_id,project_id,run_id,cancelled_at_ms
         FROM local_intent_cancellations WHERE intent_id=?1",
            [&request.intent_id],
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
    let Some((issuer, subject, tenant, project, run_id, cancelled_at_ms)) = row else {
        return Ok(None);
    };
    if issuer != request.owner.issuer
        || subject != request.owner.subject
        || tenant != request.owner.tenant_id
        || project != request.project_id
        || cancelled_at_ms < source.submitted_at
    {
        return Err(corrupt(
            "local cancellation differs from its immutable source",
        ));
    }
    Ok(Some(LocalIntentCancellation {
        intent_id: request.intent_id.clone(),
        run_id,
        cancelled_at_ms,
        disposition: LocalIntentCancellationDisposition::Replayed,
    }))
}

fn ensure_unexecuted(inspection: &RunInspection) -> Result<(), RunStoreError> {
    if inspection.events.len() == 2
        && matches!(
            inspection.resume_point(),
            Ok(RunResumePoint::StartTurn { turn: 1 })
        )
    {
        Ok(())
    } else {
        Err(conflict(
            "local intent Run has already advanced beyond preparation",
        ))
    }
}

fn inspect_binding(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    source: &source::IntentSource,
) -> Result<Option<RunInspection>, RunStoreError> {
    let Some((run_id, created_at)) = bound_run(transaction, &request.intent_id)? else {
        if run_read::find_run_by_key(transaction, &run_key(&request.intent_id))?.is_some() {
            return Err(corrupt("local intent Run exists without its binding"));
        }
        return Ok(None);
    };
    if created_at < source.submitted_at {
        return Err(corrupt("intent Run preparation precedes its submission"));
    }
    let inspection = run_read::inspect(transaction, &run_id).map_err(binding_error)?;
    let profile = LocalIntentRunProfile {
        v: LOCAL_INTENT_RUN_PROFILE_VERSION,
        profile_id: source.profile_id.clone(),
        execution: inspection.run.execution.clone(),
    };
    let digest = profile
        .digest()
        .map_err(|_| corrupt("bound intent Run profile is invalid"))?;
    if source.profile_sha256.as_slice() != digest {
        return Err(corrupt(
            "bound intent Run differs from its execution profile pin",
        ));
    }
    let preparation = PrepareIntentRun {
        owner: request.owner.clone(),
        intent_id: request.intent_id.clone(),
        project_id: request.project_id.clone(),
        profile,
    };
    // Reuses exact Run key, source Prompt, timestamp, and canonical seed checks.
    replay(transaction, &preparation, source, run_id, created_at).map_err(binding_error)?;
    Ok(Some(inspection))
}

fn binding_error(error: RunStoreError) -> RunStoreError {
    match error {
        RunStoreError::Unavailable { .. } => error,
        _ => corrupt("local intent Run binding or seed is inconsistent"),
    }
}

fn terminal_event(inspection: &RunInspection, cancelled_at_ms: u64) -> RuntimeEvent {
    RuntimeEvent {
        v: PROTOCOL_VERSION,
        session_id: inspection.run.conversation_id.clone(),
        run_id: inspection.run.run_id.clone(),
        seq: 3,
        emitted_at_ms: cancelled_at_ms,
        kind: RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Cancelled,
        },
    }
}

fn insert_receipt(
    transaction: &Transaction<'_>,
    request: &LocalIntentSelection,
    receipt: &LocalIntentCancellation,
) -> Result<(), RunStoreError> {
    transaction
        .execute(
            "INSERT INTO local_intent_cancellations(intent_id,issuer,subject,tenant_id,
         project_id,run_id,cancelled_at_ms) VALUES(?1,?2,?3,?4,?5,?6,?7)",
            params![
                request.intent_id,
                request.owner.issuer,
                request.owner.subject,
                request.owner.tenant_id,
                request.project_id,
                receipt.run_id,
                i64::try_from(receipt.cancelled_at_ms).map_err(unavailable)?
            ],
        )
        .map_err(unavailable)?;
    Ok(())
}
