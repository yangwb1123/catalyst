use super::*;
use crate::runtime_domain::{
    LocalIntentCancellationDisposition, Message, PROTOCOL_VERSION, RunOutcome, RunRecoveryState,
    RuntimeEvent, RuntimeEventKind, ToolCall,
};
use cancel::{CancelStage, cancel_with_hooks};

#[test]
fn unprepared_cancel_is_durable_replay_and_blocks_preparation() {
    let fixture = Fixture::with_subject(" account ");
    let selected = selection(&fixture.request);
    let cancelled = fixture
        .store
        .cancel_local_intent(&selected)
        .expect("cancel");
    assert_eq!(
        cancelled.disposition,
        LocalIntentCancellationDisposition::Cancelled
    );
    assert!(cancelled.run_id.is_none());
    let replay = cancel_with_hooks(
        &mut fixture.store.connect().unwrap(),
        &selected,
        || panic!("replay must not consult clock"),
        |_| panic!("replay must not write"),
    )
    .expect("replay");
    assert_eq!(replay.cancelled_at_ms, cancelled.cancelled_at_ms);
    assert_eq!(
        replay.disposition,
        LocalIntentCancellationDisposition::Replayed
    );
    assert!(matches!(
        fixture.store.prepare_intent_run(&fixture.request),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("runs"), 0);
    assert_eq!(fixture.count("intent_run_bindings"), 0);
    assert_eq!(fixture.count("local_intent_cancellations"), 1);
    assert_eq!(fixture.count("prompts"), 1);
    assert_eq!(fixture.count("pending_run_intent_events"), 1);
    let status: String = fixture
        .store
        .connect()
        .unwrap()
        .query_row("SELECT status FROM pending_run_intents", [], |row| {
            row.get(0)
        })
        .unwrap();
    assert_eq!(status, "pending");
}

#[test]
fn prepared_cancel_retains_binding_and_historical_prepare_replay() {
    let fixture = Fixture::new();
    let prepared = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    let selected = selection(&fixture.request);
    let cancelled = fixture.store.cancel_local_intent(&selected).unwrap();
    assert_eq!(
        cancelled.run_id.as_deref(),
        Some(prepared.result.run.run_id.as_str())
    );
    let inspection = fixture
        .store
        .inspect_run(&prepared.result.run.run_id)
        .unwrap();
    assert_eq!(inspection.events.len(), 3);
    assert!(matches!(
        inspection.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Cancelled
        }
    ));
    assert_eq!(
        inspection.events[2].emitted_at_ms,
        cancelled.cancelled_at_ms
    );
    let replay = cancel_with_hooks(
        &mut fixture.store.connect().unwrap(),
        &selected,
        || panic!("replay must not consult clock"),
        |_| panic!("replay must not write"),
    )
    .unwrap();
    assert_eq!(
        replay.disposition,
        LocalIntentCancellationDisposition::Replayed
    );
    assert_eq!(replay.cancelled_at_ms, cancelled.cancelled_at_ms);
    let prepared_again = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    assert_eq!(
        prepared_again.result.disposition,
        BeginRunDisposition::Replayed
    );
    assert_eq!(prepared_again.result.run, prepared.result.run);
    assert_eq!(fixture.count("run_events"), 3);
    assert_eq!(fixture.count("intent_run_bindings"), 1);
    assert_eq!(fixture.count("local_intent_cancellations"), 1);
}

#[test]
fn expired_and_revoked_consent_does_not_prevent_local_cancellation() {
    for prepared in [false, true] {
        let fixture = Fixture::new();
        if prepared {
            fixture.store.prepare_intent_run(&fixture.request).unwrap();
        }
        fixture
            .store
            .revoke_project_execution_consent(&fixture.request.owner, &fixture.grant_id, "revoke")
            .unwrap();
        let cancelled = cancel_with_hooks(
            &mut fixture.store.connect().unwrap(),
            &selection(&fixture.request),
            || Ok(fixture.expiry + 1),
            |_| Ok(()),
        )
        .expect("cancel after revocation and expiry");
        assert_eq!(cancelled.run_id.is_some(), prepared);
    }
}

