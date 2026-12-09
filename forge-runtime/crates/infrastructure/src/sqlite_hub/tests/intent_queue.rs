use crate::runtime_domain::{
    IntentRunStore, LocalIntentPreparation, MAX_LOCAL_INTENT_PAGE_LIMIT, OwnedRunStatus,
    PendingRunIntentCursor, PendingRunIntentStatus, RunOutcome, RunStoreError,
};
use crate::sqlite_hub::{SqliteHubStore, rows};
use rusqlite::params;

#[path = "intent_queue/fixture.rs"]
mod fixture;
#[path = "intent_queue/latest_event_budget.rs"]
mod latest_event_budget;
#[path = "intent_queue/pagination_cost.rs"]
mod pagination_cost;
use fixture::{Fixture, select};

#[path = "intent_run/explanation.rs"]
mod explanation;

#[test]
fn queue_is_scoped_to_owner_project_and_current_conversation_ownership() {
    let fixture = Fixture::new();
    let second = fixture.add(
        "second",
        &fixture.request.owner,
        &fixture.request.project_id,
    );
    let mut foreign = fixture.request.owner.clone();
    foreign.subject = "foreign".into();
    let foreign_intent = fixture.add("foreign", &foreign, &fixture.request.project_id);
    let other_project = fixture.other_project();
    let other = fixture.add("other", &fixture.request.owner, &other_project);
    let page = fixture.store.list_local_intents(&fixture.page(25)).unwrap();
    assert_eq!(page.intents.len(), 2);
    for intent in [&foreign_intent, &other] {
        let mut selection = fixture.selection();
        selection.intent_id.clone_from(&intent.intent_id);
        assert!(matches!(
            fixture.store.observe_local_intent(&selection),
            Err(RunStoreError::NotFound { .. })
        ));
    }
    let connection = fixture.store.connect().unwrap();
    // Simulate damaged/imported ownership that bypassed the admission foreign key.
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute(
            "UPDATE conversation_owners SET subject='new-owner' WHERE conversation_id=
         (SELECT conversation_id FROM pending_run_intents WHERE intent_id=?1)",
            [&second.intent_id],
        )
        .unwrap();
    assert_eq!(
        fixture
            .store
            .list_local_intents(&fixture.page(25))
            .unwrap()
            .intents
            .len(),
        1
    );
    assert!(matches!(
        fixture.store.observe_local_intent(&select(&second)),
        Err(RunStoreError::NotFound { .. })
    ));
}

#[test]
fn equal_timestamp_pages_remain_stable_when_preparation_changes_between_pages() {
    let fixture = Fixture::new();
    let second = fixture.add(
        "second",
        &fixture.request.owner,
        &fixture.request.project_id,
    );
    let third = fixture.add("third", &fixture.request.owner, &fixture.request.project_id);
    let mut requests = [fixture.request.clone(), second, third];
    let now = rows::now_ms().unwrap();
    for request in &requests {
        fixture.set_submitted_at(request, now);
    }
    requests.sort_by(|left, right| right.intent_id.cmp(&left.intent_id));
    let mut input = fixture.page(1);
    let first = fixture.store.list_local_intents(&input).unwrap();
    assert_eq!(first.intents[0].admission.intent_id, requests[0].intent_id);
    assert!(first.has_more);
    fixture
        .store
        .cancel_local_intent(&select(&requests[0]))
        .unwrap();
    fixture.prepare(&requests[1]);
    input.before = first.next_cursor;
    let second_page = fixture.store.list_local_intents(&input).unwrap();
    assert_eq!(
        second_page.intents[0].admission.intent_id,
        requests[1].intent_id
    );
    assert_eq!(
        second_page.intents[0].preparation,
        LocalIntentPreparation::Prepared
    );
    input.before = second_page.next_cursor;
    let third_page = fixture.store.list_local_intents(&input).unwrap();
    assert_eq!(
        third_page.intents[0].admission.intent_id,
        requests[2].intent_id
    );
    assert!(!third_page.has_more);
    assert!(third_page.next_cursor.is_none());
}

#[test]
fn empty_and_invalid_pages_have_bounded_cursor_contracts() {
    let fixture = Fixture::new();
    let mut request = fixture.page(1);
    request.owner.subject = "no-owned-intents".into();
    let empty = fixture.store.list_local_intents(&request).unwrap();
    assert!(empty.intents.is_empty());
    assert!(!empty.has_more);
    assert!(empty.next_cursor.is_none());
    for limit in [0, MAX_LOCAL_INTENT_PAGE_LIMIT + 1, usize::MAX] {
        request = fixture.page(limit);
        assert!(fixture.store.list_local_intents(&request).is_err());
    }
    for cursor in [
        PendingRunIntentCursor {
            submitted_at_ms: u64::MAX,
            intent_id: "x".into(),
        },
        PendingRunIntentCursor {
            submitted_at_ms: 0,
            intent_id: " x".into(),
        },
        PendingRunIntentCursor {
            submitted_at_ms: 0,
            intent_id: "x\n".into(),
        },
    ] {
        request = fixture.page(1);
        request.before = Some(cursor);
        assert!(fixture.store.list_local_intents(&request).is_err());
    }
    request = fixture.page(1);
    request.before = Some(PendingRunIntentCursor {
        submitted_at_ms: 0,
        intent_id: "a".into(),
    });
    assert!(
        fixture
            .store
            .list_local_intents(&request)
            .unwrap()
            .intents
            .is_empty()
    );
}

