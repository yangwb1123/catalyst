use crate::runtime_domain::{
    IntentRunStore, LocalIntentPage, MAX_RUN_EVENT_JSON_BYTES, RunStoreError,
};
use rusqlite::params;

use super::{Fixture, select};

#[path = "latest_event_fixture.rs"]
mod fixture;
use fixture::{assert_observable_read_only, ordered_requests, progressed_run};

const PAGE_BYTES: usize = 1024 * 1024;

#[test]
fn exact_durable_limit_activity_is_visible_to_show_list_and_explain_read_only() {
    let fixture = Fixture::new();
    let run_id = progressed_run(&fixture, &fixture.request, MAX_RUN_EVENT_JSON_BYTES, false);
    assert_observable_read_only(&fixture, &run_id, false);
}

#[test]
fn valid_large_terminal_is_visible_to_show_list_and_explain_read_only() {
    let fixture = Fixture::new();
    let run_id = progressed_run(&fixture, &fixture.request, PAGE_BYTES + 1, true);
    assert_observable_read_only(&fixture, &run_id, true);
}

#[test]
fn a_small_bound_run_defers_a_large_run_without_skipping_any_intent() {
    let fixture = Fixture::new();
    let requests = ordered_requests(&fixture, &["large", "older"]);
    progressed_run(&fixture, &requests[0], 1024, false);
    progressed_run(&fixture, &requests[1], MAX_RUN_EVENT_JSON_BYTES, false);
    fixture.prepare(&requests[2]);
    let mut request = fixture.page(25);
    let first = fixture.store.list_local_intents(&request).unwrap();
    assert_page_ids(&first, &[&requests[0].intent_id], true);
    request.before = first.next_cursor;
    let second = fixture.store.list_local_intents(&request).unwrap();
    assert_page_ids(&second, &[&requests[1].intent_id], true);
    request.before = second.next_cursor;
    let third = fixture.store.list_local_intents(&request).unwrap();
    assert_page_ids(&third, &[&requests[2].intent_id], false);
}

#[test]
fn unprepared_rows_before_and_after_a_large_run_do_not_stall_continuation() {
    let fixture = Fixture::new();
    let requests = ordered_requests(&fixture, &["large", "unprepared", "older"]);
    progressed_run(&fixture, &requests[1], MAX_RUN_EVENT_JSON_BYTES, false);
    fixture.prepare(&requests[3]);
    let mut request = fixture.page(25);
    let first = fixture.store.list_local_intents(&request).unwrap();
    assert_page_ids(
        &first,
        &[
            &requests[0].intent_id,
            &requests[1].intent_id,
            &requests[2].intent_id,
        ],
        true,
    );
    request.before = first.next_cursor;
    let second = fixture.store.list_local_intents(&request).unwrap();
    assert_page_ids(&second, &[&requests[3].intent_id], false);
}

#[test]
fn a_large_first_event_leaves_no_budget_to_decode_the_next_bound_payload() {
    let fixture = Fixture::new();
    let requests = ordered_requests(&fixture, &["later"]);
    progressed_run(&fixture, &requests[0], MAX_RUN_EVENT_JSON_BYTES, false);
    let later = progressed_run(&fixture, &requests[1], 1024, false);
    fixture
        .store
        .connect()
        .unwrap()
        .execute(
            "UPDATE run_events SET event_json=CAST(X'80'||zeroblob(1023) AS TEXT)
             WHERE run_id=?1 AND seq=4",
            [&later],
        )
        .unwrap();
    let first = fixture.store.list_local_intents(&fixture.page(25)).unwrap();
    assert_page_ids(&first, &[&requests[0].intent_id], true);
    let mut continuation = fixture.page(25);
    continuation.before = first.next_cursor;
    assert!(fixture.store.list_local_intents(&continuation).is_err());
}

#[test]
fn exceeding_the_durable_event_limit_is_corrupt_before_payload_decoding() {
    let fixture = Fixture::new();
    let run_id = progressed_run(&fixture, &fixture.request, MAX_RUN_EVENT_JSON_BYTES, false);
    let connection = fixture.store.connect().unwrap();
    connection
        .execute(
            "UPDATE run_events SET event_json=CAST(X'80'||zeroblob(?2) AS TEXT)
             WHERE run_id=?1 AND seq=4",
            params![run_id, i64::try_from(MAX_RUN_EVENT_JSON_BYTES).unwrap()],
        )
        .unwrap();
    for error in [
        fixture
            .store
            .observe_local_intent(&fixture.selection())
            .unwrap_err(),
        fixture
            .store
            .list_local_intents(&fixture.page(25))
            .unwrap_err(),
        fixture
            .store
            .explain_local_intent(&fixture.selection())
            .unwrap_err(),
    ] {
        assert!(matches!(error, RunStoreError::Corrupt { message }
            if message.contains("durable size limit")));
    }
}

#[test]
fn foreign_owner_and_project_cannot_observe_or_list_a_large_run() {
    let fixture = Fixture::new();
    progressed_run(&fixture, &fixture.request, MAX_RUN_EVENT_JSON_BYTES, false);
    let mut selection = fixture.selection();
    selection.owner.subject = "foreign".into();
    assert_hidden(&fixture, &selection);
    let mut page = fixture.page(25);
    page.owner = selection.owner;
    assert_page_ids(
        &fixture.store.list_local_intents(&page).unwrap(),
        &[],
        false,
    );
    selection = select(&fixture.request);
    selection.project_id = fixture.other_project();
    assert_hidden(&fixture, &selection);
    page = fixture.page(25);
    page.project_id = selection.project_id;
    assert_page_ids(
        &fixture.store.list_local_intents(&page).unwrap(),
        &[],
        false,
    );
}

fn assert_hidden(fixture: &Fixture, selection: &crate::runtime_domain::LocalIntentSelection) {
    assert!(matches!(
        fixture.store.observe_local_intent(selection),
        Err(RunStoreError::NotFound { .. })
    ));
    assert!(matches!(
        fixture.store.explain_local_intent(selection),
        Err(RunStoreError::NotFound { .. })
    ));
}

fn assert_page_ids(page: &LocalIntentPage, expected: &[&String], has_more: bool) {
    let actual: Vec<_> = page
        .intents
        .iter()
        .map(|row| &row.admission.intent_id)
        .collect();
    assert_eq!(actual, expected);
    assert_eq!(page.has_more, has_more);
    if has_more {
        assert_eq!(
            page.next_cursor.as_ref().unwrap().intent_id,
            **expected.last().unwrap()
        );
    } else {
        assert!(page.next_cursor.is_none());
    }
}
