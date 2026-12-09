#![allow(clippy::unwrap_used)]

use std::{net::TcpListener, thread, time::Duration};

use serde_json::{Value, json};

use super::super::super::state::{PendingExecutionConsent, PendingExecutionConsentGrant};
use super::super::fixtures::{accept_request, respond, test_client};
use super::support::{DIGEST, dispatch, expiry, preview_response, selected_state};

#[tokio::test]
async fn refreshed_hidden_instance_blocks_grant_before_post() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let (initial_session, initial_resource) = instance_views("c-1");
    let (hidden_session, hidden_resource) = instance_views("other-conversation");
    let server = thread::spawn(move || {
        serve_hidden_projection(&listener, &hidden_session, &hidden_resource);
    });

    let client = test_client(address);
    let mut state = selected_state();
    state.client_instance_filter = Some("client-web-001".into());
    state.client_instance_session_view_observed = Some(initial_session);
    state.client_instance_resource_view_observed = Some(initial_resource);
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-preview",
        &mut output,
    )
    .await;
    dispatch(
        &client,
        &mut state,
        &format!(
            "execution-consent-grant --expires-at-ms {} --confirm-execution-profile",
            expiry()
        ),
        &mut output,
    )
    .await;
    server.join().unwrap();

    assert!(state.pending_execution_consent.is_some());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("is not declared for client instance"));
    assert!(output.contains("No mutation request was sent."));
}

#[tokio::test]
async fn retry_requires_original_instance_filter_before_network() {
    let client = test_client("127.0.0.1:1".parse().unwrap());
    let mut state = selected_state();
    state.pending_execution_consent = Some(PendingExecutionConsent::Grant(
        PendingExecutionConsentGrant {
            conversation_id: "c-1".into(),
            project_id: "project-1".into(),
            profile_id: "profile-reviewed-v1".into(),
            profile_sha256: DIGEST.into(),
            expires_at_ms: expiry(),
            idempotency_key: "forge-tui-key".into(),
            client_instance_id: Some("client-web-001".into()),
        },
    ));
    let mut output = Vec::new();
    dispatch(&client, &mut state, "retry", &mut output).await;
    assert!(state.pending_execution_consent.is_some());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("requires the original client-instance filter")
    );
}

#[tokio::test]
async fn projection_auth_failure_clears_view_but_retains_pending_recovery() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let (initial_session, initial_resource) = instance_views("c-1");
    let server = thread::spawn(move || {
        serve_preview(&listener);
        let (mut session, request, _, _) = accept_request(&listener);
        assert!(request.starts_with("GET /api/v1/client-instances/session-view "));
        respond(
            &mut session,
            "401 Unauthorized",
            &json!({"code": "unauthorized"}),
        );
    });
    let client = test_client(address);
    let mut state = selected_state();
    state.client_instance_filter = Some("client-web-001".into());
    state.client_instance_session_view_observed = Some(initial_session);
    state.client_instance_resource_view_observed = Some(initial_resource);
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-preview",
        &mut output,
    )
    .await;
    dispatch(
        &client,
        &mut state,
        &format!(
            "execution-consent-grant --expires-at-ms {} --confirm-execution-profile",
            expiry()
        ),
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.selected_id.is_none());
    assert!(state.pending_execution_consent.is_some());
    assert_eq!(
        state.client_instance_filter.as_deref(),
        Some("client-web-001")
    );
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("pending recovery metadata was retained")
    );
}

fn instance_views(conversation_id: &str) -> (Value, Value) {
    let mut session: Value = serde_json::from_str(include_str!(
        "../../../../../../docs/contracts/fixtures/forge-client-instance-session-view-v1.json"
    ))
    .unwrap();
    let mut resource: Value = serde_json::from_str(include_str!(
        "../../../../../../docs/contracts/fixtures/forge-client-instance-resource-view-v1.json"
    ))
    .unwrap();
    for view in [&mut session, &mut resource] {
        let instance = view["instances"]
            .as_array_mut()
            .unwrap()
            .iter_mut()
            .find(|instance| instance["instance_id"] == "client-web-001")
            .unwrap();
        instance["session_ids"] = json!([conversation_id]);
    }
    (session, resource)
}

fn serve_hidden_projection(listener: &TcpListener, session_view: &Value, resource_view: &Value) {
    let (mut preview, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations/c-1/execution-consents "));
    respond(&mut preview, "200 OK", &preview_response());
    let (mut session, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/client-instances/session-view "));
    respond(&mut session, "200 OK", session_view);
    let (mut resource, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/client-instances/resource-view "));
    respond(&mut resource, "200 OK", resource_view);
    thread::sleep(Duration::from_millis(100));
    assert!(matches!(
        listener.accept(),
        Err(error) if error.kind() == std::io::ErrorKind::WouldBlock
    ));
}

fn serve_preview(listener: &TcpListener) {
    let (mut preview, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations/c-1/execution-consents "));
    respond(&mut preview, "200 OK", &preview_response());
}
