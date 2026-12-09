use crate::runtime_domain::{
    MAX_PROMPT_CONTENT_BYTES, MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS,
    MAX_RUN_EXECUTION_JSON_BYTES, MAX_RUN_JOURNAL_BYTES, RunEntity, RunInspection, RunStoreError,
};
use rusqlite::{OptionalExtension, Transaction, params};

use super::{corrupt, run_key, run_read, source, unavailable};

/// The caller's transaction keeps preflight and materialization on one snapshot.
pub(super) fn inspect(
    transaction: &Transaction<'_>,
    run_id: &str,
) -> Result<RunInspection, RunStoreError> {
    inspect_with_reader(transaction, run_id, || {
        run_read::inspect(transaction, run_id)
    })
}

pub(super) fn inspect_with_reader(
    transaction: &Transaction<'_>,
    run_id: &str,
    read: impl FnOnce() -> Result<RunInspection, RunStoreError>,
) -> Result<RunInspection, RunStoreError> {
    validate_record_bounds(transaction, run_id)?;
    validate_event_bounds_with_observer(transaction, run_id, |_| {})?;
    read()
}

fn validate_record_bounds(
    transaction: &Transaction<'_>,
    run_id: &str,
) -> Result<(), RunStoreError> {
    let (execution_bytes, cursor_bytes, has_lineage, prompt_bytes) = transaction
        .query_row(
            "SELECT length(CAST(r.execution_json AS BLOB)),length(CAST(r.cursor_json AS BLOB)),
                EXISTS(SELECT 1 FROM run_lineages WHERE child_run_id=?1),
                (SELECT length(CAST(p.content AS BLOB)) FROM prompts p
                 WHERE p.id=r.prompt_id AND p.conversation_id=r.conversation_id)
             FROM runs r WHERE r.id=?1",
            [run_id],
            |row| {
                Ok((
                    row.get::<_, i64>(0)?,
                    row.get::<_, i64>(1)?,
                    row.get::<_, bool>(2)?,
                    row.get::<_, Option<i64>>(3)?,
                ))
            },
        )
        .optional()
        .map_err(unavailable)?
        .ok_or_else(|| RunStoreError::NotFound {
            entity: RunEntity::Run,
            id: run_id.into(),
        })?;
    // Intent preparation creates a root Run; general inspection of a lineage
    // would otherwise materialize a parent outside this selected Run's limits.
    if has_lineage {
        return Err(corrupt("local intent Run unexpectedly has branch lineage"));
    }
    within(execution_bytes, MAX_RUN_EXECUTION_JSON_BYTES)?;
    within(cursor_bytes, MAX_RUN_CURSOR_JSON_BYTES)?;
    let prompt_bytes = prompt_bytes.ok_or_else(|| corrupt("local intent Run Prompt is missing"))?;
    within(prompt_bytes, MAX_PROMPT_CONTENT_BYTES)
}

pub(super) fn validate_event_bounds_with_observer(
    transaction: &Transaction<'_>,
    run_id: &str,
    after_query: impl FnOnce(&rusqlite::Statement<'_>),
) -> Result<(), RunStoreError> {
    let limit = i64::try_from(MAX_RUN_EVENTS + 1).map_err(unavailable)?;
    // Cap the indexed prefix before aggregation, including one sentinel row.
    let mut statement = transaction
        .prepare(
            "SELECT count(*),coalesce(sum(bytes),0),coalesce(max(bytes),0),
                coalesce(min(bytes),0) FROM (
             SELECT length(CAST(event_json AS BLOB)) AS bytes
             FROM run_events WHERE run_id=?1 LIMIT ?2)",
        )
        .map_err(unavailable)?;
    let lengths = statement
        .query_row(params![run_id, limit], |row| {
            Ok((
                row.get::<_, i64>(0)?,
                row.get::<_, i64>(1)?,
                row.get::<_, i64>(2)?,
                row.get::<_, i64>(3)?,
            ))
        })
        .map_err(unavailable);
    after_query(&statement);
    let (count, total, largest, smallest) = lengths?;
    within(count, MAX_RUN_EVENTS)?;
    within(total, MAX_RUN_JOURNAL_BYTES)?;
    within(largest, MAX_RUN_EVENT_JSON_BYTES)?;
    within(smallest, MAX_RUN_EVENT_JSON_BYTES)
}

pub(super) fn validate_run_key(
    transaction: &Transaction<'_>,
    intent_id: &str,
    expected_run_id: Option<&str>,
) -> Result<(), RunStoreError> {
    // The key is unique: this examines at most one record without decoding it.
    let unexpected: bool = transaction
        .query_row(
            "SELECT EXISTS(SELECT 1 FROM runs
             WHERE idempotency_key=?1 AND (?2 IS NULL OR id<>?2))",
            params![run_key(intent_id), expected_run_id],
            |row| row.get(0),
        )
        .map_err(unavailable)?;
    if unexpected {
        return Err(corrupt(if expected_run_id.is_some() {
            "local intent Run binding differs from its Run key"
        } else {
            "local intent Run exists without its binding"
        }));
    }
    Ok(())
}

pub(super) fn validate_source_prompt(
    transaction: &Transaction<'_>,
    source: &source::IntentSource,
) -> Result<(), RunStoreError> {
    let bytes = transaction
        .query_row(
            "SELECT length(CAST(content AS BLOB)) FROM prompts
             WHERE id=?1 AND conversation_id=?2 AND role='user'",
            params![source.prompt_id, source.conversation_id],
            |row| row.get::<_, i64>(0),
        )
        .optional()
        .map_err(unavailable)?
        .ok_or_else(|| corrupt("local intent source Prompt is missing"))?;
    within(bytes, MAX_PROMPT_CONTENT_BYTES)
}

fn within(value: i64, maximum: usize) -> Result<(), RunStoreError> {
    if usize::try_from(value).is_ok_and(|value| value > 0 && value <= maximum) {
        Ok(())
    } else {
        Err(corrupt(
            "local intent Run inspection exceeds its source bounds",
        ))
    }
}
