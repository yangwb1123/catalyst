use super::*;
use crate::runtime_domain::{
    LocalIntentCancellationDisposition, MAX_PROMPT_CONTENT_BYTES, RunOutcome, RuntimeEvent,
    RuntimeEventKind,
};

#[path = "inspection_cost.rs"]
mod inspection_cost;
#[path = "inspection_materialization.rs"]
mod inspection_materialization;
#[path = "inspection_fixture.rs"]
mod read_fixture;
use read_fixture::{Oversize, add_lineage, clone_corrupt_run, corrupt_size, prepare, state_digest};

#[test]
fn prepare_and_cancel_bound_execution_bytes_before_decoding() {
    assert_oversize_rejected(Oversize::Execution);
}

#[test]
fn prepare_and_cancel_bound_cursor_bytes_before_decoding() {
    assert_oversize_rejected(Oversize::Cursor);
}

#[test]
fn prepare_and_cancel_bound_event_bytes_before_decoding() {
    assert_oversize_rejected(Oversize::Event);
}

#[test]
fn prepare_and_cancel_bound_event_count_before_decoding() {
    assert_oversize_rejected(Oversize::EventCount);
}

#[test]
fn prepare_and_cancel_bound_aggregate_bytes_before_decoding() {
    assert_oversize_rejected(Oversize::Journal);
}

#[test]
fn prepare_and_cancel_bound_prompt_bytes_before_materialization() {
    assert_oversize_rejected(Oversize::Prompt);
}

fn assert_oversize_rejected(kind: Oversize) {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    corrupt_size(&connection, &run.run_id, kind);
    let before = state_digest(&connection);
    let error = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap_err();
    assert!(
        matches!(error, RunStoreError::Corrupt { message } if message.contains("source bounds")),
        "{kind:?} must reject before decoding"
    );
    assert_eq!(state_digest(&connection), before);
    assert_cancel_rejected(&fixture, &connection, &before);
}

fn assert_cancel_rejected(fixture: &Fixture, connection: &Connection, before: &[u8; 32]) {
    assert!(matches!(
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request)),
        Err(RunStoreError::Corrupt { .. })
    ));
    assert_eq!(&state_digest(connection), before);
}

#[test]
fn prepare_and_cancel_reject_lineage_before_inspecting_a_parent() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    add_lineage(&connection, &run.run_id);
    let before = state_digest(&connection);
    let error = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap_err();
    assert!(
        matches!(error, RunStoreError::Corrupt { message } if message.contains("branch lineage"))
    );
    assert_eq!(state_digest(&connection), before);
    assert_cancel_rejected(&fixture, &connection, &before);
}

#[test]
fn cancelled_replay_still_rejects_oversized_cursor_without_mutation() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    let connection = fixture.store.connect().unwrap();
    corrupt_size(&connection, &run.run_id, Oversize::Cursor);
    let before = state_digest(&connection);
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::Corrupt { .. })
    ));
    assert_eq!(state_digest(&connection), before);
    assert_cancel_rejected(&fixture, &connection, &before);
}

#[test]
fn unrelated_oversized_run_does_not_block_preparation_replay_or_cancellation() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    clone_corrupt_run(&connection, &run.run_id, "unrelated-key");
    let before = state_digest(&connection);
    let replay = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    assert_eq!(replay.result.disposition, BeginRunDisposition::Replayed);
    assert_eq!(replay.result.run, run);
    assert_eq!(state_digest(&connection), before);
    let receipt = fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    assert_eq!(receipt.run_id.as_deref(), Some(run.run_id.as_str()));
    let cancelled = state_digest(&connection);
    let repeated = fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    assert_eq!(
        repeated.disposition,
        LocalIntentCancellationDisposition::Replayed
    );
    assert_eq!(repeated.cancelled_at_ms, receipt.cancelled_at_ms);
    assert_eq!(state_digest(&connection), cancelled);
    assert_eq!(prepare(&fixture), run);
    assert_eq!(state_digest(&connection), cancelled);
}

#[test]
fn valid_terminal_prepare_replay_remains_read_only_and_cancellation_conflicts() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    fixture
        .store
        .append_event(&RuntimeEvent {
            v: 1,
            session_id: run.conversation_id.clone(),
            run_id: run.run_id.clone(),
            seq: 3,
            emitted_at_ms: run.created_at_ms,
            kind: RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Cancelled,
            },
        })
        .unwrap();
    let connection = fixture.store.connect().unwrap();
    let before = state_digest(&connection);
    assert_eq!(prepare(&fixture), run);
    assert!(matches!(
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request)),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn preparation_rejects_oversized_admitted_prompt_before_creating_any_run() {
    let fixture = Fixture::new();
    let connection = fixture.store.connect().unwrap();
    connection
        .execute(
            "UPDATE prompts SET content=CAST(zeroblob(?1) AS TEXT)",
            [i64::try_from(MAX_PROMPT_CONTENT_BYTES + 1).unwrap()],
        )
        .unwrap();
    let before = state_digest(&connection);
    let error = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap_err();
    assert!(
        matches!(error, RunStoreError::Corrupt { message } if message.contains("source bounds"))
    );
    assert_eq!(state_digest(&connection), before);
    assert_eq!(fixture.count("runs"), 0);
    assert_eq!(fixture.count("intent_run_bindings"), 0);
    assert_preflight_before_clock(
        &fixture,
        "local intent Run inspection exceeds its source bounds",
    );
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn orphan_run_is_rejected_without_decoding_its_oversized_execution() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    connection
        .execute("DELETE FROM intent_run_bindings", [])
        .unwrap();
    corrupt_size(&connection, &run.run_id, Oversize::Execution);
    assert_key_rejected(
        &fixture,
        &connection,
        "local intent Run exists without its binding",
    );
}

#[test]
fn redirected_run_key_is_rejected_without_decoding_the_other_run() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    connection
        .execute("UPDATE runs SET idempotency_key='moved-original-key'", [])
        .unwrap();
    clone_corrupt_run(
        &connection,
        &run.run_id,
        &run_key(&fixture.request.intent_id),
    );
    assert_key_rejected(
        &fixture,
        &connection,
        "local intent Run binding differs from its Run key",
    );
}

fn assert_key_rejected(fixture: &Fixture, connection: &Connection, expected: &str) {
    let before = state_digest(connection);
    let error = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap_err();
    assert!(matches!(error, RunStoreError::Corrupt { message } if message == expected));
    assert_eq!(state_digest(connection), before);
    assert_cancel_rejected(fixture, connection, &before);
    assert_preflight_before_clock(fixture, expected);
    assert_eq!(state_digest(connection), before);
}

fn assert_preflight_before_clock(fixture: &Fixture, expected: &str) {
    let error = prepare_with_hooks(
        &mut fixture.store.connect().unwrap(),
        &fixture.request,
        || panic!("invalid source must be rejected before reading the clock"),
        |_| panic!("invalid source must be rejected before write stages"),
    )
    .unwrap_err();
    assert!(matches!(error, RunStoreError::Corrupt { message } if message == expected));
}

#[test]
fn missing_bound_run_preserves_prepare_not_found_and_cancel_corruption() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute("DELETE FROM runs WHERE id=?1", [&run.run_id])
        .unwrap();
    let before = state_digest(&connection);
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::NotFound { entity: RunEntity::Run, id }) if id == run.run_id
    ));
    assert_eq!(state_digest(&connection), before);
    assert_cancel_rejected(&fixture, &connection, &before);
}
