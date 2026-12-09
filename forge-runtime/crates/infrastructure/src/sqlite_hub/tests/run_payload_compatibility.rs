use super::*;
use crate::runtime_domain::{
    BeginRunBranch, MAX_PROMPT_CONTENT_BYTES, PROTOCOL_VERSION, RUN_LINEAGE_VERSION, RunOutcome,
    RunRecord, RunRecoveryState, RuntimeEvent, RuntimeEventKind,
};
use rusqlite::{Connection, params};

#[test]
fn invalid_utf8_within_each_payload_limit_retains_unavailable_classification() {
    for (table, column) in [
        ("runs", "execution_json"),
        ("runs", "cursor_json"),
        ("run_events", "event_json"),
        ("prompts", "content"),
    ] {
        let fixture = Fixture::new();
        let connection = fixture.connection();
        corrupt_text(&connection, table, column, 8);
        let before = state_digest(&connection);
        assert!(
            matches!(
                fixture.store.inspect_run(&fixture.record.run_id),
                Err(RunStoreError::Unavailable { .. })
            ),
            "{column}"
        );
        if table == "run_events" {
            assert!(matches!(
                run_read::load_event_at(&connection, &fixture.record.run_id, 2),
                Err(RunStoreError::Unavailable { .. })
            ));
        }
        assert_eq!(state_digest(&connection), before);
    }
}

#[test]
fn non_text_payloads_retain_existing_error_categories() {
    for (table, column, unavailable) in [
        ("runs", "execution_json", false),
        ("runs", "cursor_json", false),
        ("run_events", "event_json", false),
        ("prompts", "content", true),
    ] {
        let fixture = Fixture::new();
        let connection = fixture.connection();
        connection
            .execute(
                &format!("UPDATE {table} SET {column}=CAST({column} AS BLOB)"),
                [],
            )
            .unwrap();
        let before = state_digest(&connection);
        let error = fixture
            .store
            .inspect_run(&fixture.record.run_id)
            .unwrap_err();
        assert!(
            if unavailable {
                matches!(error, RunStoreError::Unavailable { .. })
            } else {
                matches!(error, RunStoreError::Corrupt { .. })
            },
            "{column}: {error:?}"
        );
        assert_eq!(state_digest(&connection), before);
    }
}

#[test]
fn valid_execution_cursor_and_event_accept_exact_inclusive_byte_limits() {
    for (table, column, limit) in [
        ("runs", "execution_json", MAX_RUN_EXECUTION_JSON_BYTES),
        ("runs", "cursor_json", MAX_RUN_CURSOR_JSON_BYTES),
        ("run_events", "event_json", MAX_RUN_EVENT_JSON_BYTES),
    ] {
        let fixture = Fixture::new();
        let expected = fixture.store.inspect_run(&fixture.record.run_id).unwrap();
        let connection = fixture.connection();
        pad_text(&connection, table, column, limit);
        refresh_journal_bytes(&connection);
        let before = state_digest(&connection);
        assert_eq!(
            fixture.store.inspect_run(&fixture.record.run_id).unwrap(),
            expected
        );
        assert_eq!(state_digest(&connection), before);
        if table == "run_events" {
            assert_eq!(
                run_read::load_event_at(&connection, &fixture.record.run_id, 2).unwrap(),
                Some(expected.events[1].clone())
            );
        }
    }
}

fn pad_text(connection: &Connection, table: &str, column: &str, bytes: usize) {
    let predicate = if table == "run_events" {
        " WHERE seq=2"
    } else {
        ""
    };
    connection
        .execute(
            &format!(
                "UPDATE {table} SET {column}={column}||printf('%*s',
            ?1-length(CAST({column} AS BLOB)), ''){predicate}"
            ),
            [i64::try_from(bytes).unwrap()],
        )
        .unwrap();
    let actual: i64 = connection
        .query_row(
            &format!("SELECT length(CAST({column} AS BLOB)) FROM {table}{predicate}"),
            [],
            |row| row.get(0),
        )
        .unwrap();
    assert_eq!(actual, i64::try_from(bytes).unwrap());
}

