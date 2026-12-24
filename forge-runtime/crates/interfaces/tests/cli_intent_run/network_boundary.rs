#![cfg(unix)]

use std::process::Stdio;

use forge_runtime_domain::{
    CURRENT_AGENT_TOOLSET_VERSION, HubStore, LocalIntentRunProfile, RunExecution, RunLimits,
    RunProvider, RunRecoveryState, RunStore, RuntimeEventKind,
};
use forge_runtime_infrastructure::CapStdAgentWorkspace;
use serde_json::{Value, json};

use super::{Fixture, assert_private_metadata, assert_rejected, json_output, queue_command};

#[allow(dead_code)]
#[path = "../cli_agent_e2e_support/mod.rs"]
mod responses;

fn fixture(endpoint: &str) -> Fixture {
    Fixture::with_profile_factory(60_000, |workspace| LocalIntentRunProfile {
        v: 1,
        profile_id: "local-http-fixture".into(),
        execution: RunExecution {
            provider: RunProvider::OpenAiAgent {
                endpoint: endpoint.into(),
                model: "offline-model".into(),
                dev: false,
                toolset_version: CURRENT_AGENT_TOOLSET_VERSION,
                workspace_identity: Some(
                    CapStdAgentWorkspace::open(workspace)
                        .unwrap()
                        .workspace_identity()
                        .clone(),
                ),
            },
            system_prompt: "Private local HTTP fixture".into(),
            allowed_read_paths: vec![],
            limits: RunLimits::default(),
        },
    })
}

fn arguments(fixture: &Fixture) -> Vec<&str> {
    vec![
        "--json",
        "-C",
        fixture.project.to_str().unwrap(),
        "run",
        "execute-intent",
        &fixture.intent_id,
        "--owner",
        fixture.owner_path.to_str().unwrap(),
        "--profile",
        fixture.profile_path.to_str().unwrap(),
    ]
}

#[test]
fn live_profile_checks_consent_before_credentials_and_replays_terminal_without_them() {
    let fixture = fixture("http://127.0.0.1:1/v1");
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    fixture
        .store()
        .revoke_project_execution_consent(&fixture.owner, &fixture.grant_id, "revoke")
        .unwrap();
    let denied = fixture.invoke(&arguments(&fixture));
    assert_rejected(&denied);
    assert_eq!(denied.stderr, b"intent execution failed: conflict\n");
    assert!(!String::from_utf8_lossy(&denied.stderr).contains("OPENAI_API_KEY"));
    assert_eq!(fixture.store().inspect_run(run_id).unwrap().events.len(), 2);
    json_output(&queue_command(&fixture, "cancel-intent", &[]));
    let replay = fixture.invoke(&arguments(&fixture));
    assert_eq!(replay.status.code(), Some(2));
    let value: Value = serde_json::from_slice(&replay.stdout).unwrap();
    assert_eq!(value["disposition"], "replayed");
    assert_eq!(value["state"], "cancelled");
    assert!(replay.stderr.is_empty());
    assert_private_metadata(&fixture, &value);
}

#[test]
fn mismatched_live_profile_keeps_the_seed_and_contacts_neither_endpoint() {
    let (pinned, pinned_gate) =
        responses::LocalResponses::start_gated(responses::final_stream("no"));
    let (active, active_gate) =
        responses::LocalResponses::start_gated(responses::final_stream("no"));
    let fixture = fixture(pinned.endpoint());
    let prepared = json_output(&fixture.prepare());
    let run_id = prepared["run_id"].as_str().unwrap();
    let before = fixture.store().inspect_run(run_id).unwrap().events;
    let output = fixture
        .command(&arguments(&fixture))
        .env("OPENAI_BASE_URL", active.endpoint())
        .env("OPENAI_API_KEY", "dummy-offline-key")
        .output()
        .unwrap();
    assert_rejected(&output);
    let diagnostic = String::from_utf8_lossy(&output.stderr);
    assert!(diagnostic.contains("input_or_store_unavailable"));
    assert!(!diagnostic.contains(pinned.endpoint()));
    assert!(!diagnostic.contains(active.endpoint()));
    assert!(!diagnostic.contains("dummy-offline-key"));
    assert_eq!(fixture.store().inspect_run(run_id).unwrap().events, before);
    drop((pinned_gate, active_gate));
    assert!(pinned.finish().is_empty());
    assert!(active.finish().is_empty());
}

#[test]
fn revocation_during_local_http_response_stops_tools_and_returns_exit_one() {
    let (server, gate) = responses::LocalResponses::start_gated(responses::tool_stream(
        1,
        "read_file",
        &json!({"path":"README.md"}),
    ));
    let fixture = fixture(server.endpoint());
    let child = fixture
        .command(&arguments(&fixture))
        .env("OPENAI_BASE_URL", server.endpoint())
        .env("OPENAI_API_KEY", "dummy-offline-key")
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .unwrap();
    gate.wait_for_request();
    fixture
        .store()
        .revoke_project_execution_consent(&fixture.owner, &fixture.grant_id, "revoke-in-flight")
        .unwrap();
    gate.release();
    let output = child.wait_with_output().unwrap();
    assert_eq!(
        output.status.code(),
        Some(1),
        "{}",
        String::from_utf8_lossy(&output.stderr)
    );
    let value: Value = serde_json::from_slice(&output.stdout).unwrap();
    assert_eq!(value["state"], "cancelled");
    assert_eq!(value["disposition"], "executed");
    assert_eq!(value["stopped_by_execution_check"], true);
    assert_private_metadata(&fixture, &value);
    let run = fixture
        .store()
        .inspect_run(value["run_id"].as_str().unwrap())
        .unwrap();
    assert!(matches!(
        run.recovery.state,
        RunRecoveryState::Terminal { .. }
    ));
    assert!(
        !run.events
            .iter()
            .any(|event| matches!(event.kind, RuntimeEventKind::ToolStarted { .. }))
    );
    assert_eq!(fixture.prompts().len(), 1);
    assert_eq!(server.finish().len(), 1);
}

#[test]
fn provider_failure_output_does_not_disclose_provider_error_content() {
    let private = "private-provider-response-marker";
    let server = responses::LocalResponses::start(vec![responses::error_stream(private)]);
    let fixture = fixture(server.endpoint());
    let output = fixture
        .command(&arguments(&fixture))
        .env("OPENAI_BASE_URL", server.endpoint())
        .env("OPENAI_API_KEY", "dummy-offline-key")
        .output()
        .unwrap();
    assert_eq!(output.status.code(), Some(1));
    assert!(output.stdout.is_empty());
    let error = String::from_utf8_lossy(&output.stderr);
    assert!(error.contains("provider_error"));
    assert!(!error.contains(private));
    assert_eq!(server.finish().len(), 1);
}
