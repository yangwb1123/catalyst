use std::{fs, sync::Arc};

use forge_runtime_application::{AgentRuntime, ToolCatalog};
use forge_runtime_domain::{
    Cancellation, Capability, ModelEvent, ModelFinishReason, RunLimits, RunOutcome, RunRequest,
    RuntimeEvent, RuntimeEventKind, ToolCall,
    execution::fabric::{ExecutionEvidence, WorkspaceEditToolName, WorkspaceReadToolName},
};
use forge_runtime_infrastructure::{
    CapStdWorkspaceFactory, EditFileTool, ExecCommandTool, MemoryEventSink, ReadFileTool,
    ScriptedProvider,
};
use serde_json::json;
use tempfile::TempDir;

type ProviderEvent = Result<ModelEvent, forge_runtime_domain::ProviderError>;

#[cfg(unix)]
#[tokio::test]
async fn process_exit_survives_output_truncation_without_deciding_the_run() {
    let workspace = TempDir::new().expect("workspace");
    let command = |id, script: &str| {
        tool_turn(
            id,
            "exec_command",
            json!({"program": "/bin/sh", "argv": ["-c", script]}),
        )
    };
    let turns = vec![
        command("nonzero", "printf 'exit_code: 0'; exit 7"),
        command("signal", "kill -TERM $$"),
        vec![
            Ok(ModelEvent::TextDelta {
                delta: "observed".into(),
            }),
            Ok(ModelEvent::Finished {
                reason: ModelFinishReason::Completed,
            }),
        ],
    ];
    let mut request = request(&workspace);
    request.limits.max_tool_output_bytes = 3;
    let mut sink = forge_runtime_infrastructure::JsonlEventSink::new(Vec::new());
    let result = runtime(&workspace, turns)
        .run(request, Cancellation::default(), &mut sink)
        .await
        .expect("agent can continue after the commands");
    assert!(matches!(result.outcome, RunOutcome::Completed { .. }));
    assert_truncated_process_events(&String::from_utf8(sink.into_inner()).unwrap());
}

#[cfg(unix)]
fn assert_truncated_process_events(jsonl: &str) {
    let finished: Vec<serde_json::Value> = jsonl
        .lines()
        .map(|line| serde_json::from_str::<serde_json::Value>(line).unwrap())
        .filter(|event| event["type"] == "tool_finished")
        .collect();
    assert_eq!(finished.len(), 2);
    assert_eq!(
        finished[0]["process_exit"],
        json!({"kind":"exited", "code":7})
    );
    assert_eq!(finished[1]["process_exit"], json!({"kind":"signaled"}));
    for event in finished {
        assert_eq!(event["is_error"], false);
        assert_eq!(event["output"], "exi");
        assert_eq!(event["truncated"], true);
        assert_eq!(event["execution_evidence"]["v"], 2);
        serde_json::from_value::<RuntimeEvent>(event).expect("replayable event");
    }
}

#[tokio::test]
async fn coding_agent_reads_edits_verifies_and_finishes() {
    let workspace = TempDir::new().expect("temporary workspace");
    fs::write(workspace.path().join("note.txt"), "broken\n").expect("fixture file");
    let runtime = runtime(&workspace, scripted_turns());
    let mut sink = MemoryEventSink::default();

    let result = runtime
        .run(request(&workspace), Cancellation::default(), &mut sink)
        .await
        .expect("agent run succeeds");

    assert_eq!(
        fs::read_to_string(workspace.path().join("note.txt")).unwrap(),
        "fixed\n"
    );
    assert_eq!(
        result.outcome,
        RunOutcome::Completed {
            answer: "fixed and verified".into(),
        }
    );
    let terminal_count = sink
        .events()
        .iter()
        .filter(|event| matches!(event.kind, RuntimeEventKind::RunFinished { .. }))
        .count();
    assert_eq!(terminal_count, 1);
    assert_single_exec_command_events(sink.events());
    assert_local_execution_evidence(sink.events());
}

fn assert_single_exec_command_events(events: &[forge_runtime_domain::RuntimeEvent]) {
    assert_eq!(
        events
            .iter()
            .filter(|event| matches!(
                &event.kind,
                RuntimeEventKind::ToolStarted { call } if call.name == "exec_command"
            ))
            .count(),
        1,
        "the local adapter must preserve the existing ToolStarted event"
    );
    assert_eq!(
        events
            .iter()
            .filter(|event| matches!(
                &event.kind,
                RuntimeEventKind::ToolFinished { name, .. } if name == "exec_command"
            ))
            .count(),
        1,
        "the local adapter must preserve the existing ToolFinished event"
    );
}

fn assert_local_execution_evidence(events: &[forge_runtime_domain::RuntimeEvent]) {
    assert_workspace_read_evidence(events);
    assert_workspace_edit_evidence(events);
    assert_process_evidence(events);
}

fn assert_workspace_read_evidence(events: &[RuntimeEvent]) {
    let evidence = finished_evidence(events, "read_file").expect("read evidence");
    let ExecutionEvidence::LocalWorkspaceReadV2(evidence) = evidence else {
        panic!("read_file must emit workspace-read v2 evidence");
    };
    assert_eq!(evidence.tool_name, WorkspaceReadToolName::ReadFile);
    assert_attempt_identity(
        &evidence.attempt,
        "read-1",
        started_sequence(events, "read_file"),
    );
    assert_eq!(evidence.observation.rendered_output_bytes, 7);
    assert_eq!(
        evidence.observation.rendered_output_digest.algorithm,
        "sha256"
    );
    assert!(!evidence.observation.output_truncated);
    assert_content_free(evidence);
}

