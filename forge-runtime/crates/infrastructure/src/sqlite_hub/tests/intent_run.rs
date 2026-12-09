use super::*;
use crate::runtime_domain::{BeginRunDisposition, HubStore, RunStore};

#[path = "intent_run/fixture.rs"]
mod fixture;
use fixture::Fixture;

#[path = "intent_run/cancel.rs"]
mod cancellation;

#[path = "intent_run/execution_check.rs"]
mod execution_checks;

#[path = "intent_run/inspection_bounds.rs"]
mod inspection_bounds;

#[test]
fn prepare_binds_existing_prompt_and_replays_without_execution_or_live_consent() {
    let fixture = Fixture::new();
    let first = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .expect("prepare");
    assert_eq!(first.result.disposition, BeginRunDisposition::Created);
    assert_eq!(fixture.count("prompts"), 1);
    assert_eq!(fixture.count("runs"), 1);
    assert_eq!(fixture.count("intent_run_bindings"), 1);
    assert_eq!(fixture.count("run_events"), 2);
    fixture
        .store
        .revoke_project_execution_consent(&fixture.request.owner, &fixture.grant_id, "revoke")
        .expect("revoke after prepare");
    let replay = prepare_with_hooks(
        &mut fixture.store.connect().expect("connection"),
        &fixture.request,
        || panic!("replay must not consult the clock"),
        |_| Ok(()),
    )
    .expect("replay");
    assert_eq!(replay.result.disposition, BeginRunDisposition::Replayed);
    assert_eq!(first.result.run, replay.result.run);
    assert_eq!(fixture.count("run_events"), 2);
    fixture
        .store
        .inspect_run(&first.result.run.run_id)
        .expect("valid seed");
}

#[test]
fn prepare_rejects_foreign_project_and_profile_drift_before_any_writes() {
    let fixture = Fixture::new();
    let mut changed = fixture.request.clone();
    changed.owner.subject = "foreign".into();
    assert!(matches!(
        fixture.store.prepare_intent_run(&changed),
        Err(RunStoreError::NotFound { .. })
    ));
    changed = fixture.request.clone();
    changed.project_id = "different".into();
    assert!(matches!(
        fixture.store.prepare_intent_run(&changed),
        Err(RunStoreError::Conflict { .. })
    ));
    changed = fixture.request.clone();
    changed.profile.execution.system_prompt.push('!');
    assert!(matches!(
        fixture.store.prepare_intent_run(&changed),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("runs"), 0);
}

#[test]
fn prepare_requires_unexpired_unrevoked_source_grant_and_nonregressing_clock() {
    let fixture = Fixture::new();
    for now in [0, fixture.expiry, u64::MAX] {
        let result = prepare_with_hooks(
            &mut fixture.store.connect().expect("connection"),
            &fixture.request,
            || Ok(now),
            |_| Ok(()),
        );
        assert!(matches!(
            result,
            Err(RunStoreError::Conflict { .. } | RunStoreError::Unavailable { .. })
        ));
    }
    fixture
        .store
        .revoke_project_execution_consent(&fixture.request.owner, &fixture.grant_id, "revoke")
        .expect("revoke");
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("runs"), 0);
}

#[test]
fn every_prepare_stage_failure_rolls_back_the_run_binding_and_seed() {
    let fixture = Fixture::new();
    for failed in [PrepareStage::Run, PrepareStage::Binding, PrepareStage::Seed] {
        let result = prepare_with_hooks(
            &mut fixture.store.connect().expect("connection"),
            &fixture.request,
            rows::now_ms,
            |stage| {
                if stage == failed {
                    Err(unavailable("injected failure"))
                } else {
                    Ok(())
                }
            },
        );
        assert!(result.is_err());
        for table in ["runs", "run_events", "intent_run_bindings"] {
            assert_eq!(fixture.count(table), 0, "rollback {failed:?}: {table}");
        }
        assert_eq!(fixture.count("prompts"), 1);
    }
}

#[test]
fn concurrent_prepare_has_one_run_and_one_created_receipt() {
    let fixture = Fixture::new();
    let barrier = std::sync::Arc::new(std::sync::Barrier::new(2));
    let handles: Vec<_> = (0..2)
        .map(|_| {
            let store = fixture.store.clone();
            let request = fixture.request.clone();
            let barrier = barrier.clone();
            std::thread::spawn(move || {
                barrier.wait();
                store.prepare_intent_run(&request)
            })
        })
        .collect();
    let results: Vec<_> = handles
        .into_iter()
        .map(|handle| handle.join().expect("thread").expect("prepare"))
        .collect();
    assert_eq!(results[0].result.run, results[1].result.run);
    assert_eq!(
        results
            .iter()
            .filter(|result| result.result.disposition == BeginRunDisposition::Created)
            .count(),
        1
    );
    assert_eq!(fixture.count("runs"), 1);
    assert_eq!(fixture.count("run_events"), 2);
}

#[test]
fn replay_rejects_tampered_binding_fields() {
    for mutation in [
        "issuer='https://foreign.example'",
        "subject='foreign'",
        "tenant_id='foreign'",
        "project_id='foreign'",
        "profile_id='foreign'",
        "profile_sha256=zeroblob(32)",
        "prepared_at_ms=0",
    ] {
        let fixture = Fixture::new();
        fixture
            .store
            .prepare_intent_run(&fixture.request)
            .expect("prepare");
        let connection = fixture.store.connect().expect("connection");
        connection
            .pragma_update(None, "foreign_keys", false)
            .unwrap();
        connection
            .execute(&format!("UPDATE intent_run_bindings SET {mutation}"), [])
            .unwrap();
        assert!(
            matches!(
                fixture.store.prepare_intent_run(&fixture.request),
                Err(RunStoreError::Corrupt { .. })
            ),
            "mutation: {mutation}"
        );
    }
}

#[test]
fn direct_store_call_rejects_invalid_identity_bounds() {
    let fixture = Fixture::new();
    let mut request = fixture.request.clone();
    request.owner.issuer.push('\n');
    assert!(matches!(
        fixture.store.prepare_intent_run(&request),
        Err(RunStoreError::Conflict { .. })
    ));
    request = fixture.request.clone();
    request.intent_id = "x".repeat(129);
    assert!(matches!(
        fixture.store.prepare_intent_run(&request),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("runs"), 0);
}

#[test]
fn opaque_owner_whitespace_is_preserved_for_exact_admission_prepare_and_replay() {
    let fixture = Fixture::with_subject(" account ");
    let first = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .expect("prepare exact owner");
    let replay = fixture
        .store
        .prepare_intent_run(&fixture.request)
        .expect("replay exact owner");
    assert_eq!(first.result.run, replay.result.run);
    let mut normalized = fixture.request.clone();
    normalized.owner.subject = "account".into();
    assert!(matches!(
        fixture.store.prepare_intent_run(&normalized),
        Err(RunStoreError::NotFound { .. })
    ));
}

#[test]
fn grant_event_owner_corruption_cannot_authorize_preparation() {
    let fixture = Fixture::new();
    let connection = fixture.store.connect().expect("connection");
    connection
        .pragma_update(None, "foreign_keys", false)
        .unwrap();
    connection
        .execute(
            "UPDATE project_execution_consent_events SET subject='foreign' WHERE event_sequence=1",
            [],
        )
        .unwrap();
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::Corrupt { .. })
    ));
    assert_eq!(fixture.count("runs"), 0);
}
