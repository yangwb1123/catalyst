use forge_runtime_infrastructure::CapStdAgentWorkspace;
use tempfile::TempDir;

use super::{AgentAccess, StartMode, StartOptions, StartOutput, execution_for_opened};
use crate::{
    agent_workspace,
    runtime_domain::{AgentResponseSchemaConfig, CURRENT_AGENT_TOOLSET_VERSION, RunProvider},
};

fn config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(
        br#"{
        "type":"object","properties":{"answer":{"type":"string"}},
        "required":["answer"],"additionalProperties":false
    }"#,
    )
    .expect("supported schema")
}

fn options(schema: &AgentResponseSchemaConfig) -> StartOptions<'_> {
    StartOptions {
        conversation_id: "conversation",
        prompt_id: "prompt",
        read_path: "README.md",
        allowed_read_paths: &[],
        mode: StartMode::Agent(AgentAccess::ReadOnly),
        model: Some("offline-model"),
        response_format: Some(schema),
        max_output_tokens: 512,
        output: StartOutput::JsonLines,
        max_turns: 4,
        max_tool_calls: 8,
    }
}

#[test]
fn schema_execution_uses_distinct_persisted_profile_without_new_capabilities() {
    let project = TempDir::new().expect("project");
    let bundle = CapStdAgentWorkspace::open(project.path()).expect("anchored workspace");
    let schema = config();
    let execution =
        execution_for_opened(&options(&schema), Some(&bundle)).expect("schema Agent execution");
    let RunProvider::OpenAiAgentJsonSchema {
        response_format,
        dev,
        toolset_version,
        workspace_identity,
        ..
    } = &execution.provider
    else {
        panic!("separate schema profile");
    };

    assert_eq!(response_format, &schema);
    assert!(!dev);
    assert_eq!(*toolset_version, CURRENT_AGENT_TOOLSET_VERSION);
    assert_eq!(
        workspace_identity.as_ref(),
        Some(bundle.workspace_identity())
    );
    let (tools, capabilities) =
        agent_workspace::runtime_tools(&execution, Some(&bundle)).expect("same read-only tools");
    assert_eq!(
        tools
            .specs()
            .into_iter()
            .map(|tool| tool.name)
            .collect::<Vec<_>>(),
        ["list_files", "read_file", "search_text"]
    );
    assert_eq!(capabilities, execution.allowed_capabilities());
}

#[test]
fn schema_profile_refuses_legacy_toolset_before_tools_are_constructed() {
    let project = TempDir::new().expect("project");
    let bundle = CapStdAgentWorkspace::open(project.path()).expect("anchored workspace");
    let schema = config();
    let mut execution =
        execution_for_opened(&options(&schema), Some(&bundle)).expect("schema Agent execution");
    let RunProvider::OpenAiAgentJsonSchema {
        toolset_version, ..
    } = &mut execution.provider
    else {
        panic!("schema profile");
    };
    *toolset_version = 1;

    assert!(agent_workspace::runtime_tools(&execution, Some(&bundle)).is_err());
}

#[test]
fn schema_cannot_be_silently_dropped_by_a_nonagent_start_mode() {
    let schema = config();
    let mut selected = options(&schema);
    selected.mode = StartMode::Live;

    let error = execution_for_opened(&selected, None).expect_err("explicit schema must bind");

    assert_eq!(error.code(), "response_schema_invalid");
}
