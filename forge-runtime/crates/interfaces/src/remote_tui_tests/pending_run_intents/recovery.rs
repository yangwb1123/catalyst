use std::io::Cursor;

use super::super::run_with_io;
use super::*;

async fn uncertain_recovery_output(tail: &str) -> String {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || serve_uncertain_submission(&listener));
    let input = format!("run-intents submit private intent body\n{tail}");
    let client = test_client(address);
    let mut reader = Cursor::new(input);
    let mut writer = Vec::new();
    run_with_io(&client, &mut reader, &mut writer)
        .await
        .unwrap();
    server.join().unwrap();
    String::from_utf8(writer).unwrap()
}

fn serve_uncertain_submission(listener: &TcpListener) {
    let (mut list, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations?limit=128 "));
    respond(&mut list, "200 OK", &conversation_page());
    let (mut submit, request, headers, body) = accept_request(listener);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/run-intents "));
    assert!(headers.contains("idempotency-key: forge-tui-"));
    let request: Value = serde_json::from_slice(&body).unwrap();
    assert_eq!(request["content"], "private intent body");
    assert_eq!(request["expected_version"], 7);
    respond(
        &mut submit,
        "503 Service Unavailable",
        &json!({"code": "temporarily_unavailable"}),
    );
}

fn conversation_page() -> Value {
    json!({
        "conversations": [{
            "conversation": conversation_projection("c-1", "Shared"),
            "aggregate_version": 7
        }],
        "next_after_id": null,
        "has_more": false
    })
}

fn assert_recovery(output: &str) {
    assert!(output.contains("Pending write recovery:"), "{output}");
    assert!(output.contains("\"schema_version\":\"forge.pending-run-intent-recovery/v1\""));
    assert!(output.contains("\"operation\":\"submit_pending_run_intent\""));
    assert!(output.contains("\"conversation_id\":\"c-1\""));
    assert!(output.contains("\"expected_version\":7"));
    assert!(output.contains("\"idempotency_key\":\"forge-tui-"));
    assert!(!output.contains("private intent body"));
}

#[tokio::test]
async fn pending_run_intent_eof_prints_dedicated_recovery_without_body() {
    let output = uncertain_recovery_output("").await;
    assert_recovery(&output);
}

#[tokio::test]
async fn pending_run_intent_discard_prints_dedicated_recovery_without_body() {
    let output = uncertain_recovery_output("quit --discard-pending\n").await;
    assert_recovery(&output);
}

#[tokio::test]
async fn oversized_input_prints_pending_run_intent_recovery_without_body() {
    let oversized = format!("{}\n", "x".repeat(256 * 1024 + 1));
    let output = uncertain_recovery_output(&oversized).await;
    assert!(output.contains("Input exceeds the 256 KiB limit."));
    assert_recovery(&output);
}

#[tokio::test]
async fn explicit_retry_reuses_pending_run_intent_key_version_and_body() {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let address = listener.local_addr().unwrap();
    let server = thread::spawn(move || serve_uncertain_retry(&listener));
    let client = test_client(address);
    let mut reader = Cursor::new("run-intents submit retry body\nretry\nquit\n");
    let mut writer = Vec::new();
    run_with_io(&client, &mut reader, &mut writer)
        .await
        .unwrap();
    let (first_headers, first_body, second_headers, second_body) = server.join().unwrap();
    assert_eq!(first_body, second_body);
    assert_eq!(
        idempotency_header(&first_headers),
        idempotency_header(&second_headers)
    );
    let output = String::from_utf8(writer).unwrap();
    assert!(output.contains("Enter retry to reuse the same version and idempotency key."));
    assert!(output.contains("Pending Run-intent \"intent-1\" stored. No Run was started."));
}

fn serve_uncertain_retry(listener: &TcpListener) -> (String, Vec<u8>, String, Vec<u8>) {
    let (mut list, _, _, _) = accept_request(listener);
    respond(&mut list, "200 OK", &conversation_page());
    let (mut first, request, first_headers, first_body) = accept_request(listener);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/run-intents "));
    respond(
        &mut first,
        "503 Service Unavailable",
        &json!({"code": "temporarily_unavailable"}),
    );
    let (mut second, request, second_headers, second_body) = accept_request(listener);
    assert!(request.starts_with("POST /api/v1/conversations/c-1/run-intents "));
    respond(&mut second, "200 OK", &replayed_response());
    let (mut history, request, _, _) = accept_request(listener);
    assert!(request.starts_with("GET /api/v1/conversations/c-1/prompts?limit=128 "));
    respond(
        &mut history,
        "200 OK",
        &json!({"conversation_id": "c-1", "prompts": [], "has_more": false}),
    );
    (first_headers, first_body, second_headers, second_body)
}

fn replayed_response() -> Value {
    json!({
        "prompt": {
            "id": "prompt-1", "conversation_id": "c-1", "role": "user",
            "content": "retry body", "created_at_ms": 30
        },
        "intent": {
            "intent_id": "intent-1", "conversation_id": "c-1", "prompt_id": "prompt-1",
            "project_id": "project-1", "profile_id": "profile-1", "submitted_at_ms": 30,
            "aggregate_version": 8, "latest_sequence": 1, "status": "pending"
        },
        "initial_event": {
            "event_id": "event-1", "seq": 1, "emitted_at_ms": 30, "type": "submitted"
        },
        "replayed": true
    })
}

fn idempotency_header(headers: &str) -> &str {
    headers
        .lines()
        .find(|line| line.starts_with("idempotency-key:"))
        .unwrap()
}
