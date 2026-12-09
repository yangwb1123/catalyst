use super::*;
use crate::runtime_domain::{
    HubStore, LocalIntentDiagnosis, LocalIntentExplanation, Message, RunStore, RuntimeEvent,
    RuntimeEventKind, ToolCall,
};
use crate::sqlite_hub::intent_run::explanation::explain_with_hook;

#[path = "explanation_bounds.rs"]
mod explanation_bounds;
#[path = "explanation_integrity.rs"]
mod explanation_integrity;

fn explanation(fixture: &Fixture) -> LocalIntentExplanation {
    fixture
        .store
        .explain_local_intent(&fixture.selection())
        .unwrap()
}

fn append(fixture: &Fixture, run_id: &str, kind: RuntimeEventKind) {
    let inspection = fixture.store.inspect_run(run_id).unwrap();
    fixture
        .store
        .append_event(&RuntimeEvent {
            v: 1,
            session_id: inspection.run.conversation_id,
            run_id: run_id.into(),
            seq: u64::try_from(inspection.events.len()).unwrap() + 1,
            emitted_at_ms: rows::now_ms().unwrap(),
            kind,
        })
        .unwrap();
}

#[test]
fn unbound_and_seed_diagnoses_are_historical_metadata() {
    let fixture = Fixture::new();
    let initial = explanation(&fixture);
    assert_eq!(initial.diagnosis, LocalIntentDiagnosis::Unprepared);
    assert!(!initial.journal_inspected);
    assert!(initial.intent.run.is_none());
    fixture.prepare(&fixture.request);
    let seeded = explanation(&fixture);
    assert_eq!(seeded.diagnosis, LocalIntentDiagnosis::SeedOnly);
    assert!(seeded.journal_inspected);
    let encoded = serde_json::to_string(&seeded).unwrap();
    for private in [
        "private admitted prompt",
        "private system prompt",
        "private-file.txt",
        "private-owner-subject",
        "private-tenant",
        "private-issuer.example",
        "execution_json",
    ] {
        assert!(!encoded.contains(private), "leaked {private}");
    }
    let mut value = serde_json::to_value(seeded).unwrap();
    value["can_execute"] = serde_json::json!(true);
    assert!(serde_json::from_value::<LocalIntentExplanation>(value).is_err());
}

#[test]
fn local_cancellation_with_and_without_a_run_is_distinguished_from_execution() {
    for prepared in [false, true] {
        let fixture = Fixture::new();
        if prepared {
            fixture.prepare(&fixture.request);
        }
        fixture
            .store
            .cancel_local_intent(&fixture.selection())
            .unwrap();
        let result = explanation(&fixture);
        assert_eq!(result.diagnosis, LocalIntentDiagnosis::Cancelled);
        assert_eq!(result.journal_inspected, prepared);
    }
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    append(
        &fixture,
        &run_id,
        RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Cancelled,
        },
    );
    assert_eq!(
        explanation(&fixture).diagnosis,
        LocalIntentDiagnosis::Terminal
    );
}

#[test]
fn progressed_and_pending_tool_runs_need_explicit_inspection() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    append(&fixture, &run_id, RuntimeEventKind::TurnStarted { turn: 1 });
    assert_eq!(
        explanation(&fixture).diagnosis,
        LocalIntentDiagnosis::RecoveryRequired
    );
    let call = ToolCall {
        id: "private-call".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path":"private-tool-argument"}),
    };
    append(
        &fixture,
        &run_id,
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: "private model response".into(),
                tool_calls: vec![call.clone()],
            },
        },
    );
    append(&fixture, &run_id, RuntimeEventKind::ToolStarted { call });
    let pending = explanation(&fixture);
    assert_eq!(pending.diagnosis, LocalIntentDiagnosis::PendingToolEffect);
    assert!(pending.journal_inspected);
    let encoded = serde_json::to_string(&pending).unwrap();
    for private in [
        "private-call",
        "read_file",
        "private-tool-argument",
        "private model response",
    ] {
        assert!(!encoded.contains(private));
    }
}

#[test]
fn terminal_diagnoses_redact_answers_and_failures_without_writeback() {
    for outcome in [
        RunOutcome::Completed {
            answer: "private answer".into(),
        },
        RunOutcome::Failed {
            code: "private-code".into(),
            message: "private-message".into(),
        },
    ] {
        let fixture = Fixture::new();
        let run_id = fixture.prepare(&fixture.request);
        fixture.finish(&run_id, outcome);
        let before = fixture.store.inspect_run(&run_id).unwrap();
        let result = explanation(&fixture);
        assert_eq!(result.diagnosis, LocalIntentDiagnosis::Terminal);
        assert!(result.journal_inspected);
        let encoded = serde_json::to_string(&result).unwrap();
        for private in ["private answer", "private-code", "private-message"] {
            assert!(!encoded.contains(private));
        }
        assert_eq!(fixture.store.inspect_run(&run_id).unwrap(), before);
        let count: i64 = fixture
            .store
            .connect()
            .unwrap()
            .query_row("SELECT count(*) FROM prompts", [], |row| row.get(0))
            .unwrap();
        assert_eq!(count, 1);
    }
}

#[test]
fn explanation_works_read_only_with_a_busy_execution_guard_and_revoked_source() {
    let fixture = Fixture::new();
    fixture.prepare(&fixture.request);
    let grant: String = fixture
        .store
        .connect()
        .unwrap()
        .query_row(
            "SELECT consent_grant_id FROM pending_run_intents WHERE intent_id=?1",
            [&fixture.request.intent_id],
            |row| row.get(0),
        )
        .unwrap();
    fixture
        .store
        .revoke_project_execution_consent(&fixture.request.owner, &grant, "revoke")
        .unwrap();
    let _guard = fixture.store.try_acquire_run_execution_guard().unwrap();
    let store =
        SqliteHubStore::open_existing_current_live_read_only(&fixture.store.database_path).unwrap();
    let result = store.explain_local_intent(&fixture.selection()).unwrap();
    assert_eq!(result.diagnosis, LocalIntentDiagnosis::SeedOnly);
    let mut connection = store.connect().unwrap();
    let before = connection.total_changes();
    explain_with_hook(&mut connection, &fixture.selection(), || Ok(())).unwrap();
    assert_eq!(connection.total_changes(), before);
    assert!(connection.is_autocommit());
}

#[test]
fn a_concurrent_commit_cannot_mix_the_source_summary_and_full_journal() {
    let fixture = Fixture::new();
    let run_id = fixture.prepare(&fixture.request);
    let mut connection = fixture.store.connect().unwrap();
    connection.pragma_update(None, "query_only", true).unwrap();
    let observed = explain_with_hook(&mut connection, &fixture.selection(), || {
        fixture.finish(
            &run_id,
            RunOutcome::Completed {
                answer: "later answer".into(),
            },
        );
        Ok(())
    })
    .unwrap();
    assert_eq!(observed.diagnosis, LocalIntentDiagnosis::SeedOnly);
    assert_eq!(observed.intent.run.unwrap().latest_sequence, 2);
    let current = explanation(&fixture);
    assert_eq!(current.diagnosis, LocalIntentDiagnosis::Terminal);
    assert_eq!(current.intent.run.unwrap().latest_sequence, 5);
    assert_eq!(connection.total_changes(), 0);
}
