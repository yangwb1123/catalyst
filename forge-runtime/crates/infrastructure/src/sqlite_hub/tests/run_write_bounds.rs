use super::*;
use crate::runtime_domain::{
    BeginRunDisposition, BeginRunWithPrompt, PROTOCOL_VERSION, RunEntity, RunJournalCursor,
    RuntimeEvent, RuntimeEventKind,
};
use rusqlite::Connection;

#[path = "run_write_cursor_bounds.rs"]
mod cursor_bounds;

#[test]
fn execution_overflow_rejects_both_begin_apis_without_mutation() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let mut request = fresh_request(&fixture);
    request.run.execution.system_prompt = "\0".repeat(MAX_RUN_EXECUTION_JSON_BYTES / 6 + 1);
    assert!(request.run.execution.system_prompt.len() < MAX_RUN_EXECUTION_JSON_BYTES);
    for error in [
        fixture.store.begin_run(&request.run).unwrap_err(),
        fixture.store.begin_run_with_prompt(&request).unwrap_err(),
    ] {
        assert_conflict(
            &error,
            RunEntity::Run,
            "execution configuration exceeds its durable byte limit",
        );
    }
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn cursor_overflow_rolls_back_the_new_prompt_and_run() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let mut request = fresh_request(&fixture);
    request.run.run_id = format!("x{}", "\n".repeat(MAX_RUN_CURSOR_JSON_BYTES / 2));
    let mut record = fixture.record.clone();
    record.run_id.clone_from(&request.run.run_id);
    RunJournalCursor::new(&record)
        .unwrap()
        .validate_run(&record)
        .unwrap();
    assert_conflict(
        &fixture.store.begin_run_with_prompt(&request).unwrap_err(),
        RunEntity::Event,
        "Run cursor exceeds its durable byte limit",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn oversized_seed_event_rolls_back_the_complete_atomic_seed() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let mut request = fresh_request(&fixture);
    request.prompt_content = "\0".repeat(MAX_RUN_EVENT_JSON_BYTES / 6 + 1);
    assert!(request.prompt_content.len() < MAX_RUN_EVENT_JSON_BYTES);
    assert_conflict(
        &fixture.store.begin_run_with_prompt(&request).unwrap_err(),
        RunEntity::Event,
        "Run event exceeds the durable JSON byte limit",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn oversized_event_append_leaves_cursor_journal_and_all_tables_unchanged() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let event = failure_event(&fixture, "\0".repeat(MAX_RUN_EVENT_JSON_BYTES / 6 + 1));
    assert_conflict(
        &fixture.store.append_event(&event).unwrap_err(),
        RunEntity::Event,
        "Run event exceeds the durable JSON byte limit",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn exact_execution_limit_is_persisted_and_atomic_seed_replay_is_unchanged() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let mut request = fresh_request(&fixture);
    request.run.execution.system_prompt = "雪\n\"🙂".into();
    let size = serde_json::to_string(&request.run.execution).unwrap().len();
    request
        .run
        .execution
        .system_prompt
        .push_str(&"x".repeat(MAX_RUN_EXECUTION_JSON_BYTES - size));
    let canonical = serde_json::to_string(&request.run.execution).unwrap();
    assert_eq!(canonical.len(), MAX_RUN_EXECUTION_JSON_BYTES);
    let created = fixture.store.begin_run_with_prompt(&request).unwrap();
    assert_eq!(created.disposition, BeginRunDisposition::Created);
    assert_eq!(
        stored_run_json(&connection, &created.run.run_id).0,
        canonical
    );
    let before = state_digest(&connection);
    request.run.run_id = "fresh-replay-proposed-id".into();
    request.run.prompt_id = "fresh-replay-proposed-prompt".into();
    request.run.created_at_ms += 1;
    let replay = fixture.store.begin_run_with_prompt(&request).unwrap();
    assert_eq!(replay.disposition, BeginRunDisposition::Replayed);
    assert_eq!(replay.run, created.run);
    assert_eq!(replay.prompt, created.prompt);
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn exact_event_limit_preserves_canonical_bytes_and_exact_replay() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let prefix = "雪\n\"🙂";
    let size = serde_json::to_string(&failure_event(&fixture, prefix.into()))
        .unwrap()
        .len();
    let message = format!("{prefix}{}", "x".repeat(MAX_RUN_EVENT_JSON_BYTES - size));
    let event = failure_event(&fixture, message);
    let canonical = serde_json::to_string(&event).unwrap();
    assert_eq!(canonical.len(), MAX_RUN_EVENT_JSON_BYTES);
    fixture.store.append_event(&event).unwrap();
    let stored: String = connection
        .query_row(
            "SELECT event_json FROM run_events WHERE run_id=?1 AND seq=3",
            [&fixture.record.run_id],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(stored, canonical);
    let before = state_digest(&connection);
    fixture.store.append_event(&event).unwrap();
    let changed = failure_event(&fixture, "\0".repeat(MAX_RUN_EVENT_JSON_BYTES));
    assert_conflict(
        &fixture.store.append_event(&changed).unwrap_err(),
        RunEntity::Event,
        "event sequence was replayed with different content",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn exact_cursor_limit_is_accepted_on_an_unseeded_run() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let mut request = fixture.request.run.clone();
    request.idempotency_key = "cursor-boundary-key".into();
    request.run_id = "雪\n\"🙂".into();
    let mut record = fixture.record.clone();
    record.run_id.clone_from(&request.run_id);
    let cursor = RunJournalCursor::new(&record).unwrap();
    let size = serde_json::to_string(&cursor).unwrap().len();
    request
        .run_id
        .push_str(&"x".repeat(MAX_RUN_CURSOR_JSON_BYTES - size));
    let created = fixture.store.begin_run(&request).unwrap();
    let canonical = serde_json::to_string(&RunJournalCursor::new(&created.run).unwrap()).unwrap();
    assert_eq!(canonical.len(), MAX_RUN_CURSOR_JSON_BYTES);
    assert_eq!(
        stored_run_json(&connection, &created.run.run_id).1,
        canonical
    );
    let before = state_digest(&connection);
    request.run_id.push('x');
    request.idempotency_key = "cursor-overflow-key".into();
    assert_conflict(
        &fixture.store.begin_run(&request).unwrap_err(),
        RunEntity::Event,
        "Run cursor exceeds its durable byte limit",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn normal_seed_execution_cursor_events_and_byte_accounting_are_canonical() {
    let fixture = Fixture::with_prompt("Read \"雪🙂\"\nREADME.md");
    let connection = fixture.connection();
    let inspection = fixture.store.inspect_run(&fixture.record.run_id).unwrap();
    let mut cursor = RunJournalCursor::new(&fixture.record).unwrap();
    let mut bytes = 0;
    for event in &inspection.events {
        let canonical = serde_json::to_string(event).unwrap();
        let stored: String = connection
            .query_row(
                "SELECT event_json FROM run_events WHERE run_id=?1 AND seq=?2",
                rusqlite::params![event.run_id, i64::try_from(event.seq).unwrap()],
                |row| row.get(0),
            )
            .unwrap();
        assert_eq!(stored, canonical);
        bytes += canonical.len();
        cursor.append(event).unwrap();
    }
    assert_eq!(inspection.events.len(), 2);
    assert_eq!(
        stored_run_json(&connection, &fixture.record.run_id),
        (
            serde_json::to_string(&fixture.record.execution).unwrap(),
            serde_json::to_string(&cursor).unwrap(),
        )
    );
    let durable_bytes: i64 = connection
        .query_row(
            "SELECT journal_bytes FROM runs WHERE id=?1",
            [&fixture.record.run_id],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(durable_bytes, i64::try_from(bytes).unwrap());
}

fn fresh_request(fixture: &Fixture) -> BeginRunWithPrompt {
    let mut request = fixture.request.clone();
    request.run.run_id = "new-run".into();
    request.run.prompt_id = "new-prompt".into();
    request.run.idempotency_key = "new-run-key".into();
    request.prompt_idempotency_key = "new-prompt-key".into();
    request
}

fn failure_event(fixture: &Fixture, message: String) -> RuntimeEvent {
    RuntimeEvent {
        v: PROTOCOL_VERSION,
        session_id: fixture.record.conversation_id.clone(),
        run_id: fixture.record.run_id.clone(),
        seq: 3,
        emitted_at_ms: fixture.record.created_at_ms + 1,
        kind: RuntimeEventKind::RuntimeError {
            code: "test".into(),
            message,
        },
    }
}

fn stored_run_json(connection: &Connection, id: &str) -> (String, String) {
    connection
        .query_row(
            "SELECT execution_json,cursor_json FROM runs WHERE id=?1",
            [id],
            |row| Ok((row.get(0)?, row.get(1)?)),
        )
        .unwrap()
}

fn assert_conflict(error: &RunStoreError, entity: RunEntity, message: &str) {
    assert_eq!(
        error,
        &RunStoreError::Conflict {
            entity,
            message: message.into()
        }
    );
}
