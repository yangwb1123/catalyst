use crate::runtime_domain::{
    LocalIntentDiagnosis, LocalIntentExplanation, LocalIntentPreparation, LocalIntentSelection,
    RunInspection, RunRecoveryState, RunResumePoint, RunStoreError,
};
use rusqlite::{Connection, TransactionBehavior};

use super::{corrupt, inspection, queue_read, unavailable, validate_selection};

pub(super) fn explain(
    connection: &mut Connection,
    selection: &LocalIntentSelection,
) -> Result<LocalIntentExplanation, RunStoreError> {
    explain_with_hook(connection, selection, || Ok(()))
}

pub(super) fn explain_with_hook(
    connection: &mut Connection,
    selection: &LocalIntentSelection,
    after_observation: impl FnOnce() -> Result<(), RunStoreError>,
) -> Result<LocalIntentExplanation, RunStoreError> {
    validate_selection(selection)?;
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(unavailable)?;
    let intent = queue_read::observe_snapshot(&transaction, selection)?;
    after_observation()?;
    let inspection = intent
        .run
        .as_ref()
        .map(|run| inspection::inspect(&transaction, &run.run_id))
        .transpose()?;
    let diagnosis = diagnose(intent.preparation, inspection.as_ref())?;
    transaction.commit().map_err(unavailable)?;
    Ok(LocalIntentExplanation {
        intent,
        diagnosis,
        journal_inspected: inspection.is_some(),
    })
}

fn diagnose(
    preparation: LocalIntentPreparation,
    inspection: Option<&RunInspection>,
) -> Result<LocalIntentDiagnosis, RunStoreError> {
    if preparation == LocalIntentPreparation::Cancelled {
        return Ok(LocalIntentDiagnosis::Cancelled);
    }
    let Some(inspection) = inspection else {
        return Ok(LocalIntentDiagnosis::Unprepared);
    };
    match &inspection.recovery.state {
        RunRecoveryState::Terminal { .. } => Ok(LocalIntentDiagnosis::Terminal),
        RunRecoveryState::PendingTool { .. } => Ok(LocalIntentDiagnosis::PendingToolEffect),
        RunRecoveryState::Incomplete => {
            let point = inspection
                .resume_point()
                .map_err(|error| corrupt(&error.message))?;
            if inspection.events.len() == 2
                && matches!(point, RunResumePoint::StartTurn { turn: 1 })
            {
                Ok(LocalIntentDiagnosis::SeedOnly)
            } else {
                Ok(LocalIntentDiagnosis::RecoveryRequired)
            }
        }
    }
}
