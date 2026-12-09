use std::sync::Arc;

use forge_runtime_application::{
    AgentRuntime, RuntimeError, ToolCatalog, validate_agent_tool_catalog,
    validate_resume_workspace_identity,
};
use forge_runtime_domain::{
    AgentResponseSchemaConfig, Cancellation, LimitKind, ModelEvent, ModelFinishReason,
    RunExecution, RunOutcome, RunProvider, RuntimeEventKind,
};
use forge_runtime_infrastructure::{
    CapStdAgentWorkspace, CapStdWorkspaceFactory, MemoryEventSink, ReadFileTool, ScriptedProvider,
};
use serde_json::json;
use tempfile::TempDir;

mod support;

fn config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(
        br#"{"type":"object","properties":{"result":{"type":"string"}},"required":["result"],"additionalProperties":false}"#,
    )
    .expect("supported response schema")
}

fn runtime(turns: Vec<support::ScriptedTurn>, structured: bool) -> AgentRuntime {
    let runtime = AgentRuntime::new(
        Arc::new(ScriptedProvider::new(turns)),
        ToolCatalog::default(),
        Arc::new(CapStdWorkspaceFactory),
    );
    if structured {
        runtime.with_response_schema(config().validate().expect("validated profile"))
    } else {
        runtime
    }
}

#[tokio::test]
async fn schema_answer_keeps_the_original_valid_json_text() {
    let workspace = TempDir::new().expect("workspace");
    let answer = " \n{ \"result\" : \"done\" }\n";
    let mut sink = MemoryEventSink::default();

    let result = runtime(vec![support::completed(answer)], true)
        .run(
            support::request(&workspace),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("schema answer completes");

    assert_eq!(
        result.outcome,
        RunOutcome::Completed {
            answer: answer.into()
        }
    );
    assert!(matches!(
        sink.events().last().map(|event| &event.kind),
        Some(RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Completed { .. }
        })
    ));
}

#[tokio::test]
async fn schema_failures_never_become_a_completed_run_or_retry() {
    let workspace = TempDir::new().expect("workspace");
    for answer in [
        "```json\n{\"result\":\"private-answer-canary\"}\n```",
        "{\"result\":\"a\",\"result\":\"b\"}",
        "{\"result\":true}",
        "{\"result\":\"a\",\"extra\":\"private-answer-canary\"}",
        "{}",
        "[\"private-answer-canary\"]",
        "{\"result\":\"a\"} trailing",
    ] {
        let mut sink = MemoryEventSink::default();
        let error = runtime(vec![support::completed(answer)], true)
            .run(
                support::request(&workspace),
                Cancellation::default(),
                &mut sink,
            )
            .await
            .expect_err("requested schema must hold");

        assert!(matches!(error, RuntimeError::ResponseSchema));
        assert_eq!(error.code(), "response_schema_invalid");
        assert!(!error.to_string().contains("private-answer-canary"));
        assert_eq!(support::count_terminal_events(sink.events()), 1);
        assert_eq!(
            sink.events()
                .iter()
                .filter(|event| matches!(event.kind, RuntimeEventKind::TurnStarted { .. }))
                .count(),
            1
        );
        assert!(matches!(
            sink.events().last().map(|event| &event.kind),
            Some(RuntimeEventKind::RunFinished { outcome: RunOutcome::Failed { code, .. } })
                if code == "response_schema_invalid"
        ));
    }
}

