use super::*;
use forge_runtime_domain::{ProcessExit, execution::fabric::ExecutionAttemptV2};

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
        process_exit: None,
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
        process_exit: None,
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
    validate(process_transcript("ok", false, None)).expect("legacy v2 evidence is journal-bound");
}

fn process_transcript(
    output: &str,
    truncated: bool,
    process_exit: Option<ProcessExit>,
) -> Vec<RuntimeEventKind> {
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
        output: output.into(),
        is_error: false,
        truncated,
        process_exit,
        execution_evidence: Some(ExecutionEvidence::local_process_v2(
            ExecutionAttemptV2::local_process(invocation("exec-1")),
            output,
            truncated,
        )),
    });
    transcript
}

#[test]
fn process_exit_must_agree_with_the_preserved_output_prefix() {
    let exit = Some(ProcessExit::Exited { code: 7 });
    let signal = Some(ProcessExit::Signaled {});
    let output = "exit_code: 7\nstdout:\nexit_code: 0\nstderr:\n";
    validate(process_transcript(output, false, exit)).expect("exact header");
    validate(process_transcript("exit_code: signal\n", false, signal)).expect("signal");
    validate(process_transcript("exit_", true, exit)).expect("truncated header");
    assert!(validate(process_transcript("exit_", false, exit)).is_err());
    assert!(validate(process_transcript(output, false, signal)).is_err());
    assert!(validate(process_transcript("exit_code: 70\n", true, exit)).is_err());
    assert!(validate(process_transcript("exit_code: 0\n", false, exit)).is_err());
}

#[test]
fn process_exit_needs_local_process_evidence_and_a_non_error_tool_result() {
    let exit = Some(ProcessExit::Exited { code: 7 });
    let mut transcript = process_transcript("exit_code: 7\n", false, exit);
    let mut error = transcript.clone();
    if let Some(RuntimeEventKind::ToolFinished { is_error, .. }) = error.last_mut() {
        *is_error = true;
    }
    assert!(validate(error).is_err());
    if let Some(RuntimeEventKind::ToolFinished {
        execution_evidence, ..
    }) = transcript.last_mut()
    {
        *execution_evidence = None;
    }
    assert!(validate(transcript).is_err());

    let evidence = ExecutionEvidence::local_workspace_edit_v2(invocation("edit-1"), "ok", false);
    let mut workspace_edit = workspace_edit_transcript(evidence, "edit_file");
    if let Some(RuntimeEventKind::ToolFinished { process_exit, .. }) = workspace_edit.last_mut() {
        *process_exit = exit;
    }
    assert!(validate(workspace_edit).is_err());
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
        process_exit: None,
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
        process_exit: None,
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
