use std::{fs, path::Path, sync::Arc};

use forge_runtime_application::HubService;
use forge_runtime_domain::{
    CURRENT_AGENT_TOOLSET_VERSION, RunOutcome, RunProvider, RunRecoveryState,
};
use forge_runtime_infrastructure::SqliteHubStore;
use serde_json::json;

use super::{
    Fixture, SCHEMA, assert_format, assert_schema_failure, bounded_output, inspection, schema_value,
};
use crate::{
    e2e_support::{LocalResponses, final_stream, tool_stream},
    support::{assert_success, parse_jsonl},
};

#[test]
fn relative_schema_uses_selected_workspace_and_preserves_jsonl_tool_events() {
    let fixture = Fixture::new();
    fs::write(
        fixture.schema_path(),
        format!("{SCHEMA}{}", " ".repeat(16 * 1024 - SCHEMA.len())),
    )
    .expect("schema exactly at the input byte limit");
    fs::write(
        fixture.cwd.path().join("response-schema.json"),
        "invalid CWD schema",
    )
    .expect("conflicting current-directory schema");
    fs::write(
        fixture.workspace.path().join("README.md"),
        "workspace content",
    )
    .expect("workspace read fixture");
    let answer = "{\n  \"answer\": \"schema accepted\"\n}";
    let server = LocalResponses::start(vec![
        tool_stream(1, "read_file", &json!({"path": "README.md"})),
        final_stream(answer),
    ]);
    let endpoint = server.endpoint().to_owned();

    let output = fixture.agent(server.endpoint(), Path::new("response-schema.json"), true);

    assert_success(&output);
    let requests = server.finish();
    assert_eq!(requests.len(), 2);
    for request in &requests {
        assert_format(request);
    }
    let events = parse_jsonl(&output);
    assert_eq!(events[0]["type"], "agent_started");
    assert!(events.iter().any(|event| event["type"] == "tool_finished"));
    assert!(events.iter().any(|event| {
        event["type"] == "run_finished"
            && event["outcome"]["status"] == "completed"
            && event["outcome"]["answer"] == answer
    }));
    assert_persisted_schema(&fixture, answer, &endpoint);
    assert_assistant_prompts(&fixture, &[answer]);
}

#[test]
fn malformed_markdown_and_schema_mismatched_answers_are_durable_failures() {
    for answer in [
        "{\"answer\":",
        "```json\n{\"answer\":\"wrapped\"}\n```",
        "{\"answer\":42}",
        "{}",
        "{\"answer\":\"text\",\"unexpected\":true}",
        "[\"wrong root\"]",
        "{\"answer\":\"first\",\"answer\":\"second\"}",
    ] {
        let fixture = Fixture::new();
        fixture.write_schema();
        let server = LocalResponses::start(vec![final_stream(answer)]);

        let output = fixture.agent(server.endpoint(), &fixture.schema_path(), true);

        assert_schema_failure(&fixture, &output);
        let requests = server.finish();
        assert_eq!(
            requests.len(),
            1,
            "invalid answers must not cause a fallback retry"
        );
        assert_format(&requests[0]);
        assert!(parse_jsonl(&output).iter().any(|event| {
            event["type"] == "runtime_error" && event["code"] == "response_schema_invalid"
        }));
        assert_assistant_prompts(&fixture, &[]);
    }
}

#[test]
fn omitted_schema_keeps_plain_text_answers_and_the_legacy_provider_profile() {
    let fixture = Fixture::new();
    fs::write(fixture.schema_path(), "ambient invalid schema").expect("unused schema file");
    let server = LocalResponses::start(vec![final_stream("ordinary unstructured answer")]);
    let mut command = fixture.command(server.endpoint(), true);
    command.args([
        "agent",
        "--model",
        "offline-schema-model",
        "inspect without schema",
    ]);

    let output = bounded_output(&mut command);

    assert_success(&output);
    let requests = server.finish();
    assert_eq!(requests.len(), 1);
    assert!(requests[0].get("text").is_none());
    let inspection = inspection(&fixture);
    assert!(matches!(
        inspection.run.execution.provider,
        RunProvider::OpenAiAgent { .. }
    ));
    assert!(matches!(
        inspection.recovery.state,
        RunRecoveryState::Terminal {
            outcome: RunOutcome::Completed { .. }
        }
    ));
}

fn assert_persisted_schema(fixture: &Fixture, answer: &str, endpoint: &str) {
    let inspection = inspection(fixture);
    let serialized = serde_json::to_value(&inspection.run.execution.provider)
        .expect("serialize persisted provider kind");
    assert_eq!(serialized["kind"], "open_ai_agent_json_schema");
    let RunProvider::OpenAiAgentJsonSchema {
        endpoint: stored_endpoint,
        model,
        dev,
        toolset_version,
        workspace_identity,
        response_format,
    } = &inspection.run.execution.provider
    else {
        panic!("schema Agent must persist its distinct provider profile");
    };
    assert_eq!(stored_endpoint, endpoint);
    assert_eq!(model, "offline-schema-model");
    assert!(!dev);
    assert_eq!(*toolset_version, CURRENT_AGENT_TOOLSET_VERSION);
    assert!(workspace_identity.is_some());
    assert_eq!(response_format.profile_version, 1);
    assert_eq!(
        response_format.validate().expect("stored schema").schema(),
        &schema_value()
    );
    assert!(matches!(
        &inspection.recovery.state,
        RunRecoveryState::Terminal { outcome: RunOutcome::Completed { answer: actual } }
            if actual == answer
    ));
}

fn assert_assistant_prompts(fixture: &Fixture, expected: &[&str]) {
    let inspection = inspection(fixture);
    let store = Arc::new(
        SqliteHubStore::open(fixture.state.path().join("hub.sqlite3")).expect("open schema Hub"),
    );
    let prompts = HubService::new(store)
        .list_prompts(Some(&inspection.run.conversation_id), 10)
        .expect("persisted schema prompts");
    let assistant = prompts
        .iter()
        .filter(|prompt| prompt.role == "assistant")
        .map(|prompt| prompt.content.as_str())
        .collect::<Vec<_>>();
    assert_eq!(assistant, expected);
}