#[test]
fn observations_project_cancellation_and_never_include_private_payloads() {
    let fixture = Fixture::new();
    let observation = fixture
        .store
        .observe_local_intent(&fixture.selection())
        .unwrap();
    assert_eq!(observation.preparation, LocalIntentPreparation::Unprepared);
    assert!(observation.run.is_none());
    let run_id = fixture.prepare(&fixture.request);
    let prepared = fixture
        .store
        .observe_local_intent(&fixture.selection())
        .unwrap();
    assert_eq!(prepared.preparation, LocalIntentPreparation::Prepared);
    assert_eq!(
        prepared.run.as_ref().unwrap().status,
        OwnedRunStatus::Nonterminal
    );
    fixture
        .store
        .cancel_local_intent(&fixture.selection())
        .unwrap();
    let cancelled = fixture
        .store
        .observe_local_intent(&fixture.selection())
        .unwrap();
    assert_eq!(cancelled.preparation, LocalIntentPreparation::Cancelled);
    assert_eq!(cancelled.run.as_ref().unwrap().run_id, run_id);
    assert_eq!(
        cancelled.run.as_ref().unwrap().status,
        OwnedRunStatus::Cancelled
    );
    assert_eq!(cancelled.admission.status, PendingRunIntentStatus::Pending);
    assert_eq!(cancelled.admission.latest_sequence, 1);
    assert!(cancelled.cancelled_at_ms.is_some());
    let page = fixture.store.list_local_intents(&fixture.page(25)).unwrap();
    let encoded = serde_json::to_string(&page).unwrap();
    assert_no_private_payloads(&encoded);
}

fn assert_no_private_payloads(encoded: &str) {
    for secret in [
        "private admitted prompt",
        "private-owner-subject",
        "private-tenant",
        "private-issuer",
        "private title",
        "private-file.txt",
        "private system prompt",
        "execution_json",
        "idempotency_key",
        "profile_sha256",
    ] {
        assert!(!encoded.contains(secret), "leaked {secret}");
    }
}

#[test]
fn unprepared_cancellation_and_live_read_only_observations_are_supported() {
    let fixture = Fixture::new();
    fixture
        .store
        .cancel_local_intent(&fixture.selection())
        .unwrap();
    let store =
        SqliteHubStore::open_existing_current_live_read_only(&fixture.store.database_path).unwrap();
    let observation = store.observe_local_intent(&fixture.selection()).unwrap();
    assert_eq!(observation.preparation, LocalIntentPreparation::Cancelled);
    assert!(observation.run.is_none());
    assert!(observation.prepared_at_ms.is_none());
    assert_eq!(
        store.list_local_intents(&fixture.page(25)).unwrap().intents,
        vec![observation]
    );
}

#[test]
fn terminal_run_details_are_reduced_to_an_outcome_label() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    fixture.finish(
        &run_id,
        RunOutcome::Failed {
            code: "private-error-code".into(),
            message: "private failure body".into(),
        },
    );
    let observation = fixture
        .store
        .observe_local_intent(&fixture.selection())
        .unwrap();
    assert_eq!(
        observation.run.as_ref().unwrap().status,
        OwnedRunStatus::Failed
    );
    let encoded = serde_json::to_string(&observation).unwrap();
    assert!(!encoded.contains("private-error"));
    assert!(!encoded.contains("private failure"));
}

#[test]
fn bound_run_execution_and_seed_tampering_fail_closed() {
    for mutation in [
        "UPDATE runs SET execution_json=json_set(execution_json,'$.system_prompt','private tamper')",
        "UPDATE runs SET execution_json=json_set(execution_json,'$.unknown','private tamper')",
        "UPDATE runs SET idempotency_key='foreign-run-key'",
        "UPDATE intent_run_bindings SET prepared_at_ms=prepared_at_ms+1",
        "UPDATE run_events SET event_json=json_set(event_json,'$.message.text','private tamper') WHERE seq=2",
        "DELETE FROM run_events WHERE seq=1",
    ] {
        let fixture = Fixture::new();
        fixture.prepare(&fixture.request);
        fixture
            .store
            .connect()
            .unwrap()
            .execute_batch(mutation)
            .unwrap();
        assert!(
            fixture
                .store
                .observe_local_intent(&fixture.selection())
                .is_err(),
            "accepted {mutation}"
        );
        assert!(
            fixture.store.list_local_intents(&fixture.page(25)).is_err(),
            "listed {mutation}"
        );
    }
}

