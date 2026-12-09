use super::*;
use crate::runtime_domain::{
    MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS,
    MAX_RUN_EXECUTION_JSON_BYTES,
};
use crate::sqlite_hub::{intent_run::inspection::inspect_with_reader, run_read};
use read_fixture::insert_events;
use rusqlite::TransactionBehavior;

const READER_REACHED: &str = "test materialization reader reached";

#[test]
fn invalid_source_limits_never_invoke_the_full_run_reader() {
    for kind in [
        Oversize::Execution,
        Oversize::Cursor,
        Oversize::Event,
        Oversize::EventCount,
        Oversize::Journal,
        Oversize::Prompt,
    ] {
        let fixture = Fixture::new();
        let run = prepare(&fixture);
        let mut connection = fixture.store.connect().unwrap();
        corrupt_size(&connection, &run.run_id, kind);
        let transaction = connection.transaction().unwrap();
        let result = inspect_with_reader(&transaction, &run.run_id, || {
            panic!("{kind:?} must be rejected before materialization")
        });
        assert!(matches!(result, Err(RunStoreError::Corrupt { .. })));
    }
}

#[test]
fn unexpected_lineage_never_invokes_the_full_run_reader() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let mut connection = fixture.store.connect().unwrap();
    add_lineage(&connection, &run.run_id);
    let transaction = connection.transaction().unwrap();
    let result = inspect_with_reader(&transaction, &run.run_id, || {
        panic!("intent lineage must be rejected without reading its parent")
    });
    assert!(matches!(result, Err(RunStoreError::Corrupt { message })
            if message.contains("branch lineage")));
}

#[test]
fn source_limits_are_inclusive_at_each_exact_boundary() {
    for kind in [
        Oversize::Execution,
        Oversize::Cursor,
        Oversize::Event,
        Oversize::EventCount,
        Oversize::Journal,
        Oversize::Prompt,
    ] {
        let fixture = Fixture::new();
        let run = prepare(&fixture);
        let mut connection = fixture.store.connect().unwrap();
        // Deliberately non-JSON bytes exercise only preflight inclusivity;
        // reaching this sentinel does not claim that the Run is valid.
        set_exact_limit(&connection, &run.run_id, kind);
        let transaction = connection.transaction().unwrap();
        let result = inspect_with_reader(&transaction, &run.run_id, || {
            Err(unavailable(READER_REACHED))
        });
        assert!(
            matches!(result, Err(RunStoreError::Unavailable { message }) if message == READER_REACHED),
            "{kind:?} exact limit must reach the reader"
        );
    }
}

fn set_exact_limit(connection: &Connection, run_id: &str, kind: Oversize) {
    let (sql, bytes) = match kind {
        Oversize::Execution => (
            "UPDATE runs SET execution_json=CAST(zeroblob(?2) AS TEXT) WHERE id=?1",
            MAX_RUN_EXECUTION_JSON_BYTES,
        ),
        Oversize::Cursor => (
            "UPDATE runs SET cursor_json=CAST(zeroblob(?2) AS TEXT) WHERE id=?1",
            MAX_RUN_CURSOR_JSON_BYTES,
        ),
        Oversize::Event => (
            "UPDATE run_events SET event_json=CAST(zeroblob(?2) AS TEXT) WHERE run_id=?1 AND seq=2",
            MAX_RUN_EVENT_JSON_BYTES,
        ),
        Oversize::Prompt => (
            "UPDATE prompts SET content=CAST(zeroblob(?2) AS TEXT)
             WHERE id=(SELECT prompt_id FROM runs WHERE id=?1)",
            MAX_PROMPT_CONTENT_BYTES,
        ),
        Oversize::EventCount => {
            insert_events(connection, run_id, 3, MAX_RUN_EVENTS, 2);
            return;
        }
        Oversize::Journal => {
            connection.execute("DELETE FROM run_events", []).unwrap();
            insert_events(connection, run_id, 1, 32, MAX_RUN_EVENT_JSON_BYTES);
            return;
        }
    };
    connection
        .execute(sql, params![run_id, i64::try_from(bytes).unwrap()])
        .unwrap();
}

#[test]
fn preflight_and_full_materialization_share_the_same_read_snapshot() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let mut connection = fixture.store.connect().unwrap();
    let transaction = connection
        .transaction_with_behavior(TransactionBehavior::Deferred)
        .unwrap();
    let observed = inspect_with_reader(&transaction, &run.run_id, || {
        corrupt_size(
            &fixture.store.connect().unwrap(),
            &run.run_id,
            Oversize::Cursor,
        );
        run_read::inspect(&transaction, &run.run_id)
    })
    .unwrap();
    assert_eq!(observed.run, run);
    assert_eq!(observed.events.len(), 2);
    transaction.commit().unwrap();
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::Corrupt { message }) if message.contains("source bounds")
    ));
}
