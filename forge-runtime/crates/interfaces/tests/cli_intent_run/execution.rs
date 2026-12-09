use super::*;
use forge_runtime_domain::RuntimeEvent;
use std::{process::Output, thread};

fn execute(fixture: &Fixture) -> Output {
    fixture.invoke(&[
        "--json",
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "execute-intent",
        &fixture.intent_id,
        "--owner",
        fixture.owner_path.to_str().unwrap(),
        "--profile",
        fixture.profile_path.to_str().unwrap(),
    ])
}

fn revoke(fixture: &Fixture) {
    fixture
        .store()
        .revoke_project_execution_consent(&fixture.owner, &fixture.grant_id, "execution-revoke")
        .unwrap();
}

#[test]
fn execute_prepares_once_completes_and_replays_metadata_after_revocation() {
    let fixture = Fixture::new(60_000);
    let result = json_output(&execute(&fixture));
    assert_eq!(result["type"], "intent_run_executed");
    assert_eq!(result["state"], "completed");
    assert_eq!(result["disposition"], "executed");
    assert_eq!(result["execution_check_performed"], true);
    assert_eq!(result["stopped_by_execution_check"], false);
    assert_private_metadata(&fixture, &result);
    let run_id = result["run_id"].as_str().unwrap();
    let before = fixture.store().inspect_run(run_id).unwrap();
    assert!(matches!(
        before.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Completed { .. }
        }
    ));
    assert_eq!(fixture.prompts().len(), 2);
    revoke(&fixture);
    let replay = json_output(&execute(&fixture));
    assert_eq!(replay["run_id"], result["run_id"]);
    assert_eq!(replay["disposition"], "replayed");
    assert_eq!(replay["execution_check_performed"], false);
    assert_private_metadata(&fixture, &replay);
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
    assert_eq!(fixture.prompts().len(), 2);
}

#[test]
fn execute_uses_an_existing_seed_without_creating_another_run() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let executed = json_output(&execute(&fixture));
    assert_eq!(executed["run_id"], prepared["run_id"]);
    assert_eq!(executed["state"], "completed");
    assert_eq!(
        fixture
            .store()
            .list_runs(Some(&fixture.conversation_id), 10)
            .unwrap()
            .len(),
        1
    );
}

#[test]
fn expired_or_revoked_prepared_consent_prevents_any_execution() {
    for expired in [false, true] {
        let fixture = Fixture::new(if expired { 3_000 } else { 60_000 });
        let prepared = json_output(&fixture.prepare());
        let run_id = prepared["run_id"].as_str().unwrap();
        let before = fixture.store().inspect_run(run_id).unwrap();
        if expired {
            wait_until_expired(&fixture);
        } else {
            revoke(&fixture);
        }
        assert_rejected(&execute(&fixture));
        assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
        assert_eq!(fixture.prompts().len(), 1);
    }
}

#[test]
fn a_busy_execution_slot_never_prepares_or_starts_an_intent() {
    let fixture = Fixture::new(60_000);
    let guard = fixture.store().try_acquire_run_execution_guard().unwrap();
    assert_rejected(&execute(&fixture));
    fixture.assert_no_run();
    drop(guard);
    assert_eq!(json_output(&execute(&fixture))["state"], "completed");
}

#[test]
fn a_busy_execution_slot_rejects_before_opening_the_hub() {
    let fixture = Fixture::new(60_000);
    let guard = fixture.store().try_acquire_run_execution_guard().unwrap();
    let writer = rusqlite::Connection::open(fixture.state.join("hub.sqlite3")).unwrap();
    writer.execute_batch("BEGIN IMMEDIATE").unwrap();

    // A read-write Hub open would contend with this SQLite writer before
    // discovering the run guard. The losing CLI must not reach that open.
    let output = execute(&fixture);
    assert_eq!(output.status.code(), Some(1));
    assert!(output.stdout.is_empty());
    assert_eq!(
        std::str::from_utf8(&output.stderr).unwrap(),
        "intent execution failed: conflict\n"
    );

    drop(writer);
    fixture.assert_no_run();
    drop(guard);
    assert_eq!(json_output(&execute(&fixture))["state"], "completed");
}

#[test]
fn cancelled_intents_never_dispatch_and_terminal_replay_is_nonzero() {
    let fixture = Fixture::new(60_000);
    json_output(&queue_command(&fixture, "cancel-intent", &[]));
    assert_rejected(&execute(&fixture));
    fixture.assert_no_run();
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    json_output(&queue_command(&fixture, "cancel-intent", &[]));
    let before = fixture.store().inspect_run(run_id).unwrap();
    revoke(&fixture);
    let result = execute(&fixture);
    assert_eq!(result.status.code(), Some(2));
    let value: Value = serde_json::from_slice(&result.stdout).unwrap();
    assert_eq!(value["state"], "cancelled");
    assert_eq!(value["disposition"], "replayed");
    assert_eq!(value["execution_check_performed"], false);
    assert_private_metadata(&fixture, &value);
    assert_eq!(fixture.store().inspect_run(run_id).unwrap(), before);
}