#[test]
fn every_cancel_write_failure_rolls_back_terminal_event_and_receipt() {
    let fixture = Fixture::new();
    fixture.store.prepare_intent_run(&fixture.request).unwrap();
    for failed in [CancelStage::Event, CancelStage::Receipt] {
        let result = cancel_with_hooks(
            &mut fixture.store.connect().unwrap(),
            &selection(&fixture.request),
            rows::now_ms,
            |stage| {
                if stage == failed {
                    Err(unavailable("injected cancel failure"))
                } else {
                    Ok(())
                }
            },
        );
        assert!(result.is_err());
        assert_eq!(fixture.count("run_events"), 2);
        assert_eq!(fixture.count("local_intent_cancellations"), 0);
        assert_eq!(fixture.count("intent_run_bindings"), 1);
    }
    let unprepared = Fixture::new();
    assert!(
        cancel_with_hooks(
            &mut unprepared.store.connect().unwrap(),
            &selection(&unprepared.request),
            rows::now_ms,
            |_| Err(unavailable("injected receipt failure")),
        )
        .is_err()
    );
    assert_eq!(unprepared.count("local_intent_cancellations"), 0);
}

#[test]
fn cancellation_rejects_foreign_owner_project_invalid_identity_and_clock_regression() {
    let fixture = Fixture::new();
    for foreign in 0..4 {
        let mut selected = selection(&fixture.request);
        match foreign {
            0 => selected.owner.subject = "foreign".into(),
            1 => selected.owner.tenant_id = "foreign".into(),
            2 => selected.project_id = "foreign".into(),
            _ => selected.owner.issuer = "foreign".into(),
        }
        assert!(matches!(
            fixture.store.cancel_local_intent(&selected),
            Err(RunStoreError::NotFound { .. })
        ));
    }
    let mut invalid = selection(&fixture.request);
    invalid.owner.subject.push('\n');
    assert!(matches!(
        fixture.store.cancel_local_intent(&invalid),
        Err(RunStoreError::Conflict { .. })
    ));
    assert!(matches!(
        cancel_with_hooks(
            &mut fixture.store.connect().unwrap(),
            &selection(&fixture.request),
            || Ok(0),
            |_| Ok(())
        ),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
}

#[test]
fn cancellation_refuses_any_advanced_run_and_pending_tool_effect() {
    let fixture = Fixture::new();
    let prepared = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    let run = &prepared.result.run;
    let call = ToolCall {
        id: "call-1".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path":"README.md"}),
    };
    for (index, kind) in [
        RuntimeEventKind::TurnStarted { turn: 1 },
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: String::new(),
                tool_calls: vec![call.clone()],
            },
        },
        RuntimeEventKind::ToolStarted { call },
    ]
    .into_iter()
    .enumerate()
    {
        fixture
            .store
            .append_event(&event(run, 3 + u64::try_from(index).unwrap(), kind))
            .unwrap();
        assert!(matches!(
            fixture
                .store
                .cancel_local_intent(&selection(&fixture.request)),
            Err(RunStoreError::Conflict { .. })
        ));
    }
    assert!(matches!(
        fixture
            .store
            .inspect_run(&run.run_id)
            .unwrap()
            .recovery
            .state,
        RunRecoveryState::PendingTool { .. }
    ));
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
}

#[test]
fn existing_cancelled_terminal_without_receipt_is_not_a_cancellation_replay() {
    let fixture = Fixture::new();
    let prepared = fixture.store.prepare_intent_run(&fixture.request).unwrap();
    fixture
        .store
        .append_event(&event(
            &prepared.result.run,
            3,
            RuntimeEventKind::RunFinished {
                outcome: RunOutcome::Cancelled,
            },
        ))
        .unwrap();
    assert!(matches!(
        fixture
            .store
            .cancel_local_intent(&selection(&fixture.request)),
        Err(RunStoreError::Conflict { .. })
    ));
    assert_eq!(fixture.count("local_intent_cancellations"), 0);
}

fn event(run: &crate::runtime_domain::RunRecord, seq: u64, kind: RuntimeEventKind) -> RuntimeEvent {
    RuntimeEvent {
        v: PROTOCOL_VERSION,
        session_id: run.conversation_id.clone(),
        run_id: run.run_id.clone(),
        seq,
        emitted_at_ms: run.created_at_ms,
        kind,
    }
}

#[path = "cancel_concurrency.rs"]
mod concurrency;
#[path = "cancel_integrity.rs"]
mod integrity;
