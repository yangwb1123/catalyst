use super::*;
use crate::runtime_domain::{MAX_RUN_EVENTS, MAX_RUN_JOURNAL_BYTES};
use rusqlite::{Connection, StatementStatus, params};

#[test]
fn event_count_rejects_the_sentinel_before_utf8_and_caps_query_work() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let id = &fixture.record.run_id;
    insert_events(&connection, id, 3, MAX_RUN_EVENTS, 0);
    // These individually valid envelopes exercise the reader limit, not a valid
    // replay grammar: full journal integrity validation is a later boundary.
    let exact = run_read::load_events_with_observer(&connection, id, |_| {}).unwrap();
    assert_eq!(exact.events.len(), MAX_RUN_EVENTS);
    insert_events(&connection, id, MAX_RUN_EVENTS + 1, MAX_RUN_EVENTS + 1, 0);
    connection
        .execute(
            "UPDATE run_events SET event_json=CAST(X'80' AS TEXT)
        WHERE run_id=?1 AND seq=?2",
            params![id, i64::try_from(MAX_RUN_EVENTS + 1).unwrap()],
        )
        .unwrap();
    let state = state_digest(&connection);
    assert_corrupt_limit(fixture.store.inspect_run(id).unwrap_err(), "event");
    assert_eq!(state_digest(&connection), state);
    let before = query_cost(&connection, id, false);
    insert_events(&connection, id, MAX_RUN_EVENTS + 2, MAX_RUN_EVENTS * 4, 0);
    let after = query_cost(&connection, id, false);
    assert_eq!(before, after);
    assert_eq!(before.1, 0);
    assert!(before.0 > 0);
    eprintln!("bounded Run journal sentinel VM: {before:?} -> {after:?}");
}

#[test]
fn aggregate_byte_limit_precedes_utf8_and_accepts_exact_total() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let id = &fixture.record.run_id;
    insert_events(&connection, id, 3, 33, MAX_RUN_EVENT_JSON_BYTES);
    let bytes: i64 = connection
        .query_row(
            "SELECT sum(length(CAST(event_json AS BLOB))) FROM run_events WHERE run_id=?1",
            [id],
            |row| row.get(0),
        )
        .unwrap();
    let remaining = MAX_RUN_JOURNAL_BYTES - usize::try_from(bytes).unwrap();
    assert!(remaining < MAX_RUN_EVENT_JSON_BYTES);
    insert_events(&connection, id, 34, 34, remaining);
    let exact = run_read::load_events_with_observer(&connection, id, |_| {}).unwrap();
    assert_eq!(exact.events.len(), 34);
    assert_eq!(exact.total_bytes, MAX_RUN_JOURNAL_BYTES);
    connection
        .execute(
            "UPDATE run_events SET event_json=CAST(X'80'||zeroblob(?2) AS TEXT)
        WHERE run_id=?1 AND seq=34",
            params![id, i64::try_from(remaining).unwrap()],
        )
        .unwrap();
    let state = state_digest(&connection);
    assert_corrupt_limit(fixture.store.inspect_run(id).unwrap_err(), "journal");
    assert_eq!(state_digest(&connection), state);
}

#[test]
fn selected_journal_query_does_not_scan_an_unrelated_run() {
    let fixture = Fixture::new();
    let connection = fixture.connection();
    let id = &fixture.record.run_id;
    let before = query_cost(&connection, id, true);
    connection
        .execute(
            "INSERT INTO runs(id,conversation_id,prompt_id,project_id,
        execution_json,cursor_json,journal_bytes,idempotency_key,protocol_version,created_at_ms)
        SELECT 'other-run',conversation_id,prompt_id,project_id,execution_json,cursor_json,
        journal_bytes,'other-key',protocol_version,created_at_ms FROM runs WHERE id=?1",
            [id],
        )
        .unwrap();
    connection
        .execute(
            "INSERT INTO run_events(run_id,seq,event_json)
        SELECT 'other-run',seq,json_set(event_json,'$.run_id','other-run')
        FROM run_events WHERE run_id=?1",
            [id],
        )
        .unwrap();
    insert_events(&connection, "other-run", 3, MAX_RUN_EVENTS * 4, 0);
    let after = query_cost(&connection, id, true);
    assert_eq!(before, after);
    assert_eq!(before.1, 0);
    assert!(before.0 > 0);
    eprintln!("selected Run journal VM: {before:?} -> {after:?}");
}

fn insert_events(connection: &Connection, id: &str, first: usize, last: usize, bytes: usize) {
    connection
        .execute(
            "WITH RECURSIVE numbers(n) AS (
        SELECT ?2 UNION ALL SELECT n+1 FROM numbers WHERE n<?3), encoded(n,event) AS (
        SELECT n,json_set((SELECT event_json FROM run_events WHERE run_id=?1 AND seq=2),'$.seq',n)
        FROM numbers)
        INSERT INTO run_events(run_id,seq,event_json)
        SELECT ?1,n,event||printf('%*s',max(0,?4-length(CAST(event AS BLOB))),'') FROM encoded",
            params![
                id,
                i64::try_from(first).unwrap(),
                i64::try_from(last).unwrap(),
                i64::try_from(bytes).unwrap()
            ],
        )
        .unwrap();
}

fn query_cost(connection: &Connection, run_id: &str, valid: bool) -> (i32, i32) {
    let mut cost = None;
    let result = run_read::load_events_with_observer(connection, run_id, |statement| {
        cost = Some((
            statement.get_status(StatementStatus::VmStep),
            statement.get_status(StatementStatus::FullscanStep),
        ));
    });
    if valid {
        assert_eq!(result.unwrap().events.len(), 2);
    } else {
        assert_corrupt_limit(result.err().unwrap(), "event");
    }
    cost.unwrap()
}
