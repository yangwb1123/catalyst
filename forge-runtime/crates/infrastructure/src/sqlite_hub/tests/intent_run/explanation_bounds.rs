use super::*;
use crate::runtime_domain::{MAX_RUN_CURSOR_JSON_BYTES, MAX_RUN_EVENT_JSON_BYTES, MAX_RUN_EVENTS};

#[test]
fn oversized_cursor_and_middle_event_are_rejected_before_json_decoding() {
    for cursor in [true, false] {
        let fixture = Fixture::new();
        let run_id = fixture.prepare(&fixture.request);
        fixture.finish(
            &run_id,
            RunOutcome::Completed {
                answer: "answer".into(),
            },
        );
        let connection = fixture.store.connect().unwrap();
        connection
            .pragma_update(None, "ignore_check_constraints", true)
            .unwrap();
        let (sql, size) = if cursor {
            (
                "UPDATE runs SET cursor_json=CAST(zeroblob(?1) AS TEXT)",
                MAX_RUN_CURSOR_JSON_BYTES + 1,
            )
        } else {
            (
                "UPDATE run_events SET event_json=CAST(zeroblob(?1) AS TEXT) WHERE seq=3",
                MAX_RUN_EVENT_JSON_BYTES + 1,
            )
        };
        connection
            .execute(sql, [i64::try_from(size).unwrap()])
            .unwrap();
        assert!(
            fixture
                .store
                .observe_local_intent(&fixture.selection())
                .is_ok()
        );
        assert_bounds_error(&fixture);
    }
}

fn assert_bounds_error(fixture: &Fixture) {
    let error = fixture
        .store
        .explain_local_intent(&fixture.selection())
        .unwrap_err();
    assert!(
        matches!(error, RunStoreError::Corrupt { message } if message.contains("source bounds"))
    );
}

#[test]
fn excessive_event_count_is_capped_before_full_replay() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    let connection = fixture.store.connect().unwrap();
    connection.execute("WITH RECURSIVE numbers(n) AS (
        SELECT 3 UNION ALL SELECT n+1 FROM numbers WHERE n<?2)
        INSERT INTO run_events(run_id,seq,event_json)
        SELECT ?1,n,(SELECT json_set(event_json,'$.seq',n) FROM run_events WHERE run_id=?1 AND seq=2)
        FROM numbers", params![run_id, i64::try_from(MAX_RUN_EVENTS + 1).unwrap()]).unwrap();
    assert!(
        fixture
            .store
            .observe_local_intent(&fixture.selection())
            .is_ok()
    );
    assert_bounds_error(&fixture);
}

#[test]
fn aggregate_journal_bytes_are_bounded_even_when_each_event_is_small_enough() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    fixture.finish(
        &run_id,
        RunOutcome::Completed {
            answer: "answer".into(),
        },
    );
    let connection = fixture.store.connect().unwrap();
    connection
        .pragma_update(None, "ignore_check_constraints", true)
        .unwrap();
    connection
        .execute(
            "WITH RECURSIVE numbers(n) AS (
        SELECT 6 UNION ALL SELECT n+1 FROM numbers WHERE n<39)
        INSERT INTO run_events(run_id,seq,event_json)
        SELECT ?1,n,CAST(zeroblob(?2) AS TEXT) FROM numbers",
            params![run_id, i64::try_from(MAX_RUN_EVENT_JSON_BYTES).unwrap()],
        )
        .unwrap();
    connection
        .execute(
            "INSERT INTO run_events(run_id,seq,event_json)
        SELECT run_id,40,json_set(event_json,'$.seq',40) FROM run_events WHERE run_id=?1 AND seq=5",
            [&run_id],
        )
        .unwrap();
    assert!(
        fixture
            .store
            .observe_local_intent(&fixture.selection())
            .is_ok()
    );
    assert_bounds_error(&fixture);
}
