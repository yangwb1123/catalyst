use super::*;
use crate::runtime_domain::MAX_RUN_EVENTS;
use crate::sqlite_hub::intent_run::inspection::validate_event_bounds_with_observer;
use read_fixture::insert_events;
use rusqlite::StatementStatus;

#[test]
fn event_size_scan_stops_at_its_sentinel_despite_a_larger_corrupt_tail() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let mut connection = fixture.store.connect().unwrap();
    insert_events(&connection, &run.run_id, 3, MAX_RUN_EVENTS + 1, 2);
    let before = query_cost(&mut connection, &run.run_id, false);
    insert_events(
        &connection,
        &run.run_id,
        MAX_RUN_EVENTS + 2,
        MAX_RUN_EVENTS * 4,
        2,
    );
    clone_corrupt_run(&connection, &run.run_id, "unrelated-key");
    insert_events(&connection, "other-run", 1, MAX_RUN_EVENTS, 2);
    let after = query_cost(&mut connection, &run.run_id, false);
    assert_eq!(before, after);
    assert!(before.0 > 0);
    assert_eq!(before.1, 0);
    eprintln!("event bounds sentinel VM: {before:?} -> {after:?}");
}

#[test]
fn event_size_scan_ignores_other_run_journals() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let mut connection = fixture.store.connect().unwrap();
    let before = query_cost(&mut connection, &run.run_id, true);
    clone_corrupt_run(&connection, &run.run_id, "unrelated-key");
    insert_events(&connection, "other-run", 1, MAX_RUN_EVENTS, 2);
    let after = query_cost(&mut connection, &run.run_id, true);
    assert_eq!(before, after);
    assert!(before.0 > 0);
    assert_eq!(before.1, 0);
    eprintln!("selected event bounds VM: {before:?} -> {after:?}");
}

fn query_cost(connection: &mut Connection, run_id: &str, valid: bool) -> (i32, i32) {
    let transaction = connection.transaction().unwrap();
    let mut cost = None;
    let result = validate_event_bounds_with_observer(&transaction, run_id, |statement| {
        cost = Some((
            statement.get_status(StatementStatus::VmStep),
            statement.get_status(StatementStatus::FullscanStep),
        ));
    });
    if valid {
        result.unwrap();
    } else {
        assert!(matches!(result, Err(RunStoreError::Corrupt { message })
                if message.contains("source bounds")));
    }
    transaction.commit().unwrap();
    cost.unwrap()
}
