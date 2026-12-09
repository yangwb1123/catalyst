use crate::runtime_domain::{
    MAX_RUN_EXECUTION_JSON_BYTES, MAX_RUN_LIST_LIMIT, RUN_STORE_VERSION, RunEntity, RunExecution,
    RunInspection, RunJournalCursor, RunRecord, RunStoreError, RuntimeEvent,
};
use rusqlite::{Connection, OptionalExtension, Row, TransactionBehavior, params};

use super::run_integrity::validate_bound_prompt;

mod journal;
mod payload;

#[cfg(test)]
pub(super) use journal::load_events_with_observer;
use payload::conversion_error;

const RUN_COLUMNS: &str = "id, conversation_id, prompt_id, project_id, execution_json, \
                           idempotency_key, protocol_version, created_at_ms";

pub(super) struct StoredRun {
    pub record: RunRecord,
    pub idempotency_key: String,
}

pub(super) fn inspect(
    connection: &Connection,
    run_id: &str,
) -> Result<RunInspection, RunStoreError> {
    inspect_snapshot(connection, run_id, || Ok(()))
}

pub(super) fn inspect_transaction(
    connection: &mut Connection,
    run_id: &str,
) -> Result<RunInspection, RunStoreError> {
    inspect_transaction_with_hook(connection, run_id, || Ok(()))
}

fn inspect_transaction_with_hook<F>(
    connection: &mut Connection,
    run_id: &str,
    after_cursor: F,
) -> Result<RunInspection, RunStoreError>
where
    F: FnOnce() -> Result<(), RunStoreError>,
{
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .map_err(|error| read_error(&error))?;
    let inspection = inspect_snapshot(&transaction, run_id, after_cursor)?;
    transaction.commit().map_err(|error| read_error(&error))?;
    Ok(inspection)
}

fn inspect_snapshot<F>(
    connection: &Connection,
    run_id: &str,
    after_cursor: F,
) -> Result<RunInspection, RunStoreError>
where
    F: FnOnce() -> Result<(), RunStoreError>,
{
    let inspection = inspect_base_snapshot(connection, run_id, after_cursor)?;
    super::run_lineage_read::validate_inspection(connection, &inspection)?;
    Ok(inspection)
}

pub(super) fn inspect_base(
    connection: &Connection,
    run_id: &str,
) -> Result<RunInspection, RunStoreError> {
    inspect_base_snapshot(connection, run_id, || Ok(()))
}

fn inspect_base_snapshot<F>(
    connection: &Connection,
    run_id: &str,
    after_cursor: F,
) -> Result<RunInspection, RunStoreError>
where
    F: FnOnce() -> Result<(), RunStoreError>,
{
    let stored = find_run(connection, run_id)?.ok_or_else(|| not_found(RunEntity::Run, run_id))?;
    let journal = load_cursor(connection, &stored.record)?;
    after_cursor()?;
    let loaded = journal::load_events(connection, run_id)?;
    validate_bound_prompt(connection, &stored.record, &loaded.events)?;
    let inspection = RunInspection::validate(stored.record, loaded.events).map_err(|error| {
        RunStoreError::Corrupt {
            message: error.message,
        }
    })?;
    journal::validate_cursor_snapshot(&inspection, &journal, loaded.total_bytes)?;
    Ok(inspection)
}

#[cfg(test)]
pub(super) fn inspect_after_cursor<F>(
    connection: &mut Connection,
    run_id: &str,
    after_cursor: F,
) -> Result<RunInspection, RunStoreError>
where
    F: FnOnce() -> Result<(), RunStoreError>,
{
    inspect_transaction_with_hook(connection, run_id, after_cursor)
}

pub(super) struct StoredJournal {
    pub cursor: RunJournalCursor,
    pub total_bytes: usize,
}

pub(super) fn load_cursor(
    connection: &Connection,
    record: &RunRecord,
) -> Result<StoredJournal, RunStoreError> {
    journal::load_cursor(connection, record)
}

pub(super) fn list_runs(
    connection: &Connection,
    conversation_id: Option<&str>,
    limit: usize,
) -> Result<Vec<RunRecord>, RunStoreError> {
    validate_list_limit(limit)?;
    if let Some(id) = conversation_id {
        ensure_conversation_exists(connection, id)?;
    }
    let limit = i64::try_from(limit).map_err(|error| RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: error.to_string(),
    })?;
    match conversation_id {
        Some(id) => query_runs(
            connection,
            "WHERE conversation_id = ?1 ORDER BY created_at_ms DESC, id DESC LIMIT ?2",
            params![id, limit],
        ),
        None => query_runs(
            connection,
            "ORDER BY created_at_ms DESC, id DESC LIMIT ?1",
            [limit],
        ),
    }
}

pub(super) fn find_run(
    connection: &Connection,
    run_id: &str,
) -> Result<Option<StoredRun>, RunStoreError> {
    connection
        .query_row(
            &format!("SELECT {RUN_COLUMNS} FROM runs WHERE id = ?1"),
            [run_id],
            stored_run,
        )
        .optional()
        .map_err(|error| read_error(&error))
}

