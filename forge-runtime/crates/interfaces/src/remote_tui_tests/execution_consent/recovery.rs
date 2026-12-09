#![allow(clippy::unwrap_used)]

use std::{io::Cursor, net::TcpListener, thread};

use serde_json::{Value, json};

use super::super::super::run_with_io;
use super::super::super::state::{
    PendingExecutionConsent, PendingExecutionConsentGrant, PendingExecutionConsentRevoke,
    write_pending_recovery,
};
use super::super::fixtures::{accept_request, conversation_projection, respond, test_client};
use super::support::{DIGEST, dispatch, selected_state};

#[test]
fn grant_recovery_contains_exact_replay_anchors_without_credentials() {
    let mut state = selected_state();
    state.pending_execution_consent = Some(PendingExecutionConsent::Grant(
        PendingExecutionConsentGrant {
            conversation_id: "c-1".into(),
            project_id: "project-1".into(),
            profile_id: "profile-1".into(),
            profile_sha256: DIGEST.into(),
            expires_at_ms: 2_000,
            idempotency_key: "forge-tui-key".into(),
            client_instance_id: Some("instance-1".into()),
        },
    ));
    let mut output = Vec::new();
    write_pending_recovery(&state, &mut output).unwrap();
    let output = String::from_utf8(output).unwrap();
    let recovery = parse_recovery(&output);
    assert_eq!(
        recovery["schema_version"],
        "forge.remote-execution-consent-recovery/v1"
    );
    assert_eq!(recovery["operation"], "grant_execution_consent");
    assert_eq!(recovery["conversation_id"], "c-1");
    assert_eq!(recovery["expected_profile_sha256"], DIGEST);
    assert_eq!(recovery["idempotency_key"], "forge-tui-key");
    assert_eq!(recovery["client_instance_id"], "instance-1");
    assert!(!output.contains("test-token"));
    assert!(!output.contains("authorization"));
}

#[tokio::test]
async fn discard_pending_prints_revoke_recovery_and_clears_state() {
    let client = test_client("127.0.0.1:1".parse().unwrap());
    let mut state = selected_state();
    state.pending_execution_consent = Some(PendingExecutionConsent::Revoke(
        PendingExecutionConsentRevoke {
            grant_id: "grant-1".into(),
            idempotency_key: "forge-tui-key".into(),
        },
    ));
    let mut output = Vec::new();
    dispatch(&client, &mut state, "quit", &mut output).await;
    let exited = super::super::super::commands::dispatch_command(
        &client,
        &mut state,
        None,
        "quit --discard-pending",
        &mut output,
    )
    .await
    .unwrap();
    assert!(exited);
    assert!(state.pending_execution_consent.is_none());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("A write may have been accepted"));
    let recovery = parse_recovery(&output);
    assert_eq!(recovery["operation"], "revoke_execution_consent");
    assert_eq!(recovery["grant_id"], "grant-1");
    assert_eq!(recovery["idempotency_key"], "forge-tui-key");
}

#[tokio::test]
async fn consent_eof_prints_consent_recovery_before_exit() {
    let output = uncertain_revoke_recovery_output("").await;
    assert_revoke_recovery(&output);
}

#[tokio::test]
async fn oversized_input_prints_consent_recovery_before_exit() {
    let oversized = format!("{}\n", "x".repeat(256 * 1024 + 1));
    let output = uncertain_revoke_recovery_output(&oversized).await;
    assert!(output.contains("Input exceeds the 256 KiB limit."));
    assert_revoke_recovery(&output);
}

async fn uncertain_revoke_recovery_output(tail: &str) -> String {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || serve_uncertain_revoke(&listener));
    let input = format!("execution-consent-revoke grant-1\n{tail}");
    let client = test_client(address);
    let mut reader = Cursor::new(input);
    let mut writer = Vec::new();
    run_with_io(&client, &mut reader, &mut writer)
        .await
        .unwrap();
    server.join().unwrap();
    String::from_utf8(writer).unwrap()
}

fn serve_uncertain_revoke(listener: &TcpListener) {
    let (mut list, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations?limit=128 "));
    respond(
        &mut list,
        "200 OK",
        &json!({
            "conversations": [{
                "conversation": conversation_projection("c-1", "Shared"),
                "aggregate_version": 2
            }],
            "next_after_id": null,
            "has_more": false
        }),
    );
    let (mut revoke, request, _, body) = accept_request(listener);
    assert!(request.starts_with("DELETE /api/v1/execution-consents/grant-1 "));
    assert!(body.is_empty());
    respond(
        &mut revoke,
        "503 Service Unavailable",
        &json!({"code": "temporary"}),
    );
}

fn assert_revoke_recovery(output: &str) {
    let recovery = parse_recovery(output);
    assert_eq!(
        recovery["schema_version"],
        "forge.remote-execution-consent-recovery/v1"
    );
    assert_eq!(recovery["operation"], "revoke_execution_consent");
    assert_eq!(recovery["grant_id"], "grant-1");
    assert!(
        recovery["idempotency_key"]
            .as_str()
            .unwrap()
            .starts_with("forge-tui-")
    );
    assert!(!output.contains("test-token"));
}

fn parse_recovery(output: &str) -> Value {
    let json = output
        .lines()
        .find_map(|line| {
            line.split_once("Pending execution-consent recovery: ")
                .map(|(_, recovery)| recovery)
        })
        .unwrap_or_else(|| panic!("missing execution-consent recovery in {output:?}"));
    serde_json::from_str(json).unwrap()
}