#[tokio::test]
async fn ordinary_text_agent_keeps_its_existing_output_behavior() {
    let workspace = TempDir::new().expect("workspace");
    let answer = "```json\n{\"result\":\"done\"}\n```";
    let mut sink = MemoryEventSink::default();

    let result = runtime(vec![support::completed(answer)], false)
        .run(
            support::request(&workspace),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("default response remains free text");

    assert_eq!(
        result.outcome,
        RunOutcome::Completed {
            answer: answer.into()
        }
    );
}

#[tokio::test]
async fn tool_turn_text_and_tool_result_need_not_match_the_final_schema() {
    let workspace = TempDir::new().expect("workspace");
    let tool = support::ProbeTool::succeeds("read_file", "ordinary tool output");
    let mut turn = support::tool_turn(
        vec![support::tool_call(
            "read-one",
            "read_file",
            json!({"path":"note.txt"}),
        )],
        ModelFinishReason::ToolUse,
    );
    turn.insert(
        0,
        Ok(ModelEvent::TextDelta {
            delta: "Inspecting a file.".into(),
        }),
    );
    let runtime = support::runtime(
        vec![turn, support::completed("{\"result\":\"done\"}")],
        vec![tool.clone()],
    )
    .with_response_schema(config().validate().expect("profile"));
    let mut sink = MemoryEventSink::default();

    let result = runtime
        .run(
            support::request(&workspace),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("only final completed answer is constrained");

    assert_eq!(tool.invocation_count(), 1);
    assert!(matches!(result.outcome, RunOutcome::Completed { .. }));
}

#[tokio::test]
async fn incomplete_json_keeps_the_existing_length_limit_outcome() {
    let workspace = TempDir::new().expect("workspace");
    let turn = vec![
        Ok(ModelEvent::TextDelta {
            delta: "{\"result\":".into(),
        }),
        Ok(ModelEvent::Finished {
            reason: ModelFinishReason::Length,
        }),
    ];
    let mut sink = MemoryEventSink::default();

    let result = runtime(vec![turn], true)
        .run(
            support::request(&workspace),
            Cancellation::default(),
            &mut sink,
        )
        .await
        .expect("length remains a limit outcome");

    assert!(matches!(
        result.outcome,
        RunOutcome::LimitExceeded {
            kind: LimitKind::ModelOutput
        }
    ));
}

#[tokio::test]
async fn cancellation_does_not_require_a_structured_answer() {
    let workspace = TempDir::new().expect("workspace");
    let cancellation = Cancellation::default();
    cancellation.cancel();
    let mut sink = MemoryEventSink::default();

    let result = runtime(Vec::new(), true)
        .run(support::request(&workspace), cancellation, &mut sink)
        .await
        .expect("cancellation remains a terminal outcome");

    assert_eq!(result.outcome, RunOutcome::Cancelled);
}

fn execution(workspace: &TempDir, bundle: &CapStdAgentWorkspace) -> RunExecution {
    RunExecution {
        provider: RunProvider::OpenAiAgentJsonSchema {
            endpoint: "http://127.0.0.1:11434/v1".into(),
            model: "offline-fixture".into(),
            dev: false,
            toolset_version: 2,
            workspace_identity: Some(bundle.workspace_identity().clone()),
            response_format: config(),
        },
        system_prompt: "Read the project.".into(),
        allowed_read_paths: Vec::new(),
        limits: support::request(workspace).limits,
    }
}

#[test]
fn schema_profile_keeps_exact_workspace_identity_and_tool_catalog_checks() {
    let workspace = TempDir::new().expect("workspace");
    let other = TempDir::new().expect("other workspace");
    let bundle = CapStdAgentWorkspace::open(workspace.path()).expect("bundle");
    let other_bundle = CapStdAgentWorkspace::open(other.path()).expect("other bundle");
    let execution = execution(&workspace, &bundle);
    let mut tools = ToolCatalog::default();
    tools.register(Arc::new(ReadFileTool)).expect("read tool");
    tools
        .register(Arc::new(bundle.list_files_tool()))
        .expect("list tool");
    tools
        .register(Arc::new(bundle.search_text_tool()))
        .expect("search tool");

    validate_agent_tool_catalog(&execution, &tools).expect("unchanged exact toolset");
    validate_resume_workspace_identity(&execution, Some(bundle.workspace_identity()))
        .expect("same workspace");
    assert!(validate_agent_tool_catalog(&execution, &ToolCatalog::default()).is_err());
    assert!(validate_resume_workspace_identity(&execution, None).is_err());
    assert!(
        validate_resume_workspace_identity(&execution, Some(other_bundle.workspace_identity()))
            .is_err()
    );
}

#[test]
fn unsupported_stored_schema_profile_is_rejected_by_both_agent_guards() {
    let workspace = TempDir::new().expect("workspace");
    let bundle = CapStdAgentWorkspace::open(workspace.path()).expect("bundle");
    for (version, schema_json, toolset) in [
        (2, config().schema_json, 2),
        (1, "private-config-canary".into(), 2),
        (1, config().schema_json, 1),
    ] {
        let mut execution = execution(&workspace, &bundle);
        let RunProvider::OpenAiAgentJsonSchema {
            response_format,
            toolset_version,
            ..
        } = &mut execution.provider
        else {
            unreachable!("fixture uses schema Agent")
        };
        response_format.profile_version = version;
        response_format.schema_json = schema_json;
        *toolset_version = toolset;
        for result in [
            validate_agent_tool_catalog(&execution, &ToolCatalog::default()),
            validate_resume_workspace_identity(&execution, Some(bundle.workspace_identity())),
        ] {
            let error = result.expect_err("invalid stored profile cannot bypass guards");
            assert!(matches!(error, RuntimeError::Protocol(_)));
            assert!(!error.to_string().contains("private-config-canary"));
        }
    }
}
