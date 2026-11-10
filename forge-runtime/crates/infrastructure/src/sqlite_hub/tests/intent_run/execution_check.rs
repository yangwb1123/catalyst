use super::*;
use crate::runtime_domain::{
    Message, PROTOCOL_VERSION, RunOutcome, RunRecord, RuntimeEvent, RuntimeEventKind, ToolCall,
};

fn prepare(fixture: &Fixture) -> RunRecord {
    fixture
        .store
        .prepare_intent_run(&fixture.request)
        .unwrap()
        .result
        .run
}

fn check_at(fixture: &Fixture, run_id: &str, now: u64) -> Result<(), RunStoreError> {
    let mut connection = fixture.store.connect().unwrap();
    connection.pragma_update(None, "query_only", true).unwrap();
    let result = execution_check::check(&mut connection, &fixture.request, run_id, || Ok(now));
    assert_eq!(connection.total_changes(), 0);
    assert!(connection.is_autocommit());
    result
}

fn append(fixture: &Fixture, run: &RunRecord, seq: u64, kind: RuntimeEventKind) {
    fixture
        .store
        .append_event(&RuntimeEvent {
            v: PROTOCOL_VERSION,
            session_id: run.conversation_id.clone(),
            run_id: run.run_id.clone(),
            seq,
            emitted_at_ms: run.created_at_ms,
            kind,
        })
        .unwrap();
}

#[test]
fn execution_check_is_read_only_and_accepts_exact_live_binding() {
    let fixture = Fixture::with_subject(" account ");
    let run = prepare(&fixture);
    check_at(&fixture, &run.run_id, run.created_at_ms).unwrap();
    check_at(&fixture, &run.run_id, fixture.expiry - 1).unwrap();
    let read_only =
        SqliteHubStore::open_existing_current_live_read_only(&fixture.store.database_path).unwrap();
    read_only
        .check_intent_run_execution(&fixture.request, &run.run_id)
        .unwrap();
    for (table, expected) in [
        ("prompts", 1),
        ("runs", 1),
        ("run_events", 2),
        ("intent_run_bindings", 1),
        ("local_intent_cancellations", 0),
        ("pending_run_intent_events", 1),
    ] {
        assert_eq!(fixture.count(table), expected, "{table}");
    }
}

#[test]
fn execution_check_denies_expiry_clock_regression_and_missing_clock() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    for now in [0, run.created_at_ms - 1, fixture.expiry, u64::MAX] {
        assert!(check_at(&fixture, &run.run_id, now).is_err(), "{now}");
    }
    let result = execution_check::check(
        &mut fixture.store.connect().unwrap(),
        &fixture.request,
        &run.run_id,
        || {
            Err(crate::runtime_domain::HubStoreError::Unavailable {
                message: "clock".into(),
            })
        },
    );
    assert!(matches!(result, Err(RunStoreError::Unavailable { .. })));
    assert_eq!(fixture.count("run_events"), 2);
}

#[test]
fn execution_guard_does_not_block_revocation_and_each_check_reads_new_snapshot() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let _guard = fixture.store.try_acquire_run_execution_guard().unwrap();
    fixture
        .store
        .check_intent_run_execution(&fixture.request, &run.run_id)
        .unwrap();
    fixture
        .store
        .revoke_project_execution_consent(&fixture.request.owner, &fixture.grant_id, "revoke")
        .unwrap();
    assert!(matches!(
        fixture
            .store
            .check_intent_run_execution(&fixture.request, &run.run_id),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("run_events"), 2);
}

#[test]
fn replacement_grant_cannot_reauthorize_the_original_intent() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    fixture
        .store
        .revoke_project_execution_consent(&fixture.request.owner, &fixture.grant_id, "revoke")
        .unwrap();
    let replacement = fixture
        .store
        .grant_project_execution_consent(
            &fixture.request.owner,
            &fixture.request.project_id,
            &fixture.request.profile.profile_id,
            &fixture.request.profile.digest().unwrap(),
            fixture.expiry,
            "replacement",
        )
        .unwrap();
    assert_ne!(replacement.grant.grant_id, fixture.grant_id);
    assert!(check_at(&fixture, &run.run_id, run.created_at_ms).is_err());
}

#[test]
fn execution_check_rejects_foreign_identity_profile_and_run_selection() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let mut requests = Vec::new();
    for field in [
        "issuer",
        "subject",
        "tenant",
        "project",
        "intent",
        "profile",
        "execution",
    ] {
        let mut request = fixture.request.clone();
        match field {
            "issuer" => request.owner.issuer.push('!'),
            "subject" => request.owner.subject.push('!'),
            "tenant" => request.owner.tenant_id.push('!'),
            "project" => request.project_id.push('!'),
            "intent" => request.intent_id.push('!'),
            "profile" => request.profile.profile_id.push('!'),
            "execution" => request.profile.execution.system_prompt.push('!'),
            _ => unreachable!(),
        }
        requests.push(request);
    }
    for request in requests {
        assert!(
            fixture
                .store
                .check_intent_run_execution(&request, &run.run_id)
                .is_err()
        );
    }
    for run_id in ["foreign", "", " run", "run\n", &"x".repeat(129)] {
        assert!(
            fixture
                .store
                .check_intent_run_execution(&fixture.request, run_id)
                .is_err()
        );
    }
    assert_eq!(fixture.count("run_events"), 2);
}

