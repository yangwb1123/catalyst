use serde_json::{Value, json};

use super::{ExpectedRequest, spawn_mock_server};

const DIGEST: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

fn response() -> Value {
    json!({
        "conversation_id": "conversation-1",
        "project_id": "project-1",
        "profile_id": "profile-reviewed-v1",
        "profile_sha256": DIGEST,
        "maximum_ttl_ms": 2_592_000_000_u64
    })
}

fn grant_request() -> super::super::execution_consent_mutation::GrantExecutionConsentRequest {
    super::super::execution_consent_mutation::build_grant_request(
        "project-1",
        "profile-reviewed-v1",
        DIGEST,
        2_000_000,
    )
    .expect("valid grant request")
}

fn grant_response(replayed: bool) -> Value {
    json!({
        "grant": {
            "grant_id": "grant-1",
            "project_id": "project-1",
            "profile_id": "profile-reviewed-v1",
            "profile_sha256": DIGEST,
            "granted_at_ms": 1_000_000,
            "expires_at_ms": 2_000_000
        },
        "replayed": replayed
    })
}

fn revoke_response(replayed: bool) -> Value {
    json!({
        "revocation": {
            "event_id": "event-1",
            "grant_id": "grant-1",
            "revoked_at_ms": 1_500_000
        },
        "replayed": replayed
    })
}

#[tokio::test]
async fn execution_consent_preview_reads_exact_get_and_validates_binding() {
    let response = response();
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "GET /api/v1/conversations/conversation-1/execution-consents ",
        required_headers: &[],
        body_fields: Value::Null,
        response_status: "200 OK",
        response: response.clone(),
    }]);
    let returned = client
        .preview_execution_consent("conversation-1")
        .await
        .expect("execution-consent preview");
    super::super::execution_consent_preview::validate_response(&returned, "conversation-1")
        .expect("strict response");
    assert_eq!(returned, response);
    server.join().unwrap();
}

#[tokio::test]
async fn execution_consent_preview_rejects_foreign_or_unknown_response_fields() {
    let response = response();
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "GET /api/v1/conversations/conversation-1/execution-consents ",
        required_headers: &[],
        body_fields: Value::Null,
        response_status: "200 OK",
        response: {
            let mut value = response.clone();
            value["run_id"] = json!("foreign");
            value
        },
    }]);
    let error = client
        .preview_execution_consent("conversation-1")
        .await
        .expect_err("unknown response field must fail closed");
    assert!(error.to_string().contains("execution-consent preview"));
    server.join().unwrap();
}

#[tokio::test]
async fn execution_consent_grant_sends_exact_post_and_preserves_created_status() {
    let response = grant_response(false);
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "POST /api/v1/conversations/conversation-1/execution-consents ",
        required_headers: &["idempotency-key: grant-key\r\n"],
        body_fields: json!({
            "confirm_execution_profile": true,
            "expected_project_id": "project-1",
            "expected_profile_id": "profile-reviewed-v1",
            "expected_profile_sha256": DIGEST,
            "expires_at_ms": 2_000_000
        }),
        response_status: "201 Created",
        response: response.clone(),
    }]);
    let (status, returned) = client
        .grant_execution_consent("conversation-1", "grant-key", &grant_request())
        .await
        .expect("grant execution consent");
    assert_eq!(status, reqwest::StatusCode::CREATED);
    assert_eq!(returned, response);
    server.join().unwrap();
}

#[tokio::test]
async fn execution_consent_revoke_sends_delete_without_body() {
    let response = revoke_response(false);
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "DELETE /api/v1/execution-consents/grant-1 ",
        required_headers: &["idempotency-key: revoke-key\r\n"],
        body_fields: Value::Null,
        response_status: "200 OK",
        response: response.clone(),
    }]);
    let (status, returned) = client
        .revoke_execution_consent("grant-1", "revoke-key")
        .await
        .expect("revoke execution consent");
    assert_eq!(status, reqwest::StatusCode::OK);
    assert_eq!(returned, response);
    server.join().unwrap();
}

#[tokio::test]
async fn execution_consent_revoke_escapes_the_grant_path_segment() {
    let response = revoke_response(true);
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "DELETE /api/v1/execution-consents/grant%20id ",
        required_headers: &["idempotency-key: revoke-key\r\n"],
        body_fields: Value::Null,
        response_status: "200 OK",
        response,
    }]);
    client
        .revoke_execution_consent("grant id", "revoke-key")
        .await
        .expect("escaped revoke path");
    server.join().unwrap();
}

#[tokio::test]
async fn execution_consent_write_returns_first_transient_error_without_retrying() {
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "POST /api/v1/conversations/conversation-1/execution-consents ",
        required_headers: &["idempotency-key: grant-key\r\n"],
        body_fields: json!({"confirm_execution_profile": true}),
        response_status: "503 Service Unavailable",
        response: json!({"code": "backend_unavailable"}),
    }]);
    let error = client
        .grant_execution_consent("conversation-1", "grant-key", &grant_request())
        .await
        .expect_err("transient write failure must remain uncertain");
    assert_eq!(
        error.to_string(),
        "Forge API returned HTTP 503 (backend_unavailable)"
    );
    server.join().unwrap();
}
