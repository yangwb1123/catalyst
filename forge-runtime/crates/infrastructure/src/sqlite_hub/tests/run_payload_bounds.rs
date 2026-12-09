use crate::runtime_domain::{
    MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EXECUTION_JSON_BYTES, RunStore,
    RunStoreError,
};

use super::{SqliteHubStore, run_read};

#[path = "run_payload_fixture.rs"]
mod fixture;
use fixture::{Fixture, corrupt_text, state_digest};

#[path = "run_payload_compatibility.rs"]
mod compatibility;

#[path = "run_payload_event_budget.rs"]
mod event_budget;

#[path = "run_write_bounds.rs"]
mod write_bounds;

#[test]
fn execution_size_precedes_utf8_decoding_for_all_record_readers() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    corrupt_text(
        &connection,
        "runs",
        "execution_json",
        MAX_RUN_EXECUTION_JSON_BYTES + 1,
    );
    let before = state_digest(&connection);
    let id = &fixture.record.run_id;
    let key = &fixture.request.run.idempotency_key;
    let errors = [
        fixture.store.inspect_run(id).err().unwrap(),
        run_read::find_run(&connection, id).err().unwrap(),
        run_read::find_run_by_key(&connection, key).err().unwrap(),
        fixture
            .store
            .find_run_by_idempotency_key(key)
            .err()
            .unwrap(),
        fixture.store.list_runs(None, 10).err().unwrap(),
        fixture
            .store
            .list_runs(Some(&fixture.record.conversation_id), 10)
            .err()
            .unwrap(),
        fixture.store.begin_run(&fixture.request.run).err().unwrap(),
    ];
    for error in errors {
        assert_corrupt_limit(error, "execution");
    }
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn cursor_size_precedes_utf8_decoding() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    corrupt_text(
        &connection,
        "runs",
        "cursor_json",
        MAX_RUN_CURSOR_JSON_BYTES + 1,
    );
    let before = state_digest(&connection);
    let errors = [
        fixture
            .store
            .inspect_run(&fixture.record.run_id)
            .err()
            .unwrap(),
        run_read::load_cursor(&connection, &fixture.record)
            .err()
            .unwrap(),
    ];
    for error in errors {
        assert_corrupt_limit(error, "cursor");
    }
    assert_eq!(state_digest(&connection), before);
}

#[test]
fn event_size_precedes_utf8_decoding_for_full_and_single_event_reads() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    corrupt_text(
        &connection,
        "run_events",
        "event_json",
        MAX_RUN_EVENT_JSON_BYTES + 1,
    );
    let before = state_digest(&connection);
    let errors = [
        fixture
            .store
            .inspect_run(&fixture.record.run_id)
            .err()
            .unwrap(),
        run_read::load_event_at(&connection, &fixture.record.run_id, 2)
            .err()
            .unwrap(),
    ];
    for error in errors {
        assert_corrupt_limit(error, "event");
    }
    assert_eq!(state_digest(&connection), before);
}

fn assert_corrupt_limit(error: RunStoreError, field: &str) {
    match error {
        RunStoreError::Corrupt { message } => {
            assert!(
                message.contains(field) && message.contains("limit"),
                "{message}"
            );
        }
        error => panic!("expected {field} limit corruption, got {error:?}"),
    }
}
