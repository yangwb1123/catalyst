use super::*;

fn invocation(call_id: &str) -> forge_runtime_domain::execution::fabric::ToolInvocationRef {
    forge_runtime_domain::execution::fabric::ToolInvocationRef {
        session_id: "conversation-1".into(),
        run_id: "run-1".into(),
        tool_call_id: call_id.into(),
        tool_started_sequence: 5,
    }
}

fn workspace_edit_transcript(
    evidence: ExecutionEvidence,
    finished_name: &str,
) -> Vec<RuntimeEventKind> {
    let call = ToolCall {
        id: "edit-1".into(),
        name: "edit_file".into(),
        arguments: json!({ "path": "note.txt", "old_text": "old", "new_text": "new" }),
    };
    let mut transcript = through_assistant(vec![call.clone()]);
    transcript.push(RuntimeEventKind::ToolStarted { call: call.clone() });
    transcript.push(RuntimeEventKind::ToolFinished {
        call_id: call.id,
        name: finished_name.into(),
        output: "ok".into(),
        is_error: false,
        truncated: false,
        execution_evidence: Some(evidence),
    });
    transcript
}

#[test]
fn workspace_edit_evidence_binds_the_existing_tool_lifecycle() {
    let evidence = ExecutionEvidence::local_workspace_edit_v2(invocation("edit-1"), "ok", false);
    validate(workspace_edit_transcript(evidence, "edit_file"))
        .expect("workspace-edit evidence is journal-bound");
}

#[test]
fn workspace_edit_evidence_rejects_call_identity_drift() {
    let evidence = ExecutionEvidence::local_workspace_edit_v2(invocation("other"), "ok", false);
    let error = validate(workspace_edit_transcript(evidence, "edit_file"))
        .expect_err("call drift is rejected");
    assert!(error.message.contains("execution evidence"));
}

#[test]
fn workspace_edit_evidence_rejects_cross_branch_source_and_tool_drift() {
    let evidence = ExecutionEvidence::local_workspace_read_v2(
        invocation("edit-1"),
        forge_runtime_domain::execution::fabric::WorkspaceReadToolName::ReadFile,
        "ok",
        false,
    );
    let error = validate(workspace_edit_transcript(evidence, "edit_file"))
        .expect_err("cross-branch evidence is rejected");
    assert!(error.message.contains("execution evidence"));
}

#[test]
fn workspace_read_evidence_binds_the_existing_tool_lifecycle() {
    let call = ToolCall {
        id: "read-1".into(),
        name: "read_file".into(),
        arguments: json!({ "path": "note.txt" }),
    };
    let mut transcript = through_assistant(vec![call.clone()]);
    transcript.push(RuntimeEventKind::ToolStarted { call: call.clone() });
    transcript.push(RuntimeEventKind::ToolFinished {
        call_id: call.id,
        name: call.name,
        output: "ok".into(),
        is_error: false,
        truncated: false,
        execution_evidence: Some(ExecutionEvidence::local_workspace_read_v2(
            invocation("read-1"),
            forge_runtime_domain::execution::fabric::WorkspaceReadToolName::ReadFile,
            "ok",
            false,
        )),
    });

    validate(transcript).expect("workspace-read evidence is journal-bound");
}

#[test]
fn process_v2_evidence_binds_the_existing_tool_lifecycle() {
    let call = ToolCall {
        id: "exec-1".into(),
        name: "exec_command".into(),
        arguments: json!({}),
    };
    let mut transcript = through_assistant(vec![call.clone()]);
    transcript.push(RuntimeEventKind::ToolStarted { call: call.clone() });
    transcript.push(RuntimeEventKind::ToolFinished {
        call_id: call.id,
        name: call.name,
        output: "ok".into(),
        is_error: false,
        truncated: false,
        execution_evidence: Some(ExecutionEvidence::local_process_v2(
            forge_runtime_domain::execution::fabric::ExecutionAttemptV2::local_process(invocation(
                "exec-1",
            )),
            "ok",
            false,
        )),
    });

    validate(transcript).expect("process v2 evidence is journal-bound");
}

#[test]
fn workspace_read_evidence_rejects_call_identity_drift() {
    let call = ToolCall {
        id: "read-1".into(),
        name: "read_file".into(),
        arguments: json!({}),
    };
    let mut transcript = through_assistant(vec![call.clone()]);
    transcript.push(RuntimeEventKind::ToolStarted { call: call.clone() });
    transcript.push(RuntimeEventKind::ToolFinished {
        call_id: call.id,
        name: call.name,
        output: "ok".into(),
        is_error: false,
        truncated: false,
        execution_evidence: Some(ExecutionEvidence::local_workspace_read_v2(
            invocation("other"),
            forge_runtime_domain::execution::fabric::WorkspaceReadToolName::ReadFile,
            "ok",
            false,
        )),
    });

    let error = validate(transcript).expect_err("call drift is rejected");
    assert!(error.message.contains("execution evidence"));
}

#[test]
fn workspace_read_evidence_rejects_event_tool_drift() {
    let call = ToolCall {
        id: "read-1".into(),
        name: "read_file".into(),
        arguments: json!({}),
    };
    let mut transcript = through_assistant(vec![call.clone()]);
    transcript.push(RuntimeEventKind::ToolStarted { call: call.clone() });
    transcript.push(RuntimeEventKind::ToolFinished {
        call_id: call.id,
        name: "search_text".into(),
        output: "ok".into(),
        is_error: false,
        truncated: false,
        execution_evidence: Some(ExecutionEvidence::local_workspace_read_v2(
            invocation("read-1"),
            forge_runtime_domain::execution::fabric::WorkspaceReadToolName::ReadFile,
            "ok",
            false,
        )),
    });

    let error = validate(transcript).expect_err("event tool drift is rejected");
    assert!(error.message.contains("execution evidence"));
}
