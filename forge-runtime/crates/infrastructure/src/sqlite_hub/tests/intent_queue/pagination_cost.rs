use crate::runtime_domain::{IntentRunStore, LocalIntentPageRequest, PendingRunIntent};
use rusqlite::{StatementStatus, params};

use super::super::candidates_with_observer;
use super::Fixture;

const INITIAL_ROWS: usize = 128;
const NEWER_ROWS: usize = 4096;
const CURSOR_INDEX: usize = 64;

#[test]
fn deep_timestamp_pages_seek_past_newer_admissions() {
    assert_seek_cost_and_pages(false);
}

#[test]
fn deep_equal_timestamp_pages_seek_past_newer_identifiers() {
    assert_seek_cost_and_pages(true);
}

fn assert_seek_cost_and_pages(equal_timestamps: bool) {
    let fixture = Fixture::new();
    let (base_time, mut request) = deep_page_request(&fixture, equal_timestamps);
    let (before, before_steps) = measure_candidates(&fixture, &request);
    let expected_candidates: Vec<_> = (CURSOR_INDEX - request.limit - 1..CURSOR_INDEX)
        .rev()
        .map(intent_id)
        .collect();
    assert_eq!(identifiers(&before), expected_candidates);

    insert_admissions(
        &fixture,
        INITIAL_ROWS..INITIAL_ROWS + NEWER_ROWS,
        base_time,
        equal_timestamps,
    );
    let (after, after_steps) = measure_candidates(&fixture, &request);
    assert_eq!(after, before);
    eprintln!(
        "pagination VM steps (equal_timestamps={equal_timestamps}): {before_steps} -> {after_steps}"
    );
    // Allow for query-plan or B-tree depth changes, but not a fresh scan over
    // every one of the thousands of rows that sorts before this fixed cursor.
    assert!(
        after_steps <= before_steps + 2048,
        "a fixed deep page rescanned newer admissions: before={before_steps}, after={after_steps}"
    );

    assert_remaining_pages(&fixture, &mut request);
}

fn deep_page_request(fixture: &Fixture, equal_timestamps: bool) -> (u64, LocalIntentPageRequest) {
    let initial_time: i64 = fixture
        .store
        .connect()
        .unwrap()
        .query_row(
            "SELECT submitted_at_ms FROM pending_run_intents WHERE intent_id=?1",
            [&fixture.request.intent_id],
            |row| row.get(0),
        )
        .unwrap();
    let base_time = u64::try_from(initial_time).unwrap() + 1;
    insert_admissions(fixture, 0..INITIAL_ROWS, base_time, equal_timestamps);
    let mut request = fixture.page(25);
    request.before = Some(crate::runtime_domain::PendingRunIntentCursor {
        submitted_at_ms: submitted_at(base_time, CURSOR_INDEX, equal_timestamps),
        intent_id: intent_id(CURSOR_INDEX),
    });
    (base_time, request)
}

fn assert_remaining_pages(fixture: &Fixture, request: &mut LocalIntentPageRequest) {
    // Exercise the public page projection and its lookahead/cursor behavior too:
    // all remaining rows must appear once, in the same descending key order.
    let mut observed = Vec::new();
    loop {
        let page = fixture.store.list_local_intents(request).unwrap();
        assert!(!page.intents.is_empty());
        observed.extend(
            page.intents
                .iter()
                .map(|row| row.admission.intent_id.clone()),
        );
        assert!(observed.len() <= CURSOR_INDEX + 1);
        if !page.has_more {
            assert!(page.next_cursor.is_none());
            break;
        }
        assert!(page.next_cursor.is_some());
        request.before = page.next_cursor;
    }
    let mut expected: Vec<_> = (0..CURSOR_INDEX).rev().map(intent_id).collect();
    expected.push(fixture.request.intent_id.clone());
    assert_eq!(observed, expected);
}

fn measure_candidates(
    fixture: &Fixture,
    request: &LocalIntentPageRequest,
) -> (Vec<PendingRunIntent>, i32) {
    let mut connection = fixture.store.connect().unwrap();
    let transaction = connection.transaction().unwrap();
    let mut vm_steps = 0;
    let rows = candidates_with_observer(&transaction, request, |statement| {
        vm_steps = statement.get_status(StatementStatus::VmStep);
    })
    .unwrap();
    assert!(vm_steps > 0);
    transaction.commit().unwrap();
    (rows, vm_steps)
}

fn identifiers(rows: &[PendingRunIntent]) -> Vec<String> {
    rows.iter().map(|row| row.intent_id.clone()).collect()
}

fn intent_id(index: usize) -> String {
    format!("intent-page-{index:06}")
}

fn submitted_at(base_time: u64, index: usize, equal_timestamps: bool) -> u64 {
    base_time
        + if equal_timestamps {
            0
        } else {
            u64::try_from(index).unwrap()
        }
}

// Batch fixture data into the real current-schema Hub. Clone the existing valid
// admission's owner, Project, grant, profile, and Conversation relationships;
// each added row gets its own Prompt, intent, idempotency key, and source event.
fn insert_admissions(
    fixture: &Fixture,
    indices: std::ops::Range<usize>,
    base_time: u64,
    equal_timestamps: bool,
) {
    let mut connection = fixture.store.connect().unwrap();
    let transaction = connection.transaction().unwrap();
    for index in indices {
        let at = i64::try_from(submitted_at(base_time, index, equal_timestamps)).unwrap();
        insert_admission(&transaction, fixture, index, at);
    }
    transaction.commit().unwrap();
}

fn insert_admission(
    transaction: &rusqlite::Transaction<'_>,
    fixture: &Fixture,
    index: usize,
    submitted_at: i64,
) {
    let intent_id = intent_id(index);
    let prompt_id = format!("prompt-page-{index:06}");
    let event_id = format!("event-page-{index:06}");
    insert_prompt(transaction, fixture, &prompt_id, submitted_at);
    transaction
        .execute(
            "INSERT INTO pending_run_intents(
               intent_id,issuer,subject,tenant_id,conversation_id,prompt_id,project_id,
               consent_grant_id,profile_id,profile_sha256,idempotency_key,
               aggregate_version,submitted_at_ms,status)
             SELECT ?1,issuer,subject,tenant_id,conversation_id,?2,project_id,
               consent_grant_id,profile_id,profile_sha256,?1,aggregate_version,?3,status
             FROM pending_run_intents WHERE intent_id=?4",
            params![
                intent_id,
                prompt_id,
                submitted_at,
                fixture.request.intent_id
            ],
        )
        .unwrap();
    transaction
        .execute(
            "INSERT INTO pending_run_intent_events(
               event_id,intent_id,event_sequence,event_kind,issuer,subject,tenant_id,
               occurred_at_ms)
             SELECT ?1,?2,event_sequence,event_kind,issuer,subject,tenant_id,?3
             FROM pending_run_intent_events WHERE intent_id=?4",
            params![event_id, intent_id, submitted_at, fixture.request.intent_id],
        )
        .unwrap();
}

fn insert_prompt(
    transaction: &rusqlite::Transaction<'_>,
    fixture: &Fixture,
    prompt_id: &str,
    submitted_at: i64,
) {
    transaction
        .execute(
            "INSERT INTO prompts(id,conversation_id,role,content,idempotency_key,created_at_ms)
             SELECT ?1,p.conversation_id,p.role,p.content,?1,?2
             FROM prompts p JOIN pending_run_intents i ON i.prompt_id=p.id
             WHERE i.intent_id=?3",
            params![prompt_id, submitted_at, fixture.request.intent_id],
        )
        .unwrap();
}
