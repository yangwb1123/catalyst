use std::{fs, io::ErrorKind, net::TcpListener, sync::Arc};

use forge_runtime_application::{HubService, RunService};
use forge_runtime_domain::{
    AgentResponseSchemaConfig, BeginRun, BeginRunDisposition, BeginRunWithPrompt,
    CURRENT_AGENT_TOOLSET_VERSION, ConversationScope, RUN_STORE_VERSION, RunExecution, RunLimits,
    RunOutcome, RunProvider, RunRecoveryState, WorkspaceIdentity,
};
use forge_runtime_infrastructure::{CapStdAgentWorkspace, SqliteHubStore};

use super::{Fixture, SCHEMA, assert_format, assert_schema_failure, inspection};
use crate::{
    e2e_support::{LocalResponses, final_stream},
    support::{assert_success, parse_jsonl},
};

#[test]
fn resume_uses_stored_endpoint_and_schema_after_file_removal_or_replacement() {
    for replace in [false, true] {
        let fixture = Fixture::new();
        fixture.write_schema();
        let answer = "{\"answer\":\"resumed with stored schema\"}";
        let server = LocalResponses::start(vec![final_stream(answer)]);
        let run_id = seed(&fixture, server.endpoint());
        if replace {
            fs::write(fixture.schema_path(), "broken replacement schema").expect("replace schema");
        } else {
            fs::remove_file(fixture.schema_path()).expect("remove original schema");
        }
        let ambient = TcpListener::bind("127.0.0.1:0").expect("ambient endpoint tripwire");
        ambient.set_nonblocking(true).expect("nonblocking tripwire");
        let endpoint = format!(
            "http://{}/v1",
            ambient.local_addr().expect("tripwire address")
        );

        let refused = fixture.resume(&endpoint, &run_id);
        assert!(!refused.status.success());
        assert!(String::from_utf8_lossy(&refused.stderr).contains("provider endpoint changed"));
        assert_eq!(inspection(&fixture).events.len(), 2);

        let output = fixture.resume(server.endpoint(), &run_id);
        assert_success(&output);
        let requests = server.finish();
        assert_eq!(requests.len(), 1);
        assert_format(&requests[0]);
        assert!(
            parse_jsonl(&output)
                .iter()
                .any(|event| event["type"] == "run_finished")
        );
        assert!(matches!(
            inspection(&fixture).recovery.state,
            RunRecoveryState::Terminal { outcome: RunOutcome::Completed { answer: actual } }
                if actual == answer
        ));
        match ambient.accept() {
            Err(error) => assert_eq!(error.kind(), ErrorKind::WouldBlock),
            Ok(_) => panic!("resume used the ambient endpoint instead of stored configuration"),
        }
    }
}

#[test]
fn resumed_schema_is_enforced_even_when_the_original_file_no_longer_exists() {
    let fixture = Fixture::new();
    fixture.write_schema();
    let server = LocalResponses::start(vec![final_stream("{\"answer\":false}")]);
    let run_id = seed(&fixture, server.endpoint());
    fs::remove_file(fixture.schema_path()).expect("remove original schema");

    let output = fixture.resume(server.endpoint(), &run_id);

    assert_schema_failure(&fixture, &output);
    let requests = server.finish();
    assert_eq!(requests.len(), 1);
    assert_format(&requests[0]);
    let stored = inspection(&fixture);
    assert_eq!(stored.run.run_id, run_id);
    assert!(matches!(
        stored.run.execution.provider,
        RunProvider::OpenAiAgentJsonSchema { .. }
    ));
}

fn seed(fixture: &Fixture, endpoint: &str) -> String {
    let canonical = fixture
        .workspace
        .path()
        .canonicalize()
        .expect("canonical workspace");
    let store = Arc::new(
        SqliteHubStore::open(fixture.state.path().join("hub.sqlite3")).expect("create resume Hub"),
    );
    let hub = HubService::new(store.clone());
    let project = hub.open_project(&canonical).expect("seed Project");
    let conversation = hub
        .create_session(
            &ConversationScope::Project(project.id.clone()),
            "Schema resume",
            "schema-session",
        )
        .expect("seed Conversation");
    let identity = CapStdAgentWorkspace::open(&canonical)
        .expect("anchored resume workspace")
        .workspace_identity()
        .clone();
    let request = BeginRunWithPrompt {
        run: BeginRun {
            v: RUN_STORE_VERSION,
            run_id: "schema-resume-run".into(),
            conversation_id: conversation.id,
            prompt_id: "schema-resume-prompt".into(),
            project_id: project.id,
            execution: execution(endpoint, identity),
            idempotency_key: "schema-resume-key".into(),
            created_at_ms: conversation.updated_at_ms,
        },
        prompt_content: "resume using the stored response schema".into(),
        prompt_idempotency_key: "schema-resume-key".into(),
    };
    let result = RunService::new(store)
        .begin_run_with_prompt(&request)
        .expect("atomic executable resume prefix");
    assert_eq!(result.disposition, BeginRunDisposition::Created);
    assert_eq!(inspection(fixture).events.len(), 2);
    result.run.run_id
}

fn execution(endpoint: &str, identity: WorkspaceIdentity) -> RunExecution {
    RunExecution {
        provider: RunProvider::OpenAiAgentJsonSchema {
            endpoint: endpoint.into(),
            model: "offline-schema-model".into(),
            dev: false,
            toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
            workspace_identity: Some(identity),
            response_format: AgentResponseSchemaConfig::from_schema_bytes(SCHEMA.as_bytes())
                .expect("stored response schema"),
        },
        system_prompt: "Read the selected workspace and return the requested structured answer"
            .into(),
        allowed_read_paths: Vec::new(),
        limits: RunLimits::default(),
    }
}
