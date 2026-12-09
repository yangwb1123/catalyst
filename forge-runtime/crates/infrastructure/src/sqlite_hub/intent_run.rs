use crate::runtime_domain::{
    BeginRun, BeginRunResult, IntentRunStore, LocalIntentCancellation, LocalIntentExplanation,
    LocalIntentPage, LocalIntentPageRequest, LocalIntentSelection, LocalIntentSummary,
    PrepareIntentRun, PreparedIntentRun, RUN_STORE_VERSION, RunEntity, RunStoreError,
};
use rusqlite::{Connection, OptionalExtension, Transaction, params};
use sha2::{Digest, Sha256};
use std::fmt::Write as _;

use super::{SqliteHubStore, rows, run_read, run_seed, run_write};

mod bound_read;
mod cancel;
mod execution_check;
mod explanation;
mod inspection;
mod queue_read;
mod source;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
enum PrepareStage {
    Run,
    Binding,
    Seed,
}

impl IntentRunStore for SqliteHubStore {
    fn check_intent_run_execution(
        &self,
        request: &PrepareIntentRun,
        run_id: &str,
    ) -> Result<(), RunStoreError> {
        execution_check::validate_request(request, run_id)?;
        let mut connection =
            super::schema::open_existing_current_live_read_only_database(&self.database_path)
                .map_err(super::run_error_from_hub)?;
        execution_check::check(&mut connection, request, run_id, rows::now_ms)
    }

    fn list_local_intents(
        &self,
        request: &LocalIntentPageRequest,
    ) -> Result<LocalIntentPage, RunStoreError> {
        queue_read::validate_page(request)?;
        queue_read::page(&mut self.connect_run()?, request)
    }

    fn observe_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentSummary, RunStoreError> {
        validate_selection(request)?;
        queue_read::observe(&mut self.connect_run()?, request)
    }

    fn explain_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentExplanation, RunStoreError> {
        validate_selection(request)?;
        explanation::explain(&mut self.connect_run()?, request)
    }

    fn cancel_local_intent(
        &self,
        request: &LocalIntentSelection,
    ) -> Result<LocalIntentCancellation, RunStoreError> {
        validate_selection(request)?;
        let _guard = self.try_acquire_run_execution_guard()?;
        cancel::cancel_with_hooks(&mut self.connect_run()?, request, rows::now_ms, |_| Ok(()))
    }

    fn prepare_intent_run(
        &self,
        request: &PrepareIntentRun,
    ) -> Result<PreparedIntentRun, RunStoreError> {
        validate_request(request)?;
        let mut connection = self.connect_run()?;
        prepare_with_hooks(&mut connection, request, rows::now_ms, |_| Ok(()))
    }
}

fn prepare_with_hooks(
    connection: &mut Connection,
    request: &PrepareIntentRun,
    clock: impl FnOnce() -> Result<u64, crate::runtime_domain::HubStoreError>,
    mut after_stage: impl FnMut(PrepareStage) -> Result<(), RunStoreError>,
) -> Result<PreparedIntentRun, RunStoreError> {
    validate_request(request)?;
    let digest = request.profile.digest()?;
    let transaction = run_write::immediate(connection)?;
    let source = source::load(&transaction, request, &digest)?;
    let cancellation = cancel::existing(&transaction, &selection(request), &source)?;
    let result = if let Some((run_id, created_at)) = bound_run(&transaction, &request.intent_id)? {
        replay(&transaction, request, &source, run_id, created_at)?
    } else {
        if cancellation.is_some() {
            return Err(conflict("local intent was cancelled before preparation"));
        }
        inspection::validate_run_key(&transaction, &request.intent_id, None)?;
        inspection::validate_source_prompt(&transaction, &source)?;
        let now = clock().map_err(super::run_error_from_hub)?;
        source::validate_consent(&transaction, request, &source, now)?;
        create(
            &transaction,
            request,
            &source,
            &digest,
            now,
            &mut after_stage,
        )?
    };
    transaction.commit().map_err(unavailable)?;
    Ok(PreparedIntentRun {
        intent_id: request.intent_id.clone(),
        result,
    })
}

fn validate_request(request: &PrepareIntentRun) -> Result<(), RunStoreError> {
    validate_selection(&selection(request))?;
    request.profile.validate()
}

fn selection(request: &PrepareIntentRun) -> LocalIntentSelection {
    LocalIntentSelection {
        owner: request.owner.clone(),
        intent_id: request.intent_id.clone(),
        project_id: request.project_id.clone(),
    }
}

fn validate_selection(request: &LocalIntentSelection) -> Result<(), RunStoreError> {
    use crate::runtime_domain::{
        MAX_CONVERSATION_OWNER_ISSUER_BYTES, MAX_CONVERSATION_OWNER_SUBJECT_BYTES,
        MAX_CONVERSATION_OWNER_TENANT_BYTES, MAX_HUB_ENTITY_ID_BYTES,
    };
    for (value, maximum, strict) in [
        (
            &request.owner.issuer,
            MAX_CONVERSATION_OWNER_ISSUER_BYTES,
            false,
        ),
        (
            &request.owner.subject,
            MAX_CONVERSATION_OWNER_SUBJECT_BYTES,
            false,
        ),
        (
            &request.owner.tenant_id,
            MAX_CONVERSATION_OWNER_TENANT_BYTES,
            false,
        ),
        (&request.intent_id, MAX_HUB_ENTITY_ID_BYTES, true),
        (&request.project_id, MAX_HUB_ENTITY_ID_BYTES, true),
    ] {
        if value.trim().is_empty()
            || value.len() > maximum
            || (strict && value.trim() != value)
            || value.chars().any(char::is_control)
        {
            return Err(conflict("invalid local intent preparation identity"));
        }
    }
    Ok(())
}