fn assert_process_evidence(events: &[RuntimeEvent]) {
    let evidence = finished_evidence(events, "exec_command").expect("process evidence");
    let ExecutionEvidence::LocalProcessV2(evidence) = evidence else {
        panic!("exec_command must emit process v2 evidence");
    };
    assert_attempt_identity(
        &evidence.attempt,
        "exec-1",
        started_sequence(events, "exec_command"),
    );
    assert_eq!(
        evidence.observation.rendered_output_digest.algorithm,
        "sha256"
    );
    assert_eq!(evidence.observation.rendered_output_digest.sha256.len(), 64);
    assert!(!evidence.observation.output_truncated);
    assert_content_free(evidence);
}

fn assert_workspace_edit_evidence(events: &[RuntimeEvent]) {
    let evidence = finished_evidence(events, "edit_file").expect("edit evidence");
    let ExecutionEvidence::LocalWorkspaceEditV2(evidence) = evidence else {
        panic!("edit_file must emit workspace-edit v2 evidence");
    };
    assert_eq!(evidence.tool_name, WorkspaceEditToolName::EditFile);
    assert_attempt_identity(
        &evidence.attempt,
        "edit-1",
        started_sequence(events, "edit_file"),
    );
    assert_eq!(
        evidence.attempt.target.adapter_id,
        "forge.workspace_edit.local"
    );
    assert_eq!(
        evidence.attempt.effect.capability,
        Capability::WorkspaceWrite
    );
    assert_eq!(evidence.observation.rendered_output_digest.sha256.len(), 64);
    assert!(!evidence.observation.output_truncated);
    assert_content_free(evidence);
}

fn assert_attempt_identity(
    attempt: &forge_runtime_domain::execution::fabric::ExecutionAttemptV2,
    call_id: &str,
    started_sequence: u64,
) {
    assert_eq!(attempt.tool_invocation.session_id, "dev-session");
    assert_eq!(attempt.tool_invocation.run_id, "dev-run");
    assert_eq!(attempt.tool_invocation.tool_call_id, call_id);
    assert_eq!(
        attempt.tool_invocation.tool_started_sequence,
        started_sequence
    );
    assert_eq!(attempt.target.target_ref.target_id, "local");
}

fn started_sequence(events: &[RuntimeEvent], name: &str) -> u64 {
    events
        .iter()
        .find_map(|event| match &event.kind {
            RuntimeEventKind::ToolStarted { call } if call.name == name => Some(event.seq),
            _ => None,
        })
        .expect("tool has a started event")
}

fn finished_evidence<'a>(events: &'a [RuntimeEvent], name: &str) -> Option<&'a ExecutionEvidence> {
    events.iter().find_map(|event| match &event.kind {
        RuntimeEventKind::ToolFinished {
            name: event_name,
            execution_evidence,
            ..
        } if event_name == name => execution_evidence.as_ref(),
        _ => None,
    })
}

fn assert_content_free(evidence: &impl serde::Serialize) {
    let encoded = serde_json::to_string(evidence).expect("evidence serializes");
    for private in ["note.txt", "broken", "fixed", "test \"$(cat"] {
        assert!(!encoded.contains(private));
    }
}

fn runtime(workspace: &TempDir, turns: Vec<Vec<ProviderEvent>>) -> AgentRuntime {
    let mut tools = ToolCatalog::default();
    tools.register(Arc::new(ReadFileTool)).expect("read tool");
    tools
        .register(Arc::new(
            EditFileTool::open(workspace.path()).expect("edit tool"),
        ))
        .expect("edit registration");
    tools
        .register(Arc::new(
            ExecCommandTool::new(workspace.path()).expect("exec tool"),
        ))
        .expect("exec registration");
    AgentRuntime::new(
        Arc::new(ScriptedProvider::new(turns)),
        tools,
        Arc::new(CapStdWorkspaceFactory),
    )
}

fn request(workspace: &TempDir) -> RunRequest {
    RunRequest {
        session_id: "dev-session".into(),
        run_id: "dev-run".into(),
        prompt: "repair and verify note.txt".into(),
        system_prompt: "Use the coding tools.".into(),
        workspace: workspace.path().to_path_buf(),
        allowed_capabilities: vec![
            Capability::WorkspaceRead,
            Capability::WorkspaceWrite,
            Capability::Process,
        ],
        limits: RunLimits {
            max_turns: 8,
            max_tool_calls: 8,
            max_tool_output_bytes: 16 * 1024,
            max_model_output_bytes: 64 * 1024,
            max_model_events: 128,
            max_output_tokens_per_turn: 4_096,
        },
    }
}

fn scripted_turns() -> Vec<Vec<ProviderEvent>> {
    vec![
        tool_turn("read-1", "read_file", json!({"path": "note.txt"})),
        tool_turn(
            "edit-1",
            "edit_file",
            json!({"path": "note.txt", "old_text": "broken\n", "new_text": "fixed\n"}),
        ),
        tool_turn(
            "exec-1",
            "exec_command",
            json!({"program": "sh", "argv": ["-c", "test \"$(cat note.txt)\" = fixed"]}),
        ),
        vec![
            Ok(ModelEvent::TextDelta {
                delta: "fixed and verified".into(),
            }),
            Ok(ModelEvent::Finished {
                reason: ModelFinishReason::Completed,
            }),
        ],
    ]
}

fn tool_turn(id: &str, name: &str, arguments: serde_json::Value) -> Vec<ProviderEvent> {
    vec![
        Ok(ModelEvent::ToolCall {
            call: ToolCall {
                id: id.into(),
                name: name.into(),
                arguments,
            },
        }),
        Ok(ModelEvent::Finished {
            reason: ModelFinishReason::ToolUse,
        }),
    ]
}