#[test]
fn an_advanced_run_requires_a_separate_explicit_recovery_action() {
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let store = fixture.store();
    let seed = store.inspect_run(run_id).unwrap();
    store
        .append_event(&RuntimeEvent {
            v: 1,
            session_id: fixture.conversation_id.clone(),
            run_id: run_id.into(),
            seq: 3,
            emitted_at_ms: seed.run.created_at_ms,
            kind: RuntimeEventKind::TurnStarted { turn: 1 },
        })
        .unwrap();
    let before = store.inspect_run(run_id).unwrap();
    assert_rejected(&execute(&fixture));
    assert_eq!(store.inspect_run(run_id).unwrap(), before);
}

#[test]
fn competing_cli_executions_release_the_intent_at_most_once() {
    let fixture = Fixture::new(60_000);
    let outputs = thread::scope(|scope| {
        let first = scope.spawn(|| execute(&fixture));
        let second = scope.spawn(|| execute(&fixture));
        [first.join().unwrap(), second.join().unwrap()]
    });
    let successful: Vec<Value> = outputs
        .iter()
        .filter(|out| out.status.success())
        .map(json_output)
        .collect();
    assert!(!successful.is_empty(), "competing executions: {outputs:?}");
    assert_eq!(
        successful
            .iter()
            .filter(|value| value["disposition"] == "executed")
            .count(),
        1
    );
    assert_eq!(
        fixture
            .store()
            .list_runs(Some(&fixture.conversation_id), 10)
            .unwrap()
            .len(),
        1
    );
    assert_eq!(fixture.prompts().len(), 2);
}

#[test]
fn execute_does_not_bypass_owner_or_profile_selection() {
    let fixture = Fixture::new(60_000);
    let mut foreign = fixture.owner.clone();
    foreign.subject = "foreign account".into();
    fs::write(&fixture.owner_path, serde_json::to_vec(&foreign).unwrap()).unwrap();
    assert_rejected(&execute(&fixture));
    fixture.assert_no_run();
    fs::write(
        &fixture.owner_path,
        serde_json::to_vec(&fixture.owner).unwrap(),
    )
    .unwrap();
    let mut changed = fixture.profile.clone();
    changed.execution.system_prompt = "changed profile".into();
    fs::write(&fixture.profile_path, changed.to_bytes().unwrap()).unwrap();
    assert_rejected(&execute(&fixture));
    fixture.assert_no_run();
}

#[test]
fn human_execution_output_contains_only_metadata() {
    let fixture = Fixture::new(60_000);
    let result = fixture.invoke(&[
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "execute-intent",
        &fixture.intent_id,
        "--owner",
        fixture.owner_path.to_str().unwrap(),
        "--profile",
        fixture.profile_path.to_str().unwrap(),
    ]);
    assert!(result.status.success());
    let text = String::from_utf8(result.stdout).unwrap();
    assert!(text.contains("completed"));
    assert!(text.contains(&fixture.intent_id));
    assert_private_metadata(&fixture, &Value::String(text));
}

#[test]
fn pending_tool_intent_is_rejected_without_replaying_the_effect() {
    use forge_runtime_domain::{Message, ToolCall};
    let fixture = Fixture::new(60_000);
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let store = fixture.store();
    let created_at = store.inspect_run(run_id).unwrap().run.created_at_ms;
    let call = ToolCall {
        id: "pending".into(),
        name: "read_file".into(),
        arguments: json!({"path":"README.md"}),
    };
    let kinds = [
        RuntimeEventKind::TurnStarted { turn: 1 },
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: String::new(),
                tool_calls: vec![call.clone()],
            },
        },
        RuntimeEventKind::ToolStarted { call },
    ];
    for (index, kind) in kinds.into_iter().enumerate() {
        store
            .append_event(&RuntimeEvent {
                v: 1,
                session_id: fixture.conversation_id.clone(),
                run_id: run_id.into(),
                seq: 3 + u64::try_from(index).unwrap(),
                emitted_at_ms: created_at,
                kind,
            })
            .unwrap();
    }
    let before = store.inspect_run(run_id).unwrap();
    assert!(matches!(
        before.recovery.state,
        RunRecoveryState::PendingTool { .. }
    ));
    assert_rejected(&execute(&fixture));
    assert_eq!(store.inspect_run(run_id).unwrap(), before);
}
