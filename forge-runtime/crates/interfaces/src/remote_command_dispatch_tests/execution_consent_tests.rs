use super::*;

const CONSENT_DIGEST: &str = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

fn grant_command(conversation_id: &str) -> RemoteCommand {
    RemoteCommand::ExecutionConsentGrant {
        conversation_id: conversation_id.into(),
        expected_project_id: "project-001".into(),
        expected_profile_id: "profile-001".into(),
        expected_profile_sha256: CONSENT_DIGEST.into(),
        expires_at_ms: 2_000_000,
        instance_id: None,
        instance_view: None,
    }
}

fn grant_receipt(replayed: bool) -> Value {
    json!({
        "grant": {
            "grant_id": "grant-001",
            "project_id": "project-001",
            "profile_id": "profile-001",
            "profile_sha256": CONSENT_DIGEST,
            "granted_at_ms": 1_000_000,
            "expires_at_ms": 2_000_000
        },
        "replayed": replayed
    })
}

fn revoke_receipt(replayed: bool) -> Value {
    json!({
        "revocation": {
            "event_id": "event-001",
            "grant_id": "grant-001",
            "revoked_at_ms": 1_500_000
        },
        "replayed": replayed
    })
}

#[tokio::test]
async fn unfiltered_execution_consent_preview_keeps_the_exact_candidate_read() {
    let response = execution_consent_response();
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "GET /api/v1/conversations/conversation-001/execution-consents ",
        response_status: "200 OK",
        response: response.clone(),
    }]);
    let returned = execute_execution_consent_preview(&client, "conversation-001", None, None)
        .await
        .expect("unfiltered execution-consent preview");
    assert_eq!(returned, response);
    server.join().expect("mock server");
}

#[tokio::test]
async fn visible_instance_execution_consent_preview_reads_converged_pair_before_candidate_get() {
    let response = execution_consent_response();
    let (client, server) = spawn_mock_server(vec![
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/session-view ",
            response_status: "200 OK",
            response: session_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/resource-view ",
            response_status: "200 OK",
            response: resource_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/conversations/conversation-001/execution-consents ",
            response_status: "200 OK",
            response: response.clone(),
        },
    ]);
    let returned = execute_execution_consent_preview(
        &client,
        "conversation-001",
        Some("client-web-001"),
        None,
    )
    .await
    .expect("visible instance execution-consent preview");
    assert_eq!(returned, response);
    server.join().expect("mock server");
}

#[tokio::test]
async fn hidden_instance_execution_consent_preview_is_rejected_before_candidate_get() {
    let (client, server) = spawn_mock_server(vec![
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/session-view ",
            response_status: "200 OK",
            response: session_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/resource-view ",
            response_status: "200 OK",
            response: resource_view(),
        },
    ]);
    let error = execute_execution_consent_preview(
        &client,
        "conversation-002",
        Some("client-web-001"),
        None,
    )
    .await
    .expect_err("hidden Conversation must be rejected locally");
    assert!(
        error
            .to_string()
            .contains("no execution-consent request was sent")
    );
    server.join().expect("mock server");
}

#[tokio::test]
async fn drifted_instance_execution_consent_preview_is_rejected_before_candidate_get() {
    let mut drifted_resource = resource_view();
    drifted_resource["instances"][4]["observed_at_ms"] = json!(200_501);
    let (client, server) = spawn_mock_server(vec![
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/session-view ",
            response_status: "200 OK",
            response: session_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/resource-view ",
            response_status: "200 OK",
            response: drifted_resource,
        },
    ]);
    let error = execute_execution_consent_preview(
        &client,
        "conversation-001",
        Some("client-web-001"),
        None,
    )
    .await
    .expect_err("resource drift must block the candidate read");
    assert!(error.to_string().contains("did not converge"));
    server.join().expect("mock server");
}

#[tokio::test]
async fn local_instance_execution_consent_preview_uses_view_without_candidate_observations() {
    let response = execution_consent_response();
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "GET /api/v1/conversations/conversation-001/execution-consents ",
        response_status: "200 OK",
        response: response.clone(),
    }]);
    let returned = execute_execution_consent_preview(
        &client,
        "conversation-001",
        Some("client-web-001"),
        Some(&session_view_path()),
    )
    .await
    .expect("local view should permit visible execution-consent preview");
    assert_eq!(returned, response);
    server.join().expect("mock server");
}

#[tokio::test]
async fn execution_consent_grant_dispatches_one_strict_mutation() {
    let receipt = grant_receipt(false);
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "POST /api/v1/conversations/conversation-001/execution-consents ",
        response_status: "201 Created",
        response: receipt.clone(),
    }]);
    let returned = execute_execution_consent_mutation(
        &client,
        &grant_command("conversation-001"),
        Some("grant-key"),
    )
    .await
    .expect("grant execution consent");
    assert_eq!(returned, receipt);
    server.join().expect("mock server");
}

