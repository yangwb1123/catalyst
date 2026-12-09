#![allow(clippy::unwrap_used)]

use std::{
    net::TcpListener,
    sync::{
        Arc,
        atomic::{AtomicUsize, Ordering},
    },
    thread,
    time::Duration,
};

use serde_json::{Value, json};

use super::super::fixtures::{accept_request, respond, test_client};
use super::support::{DIGEST, dispatch, expiry, grant_response, preview_response, selected_state};

#[tokio::test]
async fn grant_requires_preview_confirmation_and_exact_expiry_without_network() {
    let client = test_client("127.0.0.1:1".parse().unwrap());
    let mut state = selected_state();
    let mut output = Vec::new();

    dispatch(
        &client,
        &mut state,
        "execution-consent-grant --expires-at-ms 123 --confirm-execution-profile",
        &mut output,
    )
    .await;
    dispatch(
        &client,
        &mut state,
        "execution-consent-grant --expires-at-ms 1 --expires-at-ms 2 --confirm-execution-profile",
        &mut output,
    )
    .await;

    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("Run execution-consent-preview before granting consent."));
    assert!(output.contains("Use execution-consent-grant --expires-at-ms"));
    assert!(state.pending_execution_consent.is_none());
}

#[tokio::test]
async fn preview_then_grant_sends_one_exact_bound_post() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let server = thread::spawn(move || serve_fresh_grant(&listener, expires_at_ms));

    let client = test_client(address);
    let mut state = selected_state();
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
            "execution-consent-grant --expires-at-ms {expires_at_ms} --confirm-execution-profile"
        ),
        &mut output,
    )
    .await;
    server.join().unwrap();

    assert!(state.pending_execution_consent.is_none());
    assert!(state.execution_consent_preview.is_none());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("Execution consent granted as \"grant-1\"."));
    assert!(output.contains("did not create or start a Run"));
}

#[tokio::test]
async fn profile_conflict_is_one_post_and_requires_a_new_preview() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let server = thread::spawn(move || {
        serve_preview(&listener);
        let (mut stream, request, _, _) = accept_request(&listener);
        assert!(request.starts_with("POST /api/v1/conversations/c-1/execution-consents "));
        respond(
            &mut stream,
            "409 Conflict",
            &json!({"code": "execution_profile_drift"}),
        );
    });

    let client = test_client(address);
    let mut state = selected_state();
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
        &grant_command(expires_at_ms),
        &mut output,
    )
    .await;
    server.join().unwrap();

    assert!(state.pending_execution_consent.is_none());
    assert!(state.execution_consent_preview.is_none());
    dispatch(&client, &mut state, "retry", &mut output).await;
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("binding changed"));
    assert!(output.contains("no automatic retry was attempted"));
    assert!(output.contains("There is no unconfirmed write to retry."));
}

#[tokio::test]
async fn transient_grant_retries_only_on_command_with_identical_key_and_body() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let requests = Arc::new(AtomicUsize::new(0));
    let server_requests = requests.clone();
    let server = thread::spawn(move || {
        serve_transient_grant(&listener, expires_at_ms, &server_requests);
    });

    let client = test_client(address);
    let mut state = selected_state();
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
        &grant_command(expires_at_ms),
        &mut output,
    )
    .await;
    thread::sleep(Duration::from_millis(50));
    assert_eq!(requests.load(Ordering::SeqCst), 2);
    assert!(state.pending_execution_consent.is_some());

    dispatch(&client, &mut state, "retry", &mut output).await;
    server.join().unwrap();
    assert_eq!(requests.load(Ordering::SeqCst), 3);
    assert!(state.pending_execution_consent.is_none());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("outcome is unconfirmed"));
    assert!(output.contains("replayed historical receipt"));
    assert!(output.contains("does not prove that consent is currently active"));
}