fn create(
    transaction: &Transaction<'_>,
    request: &PrepareIntentRun,
    source: &source::IntentSource,
    digest: &[u8; 32],
    created_at: u64,
    after_stage: &mut impl FnMut(PrepareStage) -> Result<(), RunStoreError>,
) -> Result<BeginRunResult, RunStoreError> {
    let run_id = rows::new_id(transaction, "run").map_err(super::run_error_from_hub)?;
    let begin = begin_request(request, source, run_id, created_at);
    let result = run_write::begin_run_locked(transaction, &begin)?;
    if result.disposition != crate::runtime_domain::BeginRunDisposition::Created {
        return Err(conflict(
            "intent Run key is already bound to another operation",
        ));
    }
    after_stage(PrepareStage::Run)?;
    insert_binding(transaction, request, digest, &result.run)?;
    after_stage(PrepareStage::Binding)?;
    run_seed::ensure_seed_prefix(transaction, &result)?;
    after_stage(PrepareStage::Seed)?;
    Ok(result)
}

fn replay(
    transaction: &Transaction<'_>,
    request: &PrepareIntentRun,
    source: &source::IntentSource,
    run_id: String,
    created_at: u64,
) -> Result<BeginRunResult, RunStoreError> {
    let inspection = inspection::inspect(transaction, &run_id)?;
    if inspection.run.created_at_ms != created_at {
        return Err(corrupt("intent binding timestamp differs from its Run"));
    }
    inspection::validate_run_key(transaction, &request.intent_id, Some(&run_id))?;
    let begin = begin_request(request, source, run_id, created_at);
    let result = run_write::begin_run_locked(transaction, &begin)?;
    if result.disposition != crate::runtime_domain::BeginRunDisposition::Replayed
        || result.run.run_id != inspection.run.run_id
    {
        return Err(corrupt("intent binding references an uncommitted Run key"));
    }
    run_seed::ensure_seed_prefix(transaction, &result)?;
    Ok(result)
}

fn begin_request(
    request: &PrepareIntentRun,
    source: &source::IntentSource,
    run_id: String,
    created_at_ms: u64,
) -> BeginRun {
    BeginRun {
        v: RUN_STORE_VERSION,
        run_id,
        conversation_id: source.conversation_id.clone(),
        prompt_id: source.prompt_id.clone(),
        project_id: request.project_id.clone(),
        execution: request.profile.execution.clone(),
        idempotency_key: run_key(&request.intent_id),
        created_at_ms,
    }
}

fn run_key(intent_id: &str) -> String {
    let digest = Sha256::digest(intent_id.as_bytes());
    let mut key = String::from("intent-run:");
    for byte in digest {
        write!(&mut key, "{byte:02x}").expect("writing to a String cannot fail");
    }
    key
}

fn bound_run(
    transaction: &Transaction<'_>,
    intent_id: &str,
) -> Result<Option<(String, u64)>, RunStoreError> {
    transaction
        .query_row(
            "SELECT run_id, prepared_at_ms FROM intent_run_bindings WHERE intent_id = ?1",
            [intent_id],
            |row| Ok((row.get(0)?, timestamp(row, 1)?)),
        )
        .optional()
        .map_err(unavailable)
}

fn timestamp(row: &rusqlite::Row<'_>, index: usize) -> rusqlite::Result<u64> {
    let value: i64 = row.get(index)?;
    u64::try_from(value).map_err(|error| {
        rusqlite::Error::FromSqlConversionFailure(
            index,
            rusqlite::types::Type::Integer,
            Box::new(error),
        )
    })
}

fn insert_binding(
    transaction: &Transaction<'_>,
    request: &PrepareIntentRun,
    digest: &[u8; 32],
    run: &crate::runtime_domain::RunRecord,
) -> Result<(), RunStoreError> {
    let timestamp = i64::try_from(run.created_at_ms).map_err(unavailable)?;
    transaction
        .execute(
            "INSERT INTO intent_run_bindings(intent_id, issuer, subject, tenant_id, run_id,
           project_id, profile_id, profile_sha256, prepared_at_ms)
         VALUES(?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)",
            params![
                request.intent_id,
                request.owner.issuer,
                request.owner.subject,
                request.owner.tenant_id,
                run.run_id,
                request.project_id,
                request.profile.profile_id,
                digest.as_slice(),
                timestamp
            ],
        )
        .map_err(unavailable)?;
    Ok(())
}

fn conflict(message: &str) -> RunStoreError {
    RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: message.into(),
    }
}

fn corrupt(message: &str) -> RunStoreError {
    RunStoreError::Corrupt {
        message: message.into(),
    }
}

fn unavailable(error: impl std::fmt::Display) -> RunStoreError {
    RunStoreError::Unavailable {
        message: error.to_string(),
    }
}

#[cfg(test)]
#[path = "tests/intent_run.rs"]
mod tests;