pub(super) fn find_run_by_key(
    connection: &Connection,
    key: &str,
) -> Result<Option<StoredRun>, RunStoreError> {
    connection
        .query_row(
            &format!("SELECT {RUN_COLUMNS} FROM runs WHERE idempotency_key = ?1"),
            [key],
            stored_run,
        )
        .optional()
        .map_err(|error| read_error(&error))
}

pub(super) fn record_by_key(
    connection: &Connection,
    key: &str,
) -> Result<Option<RunRecord>, RunStoreError> {
    find_run_by_key(connection, key)?
        .map(listed_record)
        .transpose()
}

pub(super) fn validate_stored_run(stored: &StoredRun) -> Result<(), RunStoreError> {
    RunInspection::validate(stored.record.clone(), Vec::new())
        .map(|_| ())
        .map_err(|error| RunStoreError::Corrupt {
            message: error.message,
        })
}

pub(super) fn load_event_at(
    connection: &Connection,
    run_id: &str,
    sequence: u64,
) -> Result<Option<RuntimeEvent>, RunStoreError> {
    journal::load_event_at(connection, run_id, sequence)
}

pub(super) fn last_event_sequence(
    connection: &Connection,
    run_id: &str,
) -> Result<u64, RunStoreError> {
    let sequence: Option<i64> = connection
        .query_row(
            "SELECT MAX(seq) FROM run_events WHERE run_id = ?1",
            [run_id],
            |row| row.get(0),
        )
        .map_err(|error| read_error(&error))?;
    u64::try_from(sequence.unwrap_or(0)).map_err(|error| RunStoreError::Corrupt {
        message: format!("invalid stored Run tail sequence: {error}"),
    })
}

fn corrupt(message: &str) -> RunStoreError {
    RunStoreError::Corrupt {
        message: message.into(),
    }
}

fn stored_run(row: &Row<'_>) -> rusqlite::Result<StoredRun> {
    let execution_json = payload::text(
        row,
        4,
        MAX_RUN_EXECUTION_JSON_BYTES,
        "stored Run execution exceeds its byte limit",
    )?;
    let execution: RunExecution = serde_json::from_str(execution_json)
        .map_err(|error| conversion_error(4, &error.to_string()))?;
    let protocol_version = u16::try_from(row.get::<_, i64>(6)?).map_err(|error| {
        rusqlite::Error::FromSqlConversionFailure(
            6,
            rusqlite::types::Type::Integer,
            Box::new(error),
        )
    })?;
    let created_at_ms = u64::try_from(row.get::<_, i64>(7)?).map_err(|error| {
        rusqlite::Error::FromSqlConversionFailure(
            7,
            rusqlite::types::Type::Integer,
            Box::new(error),
        )
    })?;
    Ok(StoredRun {
        record: RunRecord {
            v: RUN_STORE_VERSION,
            run_id: row.get(0)?,
            conversation_id: row.get(1)?,
            prompt_id: row.get(2)?,
            project_id: row.get(3)?,
            execution,
            protocol_version,
            created_at_ms,
        },
        idempotency_key: row.get(5)?,
    })
}

fn query_runs<P>(
    connection: &Connection,
    suffix: &str,
    parameters: P,
) -> Result<Vec<RunRecord>, RunStoreError>
where
    P: rusqlite::Params,
{
    let mut statement = connection
        .prepare(&format!("SELECT {RUN_COLUMNS} FROM runs {suffix}"))
        .map_err(|error| read_error(&error))?;
    statement
        .query_map(parameters, stored_run)
        .map_err(|error| read_error(&error))?
        .map(|row| listed_record(row.map_err(|error| read_error(&error))?))
        .collect()
}

fn listed_record(stored: StoredRun) -> Result<RunRecord, RunStoreError> {
    validate_stored_run(&stored)?;
    Ok(stored.record)
}

fn ensure_conversation_exists(
    connection: &Connection,
    conversation_id: &str,
) -> Result<(), RunStoreError> {
    let exists = connection
        .query_row(
            "SELECT 1 FROM conversations WHERE id = ?1",
            [conversation_id],
            |_| Ok(()),
        )
        .optional()
        .map_err(|error| read_error(&error))?
        .is_some();
    exists
        .then_some(())
        .ok_or_else(|| not_found(RunEntity::Conversation, conversation_id))
}

fn validate_list_limit(limit: usize) -> Result<(), RunStoreError> {
    if (1..=MAX_RUN_LIST_LIMIT).contains(&limit) {
        return Ok(());
    }
    Err(RunStoreError::Conflict {
        entity: RunEntity::Run,
        message: format!("Run list limit must be between 1 and {MAX_RUN_LIST_LIMIT}"),
    })
}

fn not_found(entity: RunEntity, id: &str) -> RunStoreError {
    RunStoreError::NotFound {
        entity,
        id: id.into(),
    }
}

fn read_error(error: &rusqlite::Error) -> RunStoreError {
    match error {
        rusqlite::Error::FromSqlConversionFailure(..)
        | rusqlite::Error::InvalidColumnType(..)
        | rusqlite::Error::IntegralValueOutOfRange(..) => RunStoreError::Corrupt {
            message: error.to_string(),
        },
        _ => RunStoreError::Unavailable {
            message: error.to_string(),
        },
    }
}
