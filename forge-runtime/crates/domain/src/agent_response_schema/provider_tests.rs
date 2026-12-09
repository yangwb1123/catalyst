use serde::Deserialize;
use serde_json::json;

use super::tests::{config, object};
use crate::{
    Capability, LocalIntentRunProfile, RunExecution, RunLimits, RunProvider, WorkspaceIdentity,
};

fn provider(dev: bool) -> RunProvider {
    RunProvider::OpenAiAgentJsonSchema {
        endpoint: "https://api.openai.com/v1".into(),
        model: "model".into(),
        dev,
        toolset_version: 2,
        workspace_identity: Some(WorkspaceIdentity::Unix {
            device: 1,
            inode: 2,
        }),
        response_format: config(&object(&json!({}))),
    }
}

fn execution(provider: RunProvider) -> RunExecution {
    RunExecution {
        provider,
        system_prompt: "JSON".into(),
        allowed_read_paths: Vec::new(),
        limits: RunLimits::default(),
    }
}

#[test]
fn legacy_agent_serialization_has_no_new_field_or_kind() {
    let old = RunProvider::OpenAiAgent {
        endpoint: "https://api.openai.com/v1".into(),
        model: "model".into(),
        dev: false,
        toolset_version: 2,
        workspace_identity: None,
    };
    assert_eq!(
        serde_json::to_string(&old).unwrap(),
        r#"{"kind":"open_ai_agent","endpoint":"https://api.openai.com/v1","model":"model","dev":false,"toolset_version":2}"#
    );
    let restored: RunProvider = serde_json::from_str(
        r#"{"kind":"open_ai_agent","endpoint":"https://api.openai.com/v1","model":"model","dev":false}"#
    ).unwrap();
    assert!(matches!(
        restored,
        RunProvider::OpenAiAgent {
            toolset_version: 1,
            workspace_identity: None,
            ..
        }
    ));
}

#[derive(Debug, Deserialize)]
#[serde(tag = "kind", rename_all = "snake_case")]
enum LegacyProviderKind {
    DeterministicRead,
    OpenAiResponses,
    OpenAiAgent,
}

#[test]
fn distinct_schema_kind_is_rejected_by_the_legacy_kind_gate() {
    let value = serde_json::to_value(provider(false)).unwrap();
    assert_eq!(value["kind"], "open_ai_agent_json_schema");
    assert!(serde_json::from_value::<LegacyProviderKind>(value.clone()).is_err());
    let restored: RunProvider = serde_json::from_value(value).unwrap();
    assert_eq!(restored, provider(false));
}

#[test]
fn schema_agents_retain_existing_read_only_and_dev_capabilities() {
    let read_only = execution(provider(false));
    assert!(read_only.is_agent());
    assert_eq!(
        read_only.allowed_capabilities(),
        vec![Capability::WorkspaceRead]
    );
    assert_eq!(
        execution(provider(true)).allowed_capabilities(),
        vec![
            Capability::WorkspaceRead,
            Capability::WorkspaceWrite,
            Capability::Process,
        ]
    );
}

#[test]
fn schema_agent_cannot_enter_the_existing_local_intent_profile() {
    let profile = LocalIntentRunProfile {
        v: 1,
        profile_id: "schema".into(),
        execution: execution(provider(false)),
    };
    assert!(profile.validate().is_err());
    assert!(profile.to_bytes().is_err());
}