#[tokio::test]
async fn invalid_success_receipt_keeps_same_key_recovery_pending() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let server = thread::spawn(move || {
        serve_preview(&listener);
        let (mut stream, _, _, _) = accept_request(&listener);
        let mut invalid = grant_response(expires_at_ms, false);
        invalid["unexpected"] = json!(true);
        respond(&mut stream, "201 Created", &invalid);
    });
    let client = test_client(address);
    let mut state = selected_state();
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
        &grant_command(expires_at_ms),
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.pending_execution_consent.is_some());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("outcome is unconfirmed")
    );
}

#[tokio::test]
async fn definitive_grant_rejection_clears_pending_but_keeps_preview() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let server = thread::spawn(move || {
        serve_preview(&listener);
        let (mut stream, _, _, _) = accept_request(&listener);
        respond(
            &mut stream,
            "422 Unprocessable Entity",
            &json!({"code": "invalid_expiry"}),
        );
    });
    let client = test_client(address);
    let mut state = selected_state();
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
        &grant_command(expires_at_ms),
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.pending_execution_consent.is_none());
    assert!(state.execution_consent_preview.is_some());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("grant was rejected")
    );
}

#[tokio::test]
async fn unauthorized_grant_clears_owner_view_and_pending_state() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let expires_at_ms = expiry();
    let server = thread::spawn(move || {
        serve_preview(&listener);
        let (mut stream, _, _, _) = accept_request(&listener);
        respond(
            &mut stream,
            "401 Unauthorized",
            &json!({"code": "unauthorized"}),
        );
    });
    let client = test_client(address);
    let mut state = selected_state();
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
        &grant_command(expires_at_ms),
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.selected_id.is_none());
    assert!(state.pending_execution_consent.is_none());
    assert!(state.execution_consent_preview.is_none());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("Local session view cleared")
    );
}

fn serve_preview(listener: &TcpListener) {
    let (mut stream, request, _, body) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations/c-1/execution-consents "));
    assert!(body.is_empty());
    respond(&mut stream, "200 OK", &preview_response());
}

fn serve_fresh_grant(listener: &TcpListener, expires_at_ms: u64) {
    serve_preview(listener);
    let (mut stream, request, headers, body) = accept_request(listener);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/execution-consents "));
    assert!(headers.contains("authorization: bearer test-token"));
    assert!(headers.contains("idempotency-key: forge-tui-"));
    assert_eq!(
        serde_json::from_slice::<Value>(&body).unwrap(),
        json!({
            "confirm_execution_profile": true,
            "expected_project_id": "project-1",
            "expected_profile_id": "profile-reviewed-v1",
            "expected_profile_sha256": DIGEST,
            "expires_at_ms": expires_at_ms
        })
    );
    respond(
        &mut stream,
        "201 Created",
        &grant_response(expires_at_ms, false),
    );
}

fn serve_transient_grant(listener: &TcpListener, expires_at_ms: u64, requests: &AtomicUsize) {
    serve_preview(listener);
    requests.fetch_add(1, Ordering::SeqCst);
    let (mut first, request, headers, body) = accept_request(listener);
    requests.fetch_add(1, Ordering::SeqCst);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/execution-consents "));
    let key = idempotency_key(&headers);
    respond(
        &mut first,
        "503 Service Unavailable",
        &json!({"retry": true}),
    );
    let (mut retry, request, retry_headers, retry_body) = accept_request(listener);
    requests.fetch_add(1, Ordering::SeqCst);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/execution-consents "));
    assert_eq!(idempotency_key(&retry_headers), key);
    assert_eq!(retry_body, body);
    respond(&mut retry, "200 OK", &grant_response(expires_at_ms, true));
}

fn grant_command(expires_at_ms: u64) -> String {
    format!("execution-consent-grant --expires-at-ms {expires_at_ms} --confirm-execution-profile")
}

fn idempotency_key(headers: &str) -> String {
    headers
        .lines()
        .find_map(|line| line.strip_prefix("idempotency-key:"))
        .map(str::trim)
        .unwrap()
        .to_owned()
}
