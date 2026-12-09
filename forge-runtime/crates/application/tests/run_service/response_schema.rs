use std::sync::Arc;

use forge_runtime_application::{RunError, RunService};
use forge_runtime_domain::{
    AgentResponseSchemaConfig, Message, RunInspection, RunOutcome, RunProvider, RuntimeEvent,
    RuntimeEventKind,
};

use super::{Call, SpyRunStore};

fn config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(
        br#"{"type":"object","properties":{"result":{"type":"string"}},"required":["result"],"additionalProperties":false}"#,
    )
    .expect("schema")
}

fn terminal(answer: &str, configuration: AgentResponseSchemaConfig) -> RunInspection {
    let mut record = super::record();
    record.execution.allowed_read_paths.clear();
    record.execution.provider = RunProvider::OpenAiAgentJsonSchema {
        endpoint: "http://127.0.0.1:12345/v1".into(),
        model: "offline".into(),
        dev: false,
        toolset_version: 2,
        workspace_identity: None,
        response_format: configuration,
    };
    let kinds = [
        RuntimeEventKind::RunStarted {
            prompt: "hello".into(),
        },
        RuntimeEventKind::MessageCommitted {
            message: Message::User {
                text: "hello".into(),
            },
        },
        RuntimeEventKind::TurnStarted { turn: 1 },
        RuntimeEventKind::AssistantDelta {
            delta: answer.into(),
        },
        RuntimeEventKind::MessageCommitted {
            message: Message::Assistant {
                text: answer.into(),
                tool_calls: Vec::new(),
            },
        },
        RuntimeEventKind::RunFinished {
            outcome: RunOutcome::Completed {
                answer: answer.into(),
            },
        },
    ];
    let events = kinds
        .into_iter()
        .enumerate()
        .map(|(index, kind)| RuntimeEvent {
            v: record.protocol_version,
            run_id: record.run_id.clone(),
            session_id: record.conversation_id.clone(),
            seq: u64::try_from(index + 1).expect("small journal"),
            emitted_at_ms: record.created_at_ms,
            kind,
        })
        .collect();
    RunInspection::validate(record, events).expect("structurally valid completed journal")
}

fn store(inspection: RunInspection) -> Arc<SpyRunStore> {
    Arc::new(SpyRunStore {
        inspection_override: Some(inspection),
        ..SpyRunStore::default()
    })
}

#[test]
fn valid_schema_completion_reaches_atomic_writeback() {
    let store = store(terminal(" {\"result\":\"done\"}\n", config()));

    RunService::new(store.clone())
        .reconcile_completed_assistant("run-1")
        .expect("valid completed answer reaches atomic writeback");

    assert_eq!(
        store.calls(),
        [
            Call::Inspect("run-1".into()),
            Call::Reconcile("run-1".into())
        ]
    );
}

#[test]
fn invalid_completed_answer_never_reaches_assistant_writeback() {
    for answer in [
        "```json\n{\"result\":\"private-reply-canary\"}\n```",
        "{\"result\":true}",
        "{\"result\":\"a\",\"result\":\"private-reply-canary\"}",
        "{}",
    ] {
        let store = store(terminal(answer, config()));
        let error = RunService::new(store.clone())
            .reconcile_completed_assistant("run-1")
            .expect_err("schema-invalid terminal data is not publishable");

        assert!(matches!(error, RunError::ResponseSchema));
        assert!(!error.to_string().contains("private-reply-canary"));
        assert_eq!(store.calls(), [Call::Inspect("run-1".into())]);
    }
}

#[test]
fn invalid_stored_profile_never_reaches_assistant_writeback() {
    for configuration in [
        AgentResponseSchemaConfig {
            profile_version: 2,
            ..config()
        },
        AgentResponseSchemaConfig {
            schema_json: "private-config-canary".into(),
            ..config()
        },
        AgentResponseSchemaConfig {
            schema_json: format!(" {}", config().schema_json),
            ..config()
        },
    ] {
        let store = store(terminal("{\"result\":\"done\"}", configuration));
        let error = RunService::new(store.clone())
            .reconcile_completed_assistant("run-1")
            .expect_err("invalid persisted declaration is not publishable");

        assert!(matches!(error, RunError::ResponseSchema));
        assert!(!error.to_string().contains("private-config-canary"));
        assert_eq!(store.calls(), [Call::Inspect("run-1".into())]);
    }
}