#[test]
fn oversized_seed_is_rejected_before_materializing_payloads() {
    let fixture = Fixture::new();
    fixture.prepare(&fixture.request);
    fixture
        .store
        .connect()
        .unwrap()
        .execute(
            "UPDATE run_events SET event_json=json_set(event_json,'$.padding',?1) WHERE seq=1",
            ["x".repeat(crate::runtime_domain::MAX_RUN_EVENT_JSON_BYTES)],
        )
        .unwrap();
    let error = fixture
        .store
        .observe_local_intent(&fixture.selection())
        .unwrap_err();
    assert!(matches!(error, RunStoreError::Corrupt { message }
        if message == "local intent Run seed exceeds its source byte limit"));
    assert!(fixture.store.list_local_intents(&fixture.page(25)).is_err());
}

#[test]
fn seed_json_must_decode_as_the_exact_runtime_event_types() {
    for mutation in [
        r#"UPDATE run_events SET event_json=replace(event_json,'"v":1','"v":1.0') WHERE seq=1"#,
        r#"UPDATE run_events SET event_json='{"v":1,' || substr(event_json,2) WHERE seq=2"#,
    ] {
        let fixture = Fixture::new();
        fixture.prepare(&fixture.request);
        fixture
            .store
            .connect()
            .unwrap()
            .execute_batch(mutation)
            .unwrap();
        let error = fixture
            .store
            .observe_local_intent(&fixture.selection())
            .unwrap_err();
        assert!(matches!(error, RunStoreError::Corrupt { message }
            if message == "local intent Run seed envelope is invalid"));
        assert!(fixture.store.list_local_intents(&fixture.page(25)).is_err());
    }
}

#[test]
fn cancellation_receipt_tampering_is_never_observed_as_valid_state() {
    for mutation in [
        "UPDATE local_intent_cancellations SET cancelled_at_ms=cancelled_at_ms+1",
        "UPDATE local_intent_cancellations SET run_id=NULL",
        "UPDATE local_intent_cancellations SET subject='foreign-subject'",
        "UPDATE run_events SET event_json=json_set(event_json,'$.outcome.status','completed') WHERE seq=3",
    ] {
        let fixture = Fixture::new();
        fixture.prepare(&fixture.request);
        fixture
            .store
            .cancel_local_intent(&fixture.selection())
            .unwrap();
        let connection = fixture.store.connect().unwrap();
        connection.execute_batch("PRAGMA foreign_keys=OFF").unwrap();
        connection.execute_batch(mutation).unwrap();
        assert!(
            fixture
                .store
                .observe_local_intent(&fixture.selection())
                .is_err(),
            "accepted {mutation}"
        );
    }
}

#[test]
fn run_source_budget_trims_pages_without_losing_the_next_item() {
    let fixture = Fixture::new();
    let second = fixture.add(
        "second",
        &fixture.request.owner,
        &fixture.request.project_id,
    );
    for request in [&fixture.request, &second] {
        let run_id = fixture.prepare(request);
        fixture.finish(
            &run_id,
            RunOutcome::Failed {
                code: "large".into(),
                message: "x".repeat(600_000),
            },
        );
    }
    let mut input = fixture.page(25);
    let first = fixture.store.list_local_intents(&input).unwrap();
    assert_eq!(first.intents.len(), 1);
    assert!(first.has_more);
    input.before = first.next_cursor;
    let second = fixture.store.list_local_intents(&input).unwrap();
    assert_eq!(second.intents.len(), 1);
    assert!(!second.has_more);
    assert_ne!(
        first.intents[0].admission.intent_id,
        second.intents[0].admission.intent_id
    );
}

#[test]
fn source_and_conversation_scope_tampering_never_discloses_an_intent() {
    let fixture = Fixture::new();
    fixture.store.connect().unwrap().execute(
        "UPDATE pending_run_intent_events SET occurred_at_ms=occurred_at_ms+1 WHERE intent_id=?1",
        [&fixture.request.intent_id],
    ).unwrap();
    assert!(
        fixture
            .store
            .observe_local_intent(&fixture.selection())
            .is_err()
    );
    let fixture = Fixture::new();
    let other = fixture.other_project();
    fixture
        .store
        .connect()
        .unwrap()
        .execute(
            "UPDATE conversations SET scope_id=?2 WHERE id=
         (SELECT conversation_id FROM pending_run_intents WHERE intent_id=?1)",
            params![fixture.request.intent_id, other],
        )
        .unwrap();
    assert!(matches!(
        fixture.store.observe_local_intent(&fixture.selection()),
        Err(RunStoreError::NotFound { .. })
    ));
    assert!(
        fixture
            .store
            .list_local_intents(&fixture.page(25))
            .unwrap()
            .intents
            .is_empty()
    );
}