#[tokio::test]
async fn execution_consent_grant_rejects_missing_or_oversized_key_before_network() {
    for key in [None, Some("x".repeat(129))] {
        let (client, server) = spawn_mock_server(vec![]);
        let error = execute_execution_consent_mutation(
            &client,
            &grant_command("conversation-001"),
            key.as_deref(),
        )
        .await
        .expect_err("invalid key must stop before HTTP");
        assert!(error.to_string().contains("idempotency"));
        server.join().expect("empty mock server");
    }
}

#[tokio::test]
async fn invalid_consent_preflight_runs_before_client_or_saved_auth_resolution() {
    let oversized = "x".repeat(129);
    let error = execute_remote_command(&grant_command("conversation-001"), Some(&oversized))
        .await
        .expect_err("invalid key must fail before client construction");
    assert_eq!(
        error.to_string(),
        "execution-consent idempotency key exceeds 128 bytes"
    );

    let mut invalid_anchor = grant_command("conversation-001");
    let RemoteCommand::ExecutionConsentGrant {
        expected_project_id,
        ..
    } = &mut invalid_anchor
    else {
        unreachable!()
    };
    *expected_project_id = "bad/project".into();
    let error = execute_remote_command(&invalid_anchor, Some("grant-key"))
        .await
        .expect_err("invalid anchor must fail before client construction");
    assert!(error.to_string().contains("Project id is invalid"));
}

#[tokio::test]
async fn hidden_instance_execution_consent_grant_sends_no_post() {
    let (client, server) = spawn_mock_server(vec![
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/session-view ",
            response_status: "200 OK",
            response: session_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/resource-view ",
            response_status: "200 OK",
            response: resource_view(),
        },
    ]);
    let mut command = grant_command("conversation-002");
    let RemoteCommand::ExecutionConsentGrant { instance_id, .. } = &mut command else {
        unreachable!()
    };
    *instance_id = Some("client-web-001".into());
    let error = execute_execution_consent_mutation(&client, &command, Some("grant-key"))
        .await
        .expect_err("hidden Conversation must block grant");
    assert!(
        error
            .to_string()
            .contains("no execution-consent request was sent")
    );
    server.join().expect("mock server");
}

#[tokio::test]
async fn drifted_instance_execution_consent_grant_sends_no_post() {
    let mut drifted_resource = resource_view();
    drifted_resource["instances"][4]["observed_at_ms"] = json!(200_501);
    let (client, server) = spawn_mock_server(vec![
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/session-view ",
            response_status: "200 OK",
            response: session_view(),
        },
        ExpectedRequest {
            request_prefix: "GET /api/v1/client-instances/resource-view ",
            response_status: "200 OK",
            response: drifted_resource,
        },
    ]);
    let mut command = grant_command("conversation-001");
    let RemoteCommand::ExecutionConsentGrant { instance_id, .. } = &mut command else {
        unreachable!()
    };
    *instance_id = Some("client-web-001".into());
    let error = execute_execution_consent_mutation(&client, &command, Some("grant-key"))
        .await
        .expect_err("drifted projection must block grant");
    assert!(error.to_string().contains("did not converge"));
    server.join().expect("mock server");
}

#[tokio::test]
async fn execution_consent_grant_rejects_status_replay_mismatch() {
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "POST /api/v1/conversations/conversation-001/execution-consents ",
        response_status: "200 OK",
        response: grant_receipt(false),
    }]);
    let error = execute_execution_consent_mutation(
        &client,
        &grant_command("conversation-001"),
        Some("grant-key"),
    )
    .await
    .expect_err("fresh receipt with replay status must fail closed");
    assert!(
        error
            .to_string()
            .contains("invalid execution-consent grant receipt")
    );
    server.join().expect("mock server");
}

#[tokio::test]
async fn execution_consent_revoke_dispatches_exact_grant_binding() {
    let receipt = revoke_receipt(true);
    let (client, server) = spawn_mock_server(vec![ExpectedRequest {
        request_prefix: "DELETE /api/v1/execution-consents/grant-001 ",
        response_status: "200 OK",
        response: receipt.clone(),
    }]);
    let command = RemoteCommand::ExecutionConsentRevoke {
        grant_id: "grant-001".into(),
    };
    let returned = execute_execution_consent_mutation(&client, &command, Some("revoke-key"))
        .await
        .expect("revoke execution consent");
    assert_eq!(returned, receipt);
    server.join().expect("mock server");
}
