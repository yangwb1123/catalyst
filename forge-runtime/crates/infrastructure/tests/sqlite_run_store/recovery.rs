use super::*;

use forge_runtime_domain::RunInspection;

#[test]
fn unmatched_tool_start_remains_pending_and_never_becomes_terminal() {
    let fixture = Fixture::new();
    fixture
        .store
        .begin_run(&fixture.begin("run-key"))
        .expect("begin");
    append_event(&fixture, 1, run_started());
    append_event(&fixture, 2, current_user());
    append_event(&fixture, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append_event(&fixture, 4, assistant("reading", vec![tool_call()]));
    append_event(
        &fixture,
        5,
        RuntimeEventKind::ToolStarted { call: tool_call() },
    );
    let inspection = fixture.store.inspect_run("run-1").expect("inspect");
    assert!(matches!(
        inspection.recovery.state,
        RunRecoveryState::PendingTool { ref calls } if calls == &[tool_call()]
    ));
    assert!(
        fixture
            .store
            .append_event(&fixture.event(
                6,
                RuntimeEventKind::RunFinished {
                    outcome: RunOutcome::Cancelled,
                },
            ))
            .is_err()
    );
}

#[test]
fn local_execution_evidence_survives_run_event_storage_and_recovery() {
    let fixture = Fixture::new();
    fixture
        .store
        .begin_run(&fixture.begin("run-key"))
        .expect("begin");
    let call = ToolCall {
        id: "exec-call".into(),
        name: "exec_command".into(),
        arguments: serde_json::json!({}),
    };
    append_event(&fixture, 1, run_started());
    append_event(&fixture, 2, current_user());
    append_event(&fixture, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append_event(&fixture, 4, assistant("verify", vec![call.clone()]));
    append_event(
        &fixture,
        5,
        RuntimeEventKind::ToolStarted { call: call.clone() },
    );
    let evidence = local_execution_evidence(&fixture.conversation_id);
    append_event(
        &fixture,
        6,
        RuntimeEventKind::ToolFinished {
            call_id: call.id,
            name: call.name,
            output: "ok".into(),
            is_error: false,
            truncated: false,
            process_exit: None,
            execution_evidence: Some(evidence.clone()),
        },
    );

    let inspection = fixture
        .store
        .inspect_run("run-1")
        .expect("inspect stored run");

    assert_persisted_execution_evidence(&inspection, &evidence);
}

#[test]
fn process_v2_evidence_round_trips_through_sqlite_without_private_content() {
    let fixture = Fixture::new();
    let call = ToolCall {
        id: "process-v2-call".into(),
        name: "exec_command".into(),
        arguments: serde_json::json!({
            "program": "private-program",
            "argv": ["private-argument"]
        }),
    };
    let evidence = ExecutionEvidence::local_process_v2(
        ExecutionAttemptV2::local_process(invocation(&fixture, &call)),
        "private process output",
        false,
    );
    let inspection =
        round_trip_evidence(&fixture, call, evidence.clone(), "private process output");

    assert_persisted_execution_evidence(&inspection, &evidence);
    assert_evidence_omits(
        persisted_evidence(&inspection),
        &[
            "private-program",
            "private-argument",
            "private process output",
        ],
    );
}

#[test]
fn workspace_read_v2_evidence_round_trips_through_sqlite_without_private_content() {
    let fixture = Fixture::new();
    let call = ToolCall {
        id: "workspace-read-v2-call".into(),
        name: "read_file".into(),
        arguments: serde_json::json!({"path": "private-file.txt"}),
    };
    let evidence = ExecutionEvidence::local_workspace_read_v2(
        invocation(&fixture, &call),
        WorkspaceReadToolName::ReadFile,
        "private file contents",
        false,
    );
    let inspection = round_trip_evidence(&fixture, call, evidence.clone(), "private file contents");

    assert_persisted_execution_evidence(&inspection, &evidence);
    assert_evidence_omits(
        persisted_evidence(&inspection),
        &["private-file.txt", "private file contents"],
    );
}

#[test]
fn workspace_edit_v2_evidence_round_trips_through_sqlite_without_private_content() {
    let fixture = Fixture::new();
    let call = ToolCall {
        id: "workspace-edit-v2-call".into(),
        name: "edit_file".into(),
        arguments: serde_json::json!({
            "path": "private-file.txt",
            "old_text": "private-old-text",
            "new_text": "private-new-credential"
        }),
    };
    let evidence = ExecutionEvidence::local_workspace_edit_v2(
        invocation(&fixture, &call),
        "private edit result",
        false,
    );
    let inspection = round_trip_evidence(&fixture, call, evidence.clone(), "private edit result");

    assert_persisted_execution_evidence(&inspection, &evidence);
    assert_evidence_omits(
        persisted_evidence(&inspection),
        &[
            "private-file.txt",
            "private-old-text",
            "private-new-credential",
            "private edit result",
        ],
    );
}

fn invocation(fixture: &Fixture, call: &ToolCall) -> ToolInvocationRef {
    ToolInvocationRef {
        session_id: fixture.conversation_id.clone(),
        run_id: "run-1".into(),
        tool_call_id: call.id.clone(),
        tool_started_sequence: 5,
    }
}

fn round_trip_evidence(
    fixture: &Fixture,
    call: ToolCall,
    evidence: ExecutionEvidence,
    output: &str,
) -> RunInspection {
    fixture
        .store
        .begin_run(&fixture.begin("run-key"))
        .expect("begin");
    append_event(fixture, 1, run_started());
    append_event(fixture, 2, current_user());
    append_event(fixture, 3, RuntimeEventKind::TurnStarted { turn: 1 });
    append_event(fixture, 4, assistant("observe", vec![call.clone()]));
    append_event(
        fixture,
        5,
        RuntimeEventKind::ToolStarted { call: call.clone() },
    );
    append_event(
        fixture,
        6,
        RuntimeEventKind::ToolFinished {
            call_id: call.id,
            name: call.name,
            output: output.into(),
            is_error: false,
            truncated: false,
            process_exit: None,
            execution_evidence: Some(evidence),
        },
    );
    fixture
        .store
        .inspect_run("run-1")
        .expect("inspect stored run")
}

fn persisted_evidence(inspection: &RunInspection) -> &ExecutionEvidence {
    let RuntimeEventKind::ToolFinished {
        execution_evidence: Some(evidence),
        ..
    } = &inspection.events[5].kind
    else {
        panic!("stored ToolFinished must retain execution evidence");
    };
    evidence
}

fn assert_evidence_omits(evidence: &ExecutionEvidence, forbidden: &[&str]) {
    let encoded = serde_json::to_string(evidence).expect("evidence encodes");
    for value in forbidden {
        assert!(
            !encoded.contains(value),
            "evidence leaked forbidden content"
        );
    }
}

fn assert_persisted_execution_evidence(inspection: &RunInspection, evidence: &ExecutionEvidence) {
    assert_eq!(persisted_evidence(inspection), evidence);
    assert!(matches!(
        inspection.resume_point(),
        Ok(RunResumePoint::CommitToolMessage { .. })
    ));
}

fn local_execution_evidence(session_id: &str) -> ExecutionEvidence {
    ExecutionEvidence::legacy_local_process_v1(
        AttemptRef {
            session_id: session_id.into(),
            run_id: "run-1".into(),
            tool_started_sequence: 5,
        },
        ExecutionTarget::local().target_ref,
        Some(0),
        2,
        false,
    )
}

#[test]
fn completed_run_atomically_authorizes_one_assistant_prompt() {
    let fixture = Fixture::new();
    fixture
        .store
        .begin_run(&fixture.begin("run-key"))
        .expect("begin");
    append_event(&fixture, 1, run_started());

    assert!(
        fixture
            .store
            .reconcile_completed_assistant("run-1")
            .is_err()
    );
    commit_completed(&fixture);
    let first = fixture
        .store
        .reconcile_completed_assistant("run-1")
        .expect("first reconciliation");
    assert_assistant_prompt_journal(&fixture, &first.id);
    let replay = fixture
        .store
        .reconcile_completed_assistant("run-1")
        .expect("idempotent reconciliation");

    assert_eq!(first, replay);
    assert_eq!(first.conversation_id, fixture.conversation_id);
    assert_eq!(first.role, "assistant");
    assert_eq!(first.content, "done");
    assert_eq!(
        fixture
            .store
            .snapshot_at_cursor()
            .expect("snapshot after writeback replay")
            .cursor,
        3
    );
    assert_eq!(
        fixture
            .store
            .list_prompts(Some(&fixture.conversation_id), 10)
            .expect("prompt list")
            .into_iter()
            .filter(|prompt| prompt.role == "assistant")
            .count(),
        1
    );
}

fn assert_assistant_prompt_journal(fixture: &Fixture, prompt_id: &str) {
    let changes = fixture
        .store
        .conversation_changes_after(0, 10)
        .expect("read change journal after assistant writeback");
    assert_eq!(changes.head_cursor, 3);
    assert_eq!(changes.changes.len(), 3);
    assert_eq!(changes.changes[2].entity_id, prompt_id);
}
