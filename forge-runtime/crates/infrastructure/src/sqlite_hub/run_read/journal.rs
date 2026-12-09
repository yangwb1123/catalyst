use crate::runtime_domain::{
    MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS, MAX_RUN_JOURNAL_BYTES,
    RunEntity, RunInspection, RunJournalCursor, RunRecord, RunStoreError, RuntimeEvent,
};
use rusqlite::{Connection, OptionalExtension, Row, Statement, params};

use super::{StoredJournal, corrupt, not_found, payload, read_error};

pub(super) fn load_cursor(
    connection: &Connection,
    record: &RunRecord,
) -> Result<StoredJournal, RunStoreError> {
    connection
        .query_row(
            "SELECT cursor_json,journal_bytes FROM runs WHERE id = ?1",
            [&record.run_id],
            |row| Ok(decode_cursor(row, record)),
        )
        .optional()
        .map_err(|error| read_error(&error))?
        .ok_or_else(|| not_found(RunEntity::Run, &record.run_id))?
}

fn decode_cursor(row: &Row<'_>, record: &RunRecord) -> Result<StoredJournal, RunStoreError> {
    let bytes = payload::bytes(row, 0).map_err(|error| read_error(&error))?;
    if bytes.len() > MAX_RUN_CURSOR_JSON_BYTES {
        return Err(corrupt("stored Run cursor exceeds its byte limit"));
    }
    let json = payload::utf8(bytes, 0).map_err(|error| read_error(&error))?;
    let total_bytes: i64 = row.get(1).map_err(|error| read_error(&error))?;
    let cursor: RunJournalCursor =
        serde_json::from_str(json).map_err(|error| RunStoreError::Corrupt {
            message: format!("invalid stored Run cursor JSON: {error}"),
        })?;
    cursor
        .validate_run(record)
        .map_err(|error| corrupt(&error.message))?;
    let total_bytes = usize::try_from(total_bytes).map_err(|error| RunStoreError::Corrupt {
        message: format!("invalid stored Run journal byte count: {error}"),
    })?;
    Ok(StoredJournal {
        cursor,
        total_bytes,
    })
}

pub(in crate::sqlite_hub) struct LoadedEvents {
    pub(in crate::sqlite_hub) events: Vec<RuntimeEvent>,
    pub(in crate::sqlite_hub) total_bytes: usize,
}

pub(super) fn load_events(
    connection: &Connection,
    run_id: &str,
) -> Result<LoadedEvents, RunStoreError> {
    load_events_with_observer(connection, run_id, |_| {})
}

pub(in crate::sqlite_hub) fn load_events_with_observer(
    connection: &Connection,
    run_id: &str,
    after_query: impl FnOnce(&Statement<'_>),
) -> Result<LoadedEvents, RunStoreError> {
    let limit = i64::try_from(MAX_RUN_EVENTS + 1)
        .map_err(|error| corrupt(&format!("invalid Run event limit: {error}")))?;
    let mut statement = connection
        .prepare(
            "SELECT seq,event_json FROM run_events
             WHERE run_id=?1 ORDER BY seq LIMIT ?2",
        )
        .map_err(|error| read_error(&error))?;
    let loaded = read_events(&mut statement, run_id, limit);
    after_query(&statement);
    loaded
}

fn read_events(
    statement: &mut Statement<'_>,
    run_id: &str,
    limit: i64,
) -> Result<LoadedEvents, RunStoreError> {
    let mut rows = statement
        .query(params![run_id, limit])
        .map_err(|error| read_error(&error))?;
    let mut events = Vec::new();
    let mut total_bytes = 0usize;
    while let Some(row) = rows.next().map_err(|error| read_error(&error))? {
        // The sentinel proves excess count without borrowing or decoding it.
        if events.len() >= MAX_RUN_EVENTS {
            return Err(corrupt("stored Run event exceeds its durable limit"));
        }
        let sequence = row.get(0).map_err(|error| read_error(&error))?;
        let bytes = payload::bytes(row, 1).map_err(|error| read_error(&error))?;
        validate_event_bytes(bytes.len(), &mut total_bytes)?;
        let json = payload::utf8(bytes, 1).map_err(|error| read_error(&error))?;
        events.push(decode_event(sequence, json)?);
    }
    Ok(LoadedEvents {
        events,
        total_bytes,
    })
}

fn validate_event_bytes(bytes: usize, total_bytes: &mut usize) -> Result<(), RunStoreError> {
    if bytes > MAX_RUN_EVENT_JSON_BYTES {
        return Err(corrupt("stored Run event exceeds its durable limit"));
    }
    *total_bytes = total_bytes.saturating_add(bytes);
    if *total_bytes > MAX_RUN_JOURNAL_BYTES {
        return Err(corrupt("stored Run journal exceeds its durable byte limit"));
    }
    Ok(())
}

pub(super) fn load_event_at(
    connection: &Connection,
    run_id: &str,
    sequence: u64,
) -> Result<Option<RuntimeEvent>, RunStoreError> {
    let sequence = i64::try_from(sequence).map_err(|error| RunStoreError::Corrupt {
        message: format!("invalid Run event sequence: {error}"),
    })?;
    connection
        .query_row(
            "SELECT seq,event_json FROM run_events WHERE run_id = ?1 AND seq = ?2",
            params![run_id, sequence],
            |row| Ok(decode_single_event(row)),
        )
        .optional()
        .map_err(|error| read_error(&error))?
        .transpose()
}

fn decode_single_event(row: &Row<'_>) -> Result<RuntimeEvent, RunStoreError> {
    let sequence = row.get(0).map_err(|error| read_error(&error))?;
    let bytes = payload::bytes(row, 1).map_err(|error| read_error(&error))?;
    if bytes.len() > MAX_RUN_EVENT_JSON_BYTES {
        return Err(corrupt("stored Run event exceeds its durable limit"));
    }
    let json = payload::utf8(bytes, 1).map_err(|error| read_error(&error))?;
    decode_event(sequence, json)
}

fn decode_event(sequence: i64, json: &str) -> Result<RuntimeEvent, RunStoreError> {
    let sequence = u64::try_from(sequence).map_err(|error| RunStoreError::Corrupt {
        message: format!("invalid stored Run event sequence: {error}"),
    })?;
    let event: RuntimeEvent =
        serde_json::from_str(json).map_err(|error| RunStoreError::Corrupt {
            message: format!("invalid stored Run event JSON: {error}"),
        })?;
    if event.seq != sequence {
        return Err(corrupt(
            "Run event row sequence disagrees with its JSON envelope",
        ));
    }
    Ok(event)
}

pub(super) fn validate_cursor_snapshot(
    inspection: &RunInspection,
    stored: &StoredJournal,
    actual_bytes: usize,
) -> Result<(), RunStoreError> {
    let mut rebuilt =
        RunJournalCursor::new(&inspection.run).map_err(|error| corrupt(&error.message))?;
    for event in &inspection.events {
        rebuilt
            .append(event)
            .map_err(|error| corrupt(&error.message))?;
    }
    let stored_value = serde_json::to_value(&stored.cursor)
        .map_err(|error| corrupt(&format!("stored cursor cannot encode: {error}")))?;
    let rebuilt_value = serde_json::to_value(rebuilt)
        .map_err(|error| corrupt(&format!("rebuilt cursor cannot encode: {error}")))?;
    if stored_value != rebuilt_value || stored.total_bytes != actual_bytes {
        return Err(corrupt(
            "stored Run cursor disagrees with its event journal",
        ));
    }
    Ok(())
}