fn refresh_journal_bytes(connection: &Connection) {
    connection
        .execute(
            "UPDATE runs SET journal_bytes=(SELECT sum(length(CAST(event_json AS BLOB)))
        FROM run_events WHERE run_id=runs.id)",
            [],
        )
        .unwrap();
}

#[test]
fn general_run_reader_preserves_valid_prompts_above_intent_prompt_limit() {
    let prompt = "x".repeat(MAX_PROMPT_CONTENT_BYTES + 1);
    let fixture = Fixture::with_prompt(&prompt);
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let inspection = fixture.store.inspect_run(&fixture.record.run_id).unwrap();
    assert_eq!(inspection.events.len(), 2);
    assert_eq!(
        inspection.events[0].kind,
        RuntimeEventKind::RunStarted { prompt }
    );
    assert_eq!(state_digest(&connection), before);
    finish(&fixture);
    let child = branch(&fixture);
    let child_inspection = fixture.store.inspect_run(&child.run_id).unwrap();
    assert_eq!(child_inspection.events[0].kind, inspection.events[0].kind);
    connection
        .execute("UPDATE prompts SET content=content||'changed'", [])
        .unwrap();
    let changed = state_digest(&connection);
    assert!(matches!(fixture.store.inspect_run(&fixture.record.run_id),
        Err(RunStoreError::Corrupt { message }) if message.contains("does not match")));
    assert_eq!(state_digest(&connection), changed);
}

#[test]
fn terminal_inspection_and_missing_single_event_keep_existing_results() {
    let fixture = Fixture::new();
    finish(&fixture);
    let connection = fixture.connection();
    let before = state_digest(&connection);
    let inspection = fixture.store.inspect_run(&fixture.record.run_id).unwrap();
    assert!(matches!(
        inspection.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    ));
    assert_eq!(
        run_read::load_event_at(&connection, &fixture.record.run_id, 999).unwrap(),
        None
    );
    assert_eq!(
        fixture.store.find_run_by_idempotency_key("absent").unwrap(),
        None
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn lineage_parent_payload_uses_the_same_early_size_guard() {
    let fixture = Fixture::new();
    finish(&fixture);
    let child = branch(&fixture);
    fixture.store.inspect_run(&child.run_id).unwrap();
    let connection = fixture.connection();
    connection
        .execute(
            "UPDATE runs SET execution_json=CAST(X'80'||zeroblob(?2) AS TEXT)
        WHERE id=?1",
            params![
                fixture.record.run_id,
                i64::try_from(MAX_RUN_EXECUTION_JSON_BYTES).unwrap()
            ],
        )
        .unwrap();
    let before = state_digest(&connection);
    assert_corrupt_limit(
        fixture.store.inspect_run(&child.run_id).unwrap_err(),
        "execution",
    );
    assert_corrupt_limit(
        fixture.store.find_run_lineage(&child.run_id).unwrap_err(),
        "execution",
    );
    assert_eq!(state_digest(&connection), before);
}

fn branch(fixture: &Fixture) -> RunRecord {
    fixture
        .store
        .begin_run_branch(&BeginRunBranch {
            v: RUN_LINEAGE_VERSION,
            child_run_id: "child-run".into(),
            parent_run_id: fixture.record.run_id.clone(),
            idempotency_key: "child-key".into(),
            created_at_ms: fixture.record.created_at_ms + 2,
        })
        .unwrap()
        .run
}

fn finish(fixture: &Fixture) {
    fixture
        .store
        .append_event(&RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: fixture.record.conversation_id.clone(),
            run_id: fixture.record.run_id.clone(),
            seq: 3,
            emitted_at_ms: fixture.record.created_at_ms + 1,
            kind: RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Cancelled,
            },
        })
        .unwrap();
}