#[test]
fn execution_check_requires_preparation_and_rejects_local_cancellation() {
    let fixture = Fixture::new();
    assert!(
        fixture
            .store
            .check_intent_run_execution(&fixture.request, "missing")
            .is_err()
    );
    let run = prepare(&fixture);
    fixture
        .store
        .cancel_local_intent(&selection(&fixture.request))
        .unwrap();
    assert!(check_at(&fixture, &run.run_id, fixture.expiry - 1).is_err());
    assert_eq!(fixture.count("run_events"), 3);
}

#[test]
fn execution_check_rejects_a_terminal_run_without_local_cancellation_receipt() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    append(
        &fixture,
        &run,
        3,
        RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Cancelled,
        },
    );
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
    assert!(check_at(&fixture, &run.run_id, run.created_at_ms).is_err());
}

#[test]
fn execution_check_refuses_pending_tool_but_allows_pre_dispatch_progress() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let call = ToolCall {
        id: "call-1".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path":"README.md"}),
    };
    append(&fixture, &run, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append(
        &fixture,
        &run,
        4,
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: String::new(),
                tool_calls: vec![call.clone()],
            },
        },
    );
    check_at(&fixture, &run.run_id, run.created_at_ms).unwrap();
    append(&fixture, &run, 5, RuntimeEventKind::ToolStarted { call });
    assert!(check_at(&fixture, &run.run_id, run.created_at_ms).is_err());
}

#[test]
fn execution_check_rejects_corrupt_binding_profile_seed_and_latest_event() {
    for mutation in [
        "UPDATE intent_run_bindings SET profile_sha256=zeroblob(32)",
        "UPDATE intent_run_bindings SET prepared_at_ms=0",
        "UPDATE runs SET execution_json=json_set(execution_json,'$.system_prompt','changed')",
        "UPDATE run_events SET event_json=replace(event_json,'\"v\":1','\"v\":1.0') WHERE seq=2",
        "UPDATE run_events SET event_json=json_set(event_json,'$.run_id','foreign') WHERE seq=3",
        "UPDATE run_events SET event_json=json_set(event_json,'$.seq',4) WHERE seq=3",
    ] {
        let fixture = Fixture::new();
        let run = prepare(&fixture);
        append(&fixture, &run, 3, RuntimeEventKind::TurnStarted { turn: 1 });
        fixture
            .store
            .connect()
            .unwrap()
            .execute(mutation, [])
            .unwrap();
        assert!(
            check_at(&fixture, &run.run_id, run.created_at_ms).is_err(),
            "{mutation}"
        );
    }
}

#[test]
fn execution_check_does_not_repair_or_migrate_an_old_schema_marker() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    let connection = fixture.store.connect().unwrap();
    connection.pragma_update(None, "user_version", 35).unwrap();
    assert!(
        fixture
            .store
            .check_intent_run_execution(&fixture.request, &run.run_id)
            .is_err()
    );
    let version: i64 = connection
        .pragma_query_value(None, "user_version", |row| row.get(0))
        .unwrap();
    assert_eq!(version, 35);
}

#[test]
fn execution_check_bounds_latest_event_without_using_the_queue_page_budget() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    append(&fixture, &run, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append(
        &fixture,
        &run,
        4,
        RuntimeEventKind::AssistantDelta {
            delta: "\0".repeat(200_000),
        },
    );
    check_at(&fixture, &run.run_id, run.created_at_ms).unwrap();
    fixture
        .store
        .connect()
        .unwrap()
        .execute(
            "UPDATE run_events SET event_json=json_set(event_json,'$.padding',?1) WHERE seq=4",
            ["x".repeat(crate::runtime_domain::MAX_RUN_EVENT_JSON_BYTES)],
        )
        .unwrap();
    let error = check_at(&fixture, &run.run_id, run.created_at_ms).unwrap_err();
    assert!(matches!(error, RunStoreError::Corrupt { message }
        if message == "stored Run event exceeds its durable size limit"));
}

#[test]
fn execution_check_rejects_clock_before_latest_progress() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    append(&fixture, &run, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    fixture.store.connect().unwrap().execute(
        "UPDATE run_events SET event_json=json_set(event_json,'$.emitted_at_ms',?1) WHERE seq=3",
        [i64::try_from(run.created_at_ms + 1).unwrap()],
    ).unwrap();
    assert!(check_at(&fixture, &run.run_id, run.created_at_ms).is_err());
}

#[test]
fn execution_check_does_not_recreate_a_missing_database() {
    let fixture = Fixture::new();
    let run = prepare(&fixture);
    std::fs::remove_file(&fixture.store.database_path).unwrap();
    assert!(
        fixture
            .store
            .check_intent_run_execution(&fixture.request, &run.run_id)
            .is_err()
    );
    assert!(!fixture.store.database_path.exists());
}
