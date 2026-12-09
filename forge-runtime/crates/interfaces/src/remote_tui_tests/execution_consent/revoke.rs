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

use serde_json::json;

use super::super::fixtures::{accept_request, respond, test_client};
use super::support::{dispatch, revoke_response, selected_state};

#[tokio::test]
async fn revoke_rejects_missing_or_invalid_grant_without_network() {
    let client = test_client("127.0.0.1:1".parse().unwrap());
    let mut state = selected_state();
    let mut output = Vec::new();
    dispatch(&client, &mut state, "execution-consent-revoke", &mut output).await;
    dispatch(
        &client,
        &mut state,
        "execution-consent-revoke bad/id",
        &mut output,
    )
    .await;
    assert!(state.pending_execution_consent.is_none());
    assert_eq!(
        String::from_utf8(output)
            .unwrap()
            .matches("Use execution-consent-revoke GRANT_ID.")
            .count(),
        2
    );
}

#[tokio::test]
async fn fresh_revoke_is_one_bodyless_delete() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || {
        let (mut stream, request, headers, body) = accept_request(&listener);
        assert!(request.starts_with("DELETE /api/v1/execution-consents/grant-1 "));
        assert!(headers.contains("idempotency-key: forge-tui-"));
        assert!(body.is_empty());
        respond(&mut stream, "200 OK", &revoke_response(false));
    });
    let client = test_client(address);
    let mut state = selected_state();
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-revoke grant-1",
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.pending_execution_consent.is_none());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("Execution consent revoked for grant \"grant-1\""));
    assert!(output.contains("did not create or start a Run"));
}

#[tokio::test]
async fn transient_revoke_retries_only_on_command_with_same_key_and_empty_body() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let requests = Arc::new(AtomicUsize::new(0));
    let server_requests = requests.clone();
    let server = thread::spawn(move || {
        let (mut first, request, headers, body) = accept_request(&listener);
        server_requests.fetch_add(1, Ordering::SeqCst);
        assert!(request.starts_with("DELETE /api/v1/execution-consents/grant-1 "));
        assert!(body.is_empty());
        let key = idempotency_key(&headers);
        respond(
            &mut first,
            "503 Service Unavailable",
            &json!({"retry": true}),
        );

        let (mut retry, request, retry_headers, retry_body) = accept_request(&listener);
        server_requests.fetch_add(1, Ordering::SeqCst);
        assert!(request.starts_with("DELETE /api/v1/execution-consents/grant-1 "));
        assert_eq!(idempotency_key(&retry_headers), key);
        assert!(retry_body.is_empty());
        respond(&mut retry, "200 OK", &revoke_response(true));
    });

    let client = test_client(address);
    let mut state = selected_state();
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-revoke grant-1",
        &mut output,
    )
    .await;
    thread::sleep(Duration::from_millis(50));
    assert_eq!(requests.load(Ordering::SeqCst), 1);
    assert!(state.pending_execution_consent.is_some());

    dispatch(&client, &mut state, "retry", &mut output).await;
    server.join().unwrap();
    assert_eq!(requests.load(Ordering::SeqCst), 2);
    assert!(state.pending_execution_consent.is_none());
    let output = String::from_utf8(output).unwrap();
    assert!(output.contains("replayed historical receipt"));
    assert!(output.contains("does not assert any current consent state"));
}

#[tokio::test]
async fn definitive_revoke_rejection_clears_pending_state() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || {
        let (mut stream, _, _, _) = accept_request(&listener);
        respond(&mut stream, "404 Not Found", &json!({"code": "not_found"}));
    });
    let client = test_client(address);
    let mut state = selected_state();
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-revoke grant-1",
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.pending_execution_consent.is_none());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("revoke was rejected")
    );
}

#[tokio::test]
async fn forbidden_revoke_clears_owner_view_and_pending_state() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || {
        let (mut stream, _, _, _) = accept_request(&listener);
        respond(&mut stream, "403 Forbidden", &json!({"code": "forbidden"}));
    });
    let client = test_client(address);
    let mut state = selected_state();
    let mut output = Vec::new();
    dispatch(
        &client,
        &mut state,
        "execution-consent-revoke grant-1",
        &mut output,
    )
    .await;
    server.join().unwrap();
    assert!(state.selected_id.is_none());
    assert!(state.pending_execution_consent.is_none());
    assert!(
        String::from_utf8(output)
            .unwrap()
            .contains("Local session view cleared")
    );
}

fn idempotency_key(headers: &str) -> String {
    headers
        .lines()
        .find_map(|line| line.strip_prefix("idempotency-key:"))
        .map(str::trim)
        .unwrap()
        .to_owned()
}
