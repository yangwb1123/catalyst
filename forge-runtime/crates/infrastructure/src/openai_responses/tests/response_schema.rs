use crate::runtime_domain::{
    AgentResponseSchemaConfig, Cancellation, Message, ModelEvent, ModelFinishReason, ModelProvider,
    ModelRequest, PreparedModelProvider, PreparedModelRequest, ProviderError,
};
use futures_util::StreamExt;
use serde_json::{Value, json};
use wiremock::{
    Mock, MockServer, ResponseTemplate,
    matchers::{method, path},
};

use super::{
    OpenAiResponsesProvider,
    request::canonical_json_bytes,
    response_fixtures::{function_stream, text_stream},
};

const SECRET: &str = "sk-response-schema-test";
const GOLDEN: &[u8] = br#"{"include":["reasoning.encrypted_content"],"input":[{"content":"go","role":"user","type":"message"}],"instructions":"system","max_output_tokens":1024,"model":"test-model","store":false,"stream":true,"tools":[]}"#;

#[test]
fn constructors_preserve_the_default_canonical_request_and_static_codec() {
    let official = OpenAiResponsesProvider::new("https://api.openai.com/v1", "test-model", SECRET)
        .expect("official provider");
    let self_hosted =
        OpenAiResponsesProvider::new_self_hosted("http://127.0.0.1:4001/v1", "test-model", SECRET)
            .expect("self-hosted provider");
    for provider in [official, self_hosted] {
        assert_eq!(
            provider.prepare_request(request()).expect("default").body(),
            GOLDEN
        );
    }
    assert_eq!(
        OpenAiResponsesProvider::encode_request_bytes("test-model", &request())
            .expect("static codec"),
        GOLDEN,
    );
    OpenAiResponsesProvider::validate_exact_request_bytes("test-model", &request(), GOLDEN)
        .expect("static exact codec");
}

#[test]
fn profile_configuration_is_validated_and_owned_before_preparation() {
    let mut config = config();
    let provider = official_provider()
        .with_response_schema(&config)
        .expect("schema provider");
    config.profile_version = 2;
    config.schema_json = "untrusted replacement".into();

    let prepared = provider
        .prepare_request(request())
        .expect("prepared schema");
    let mut expected: Value = serde_json::from_slice(GOLDEN).expect("default golden");
    expected["text"] = expected_text();

    assert_eq!(
        prepared.body(),
        canonical_json_bytes(expected).expect("canonical")
    );
}

#[tokio::test]
async fn unknown_version_or_invalid_schema_has_a_fixed_configuration_error_before_http() {
    let server = MockServer::start().await;
    let mut invalid_version = config();
    invalid_version.profile_version = 2;
    let mut invalid_schema = config();
    invalid_schema.schema_json = "private schema content".into();
    let mut invalid_profile = config();
    invalid_profile.schema_json = json!({"type": "string"}).to_string();
    let mut noncanonical_schema = config();
    noncanonical_schema.schema_json.push('\n');

    for invalid in [
        invalid_version,
        invalid_schema,
        invalid_profile,
        noncanonical_schema,
    ] {
        let error = loopback_provider(&server)
            .with_response_schema(&invalid)
            .err()
            .expect("invalid schema configuration");
        assert_eq!(error.code, "invalid_provider_config");
        assert_eq!(
            error.message,
            "agent response schema configuration is invalid"
        );
        assert!(!error.retryable);
    }
    assert!(
        server
            .received_requests()
            .await
            .expect("recorded requests")
            .is_empty()
    );
}

#[tokio::test]
async fn opted_in_dispatch_sends_the_exact_strict_json_schema_format() {
    let server = MockServer::start().await;
    mount_stream(&server, text_stream()).await;
    let provider = schema_provider(&server);
    let prepared = provider.prepare_request(request()).expect("schema request");
    let exact = prepared.body().to_vec();

    let events = provider.stream_prepared(prepared).collect::<Vec<_>>().await;

    assert!(events.iter().all(Result::is_ok));
    let requests = server.received_requests().await.expect("recorded request");
    assert_eq!(requests.len(), 1);
    assert_eq!(requests[0].body, exact);
    let body: Value = serde_json::from_slice(&requests[0].body).expect("request JSON");
    assert_eq!(body["text"], expected_text());
    assert_eq!(body["store"], false);
    assert_eq!(body["stream"], true);
}

#[tokio::test]
async fn prepared_schema_must_match_the_entire_configured_text_before_any_http() {
    let server = MockServer::start().await;
    let provider = schema_provider(&server);
    let prepared = provider.prepare_request(request()).expect("schema request");
    let original: Value = serde_json::from_slice(prepared.body()).expect("prepared JSON");

    for body in tampered_bodies(&original) {
        let error = prepared_error(&provider, canonical_json_bytes(body).expect("canonical")).await;
        assert_eq!(error.code, "provider_protocol");
        assert_eq!(
            error.message,
            "prepared request response schema does not match the configured profile"
        );
        assert!(!error.retryable);
    }
    assert!(
        server
            .received_requests()
            .await
            .expect("recorded requests")
            .is_empty()
    );
}

#[tokio::test]
async fn unsupported_format_is_one_http_failure_without_fallback_or_retry() {
    for status in [400, 422] {
        assert_unsupported_format_failure(status).await;
    }
}

async fn assert_unsupported_format_failure(status: u16) {
    let server = MockServer::start().await;
    Mock::given(method("POST"))
        .and(path("/v1/responses"))
        .respond_with(ResponseTemplate::new(status).set_body_json(json!({
            "error": {"message": "unsupported text.format json_schema"}
        })))
        .expect(1)
        .mount(&server)
        .await;

    let events = schema_provider(&server)
        .stream(request())
        .collect::<Vec<_>>()
        .await;

    assert_eq!(events.len(), 1);
    let error = events[0]
        .as_ref()
        .expect_err("unsupported format must fail");
    assert_eq!(error.code, format!("http_{status}"));
    assert!(!error.retryable);
    let requests = server.received_requests().await.expect("recorded request");
    assert_eq!(requests.len(), 1);
    let body: Value = serde_json::from_slice(&requests[0].body).expect("request JSON");
    assert_eq!(body["text"], expected_text());
}

#[tokio::test]
async fn schema_profile_preserves_tool_use_turns() {
    let server = MockServer::start().await;
    mount_stream(&server, function_stream()).await;

    let events = schema_provider(&server)
        .stream(request())
        .collect::<Vec<_>>()
        .await;

    assert!(events.iter().all(Result::is_ok));
    assert!(
        events
            .iter()
            .any(|event| matches!(event, Ok(ModelEvent::ToolCall { .. })))
    );
    assert_eq!(
        events
            .last()
            .expect("terminal event")
            .as_ref()
            .expect("valid terminal"),
        &ModelEvent::Finished {
            reason: ModelFinishReason::ToolUse
        }
    );
}

#[tokio::test]
async fn generic_provider_leaves_final_answer_validation_to_the_agent_application() {
    let server = MockServer::start().await;
    mount_stream(&server, text_stream()).await;

    let events = schema_provider(&server)
        .stream(request())
        .collect::<Vec<_>>()
        .await;

    assert!(events.iter().all(Result::is_ok));
    assert_eq!(
        events
            .last()
            .expect("terminal event")
            .as_ref()
            .expect("valid terminal"),
        &ModelEvent::Finished {
            reason: ModelFinishReason::Completed
        }
    );
    assert!(events.iter().any(|event| matches!(event,
        Ok(ModelEvent::TextDelta { delta }) if delta == "hello ")));
}

fn config() -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig {
        profile_version: 1,
        schema_json: json!({
            "type": "object",
            "properties": {"answer": {"type": "string"}},
            "required": ["answer"],
            "additionalProperties": false,
        })
        .to_string(),
    }
}

fn expected_text() -> Value {
    json!({"format": {
        "type": "json_schema", "name": "forge_agent_result", "strict": true,
        "schema": serde_json::from_str::<Value>(&config().schema_json).expect("schema JSON")
    }})
}

fn request() -> ModelRequest {
    ModelRequest {
        system_prompt: "system".into(),
        messages: vec![Message::User { text: "go".into() }],
        tools: Vec::new(),
        max_output_tokens: 1_024,
        cancellation: Cancellation::default(),
    }
}

fn official_provider() -> OpenAiResponsesProvider {
    OpenAiResponsesProvider::new("https://api.openai.com/v1", "test-model", SECRET)
        .expect("official provider")
}

fn schema_provider(server: &MockServer) -> OpenAiResponsesProvider {
    loopback_provider(server)
        .with_response_schema(&config())
        .expect("schema provider")
}

fn loopback_provider(server: &MockServer) -> OpenAiResponsesProvider {
    OpenAiResponsesProvider::new_insecure_for_test(
        format!("{}/v1", server.uri()),
        "test-model",
        SECRET,
    )
    .expect("loopback provider")
}

fn tampered_bodies(original: &Value) -> Vec<Value> {
    let mut missing = original.clone();
    missing
        .as_object_mut()
        .expect("request object")
        .remove("text");
    let mut missing_schema = original.clone();
    missing_schema["text"]["format"]
        .as_object_mut()
        .expect("format object")
        .remove("schema");
    let mut changed_schema = original.clone();
    changed_schema["text"]["format"]["schema"]["properties"]["answer"]["type"] = json!("integer");
    let mut extra_text = original.clone();
    extra_text["text"]["verbosity"] = json!("low");
    let mut extra_format = original.clone();
    extra_format["text"]["format"]["extra"] = json!(true);
    let mut loose = original.clone();
    loose["text"]["format"]["strict"] = json!(false);
    let mut name = original.clone();
    name["text"]["format"]["name"] = json!("other");
    let mut format_type = original.clone();
    format_type["text"]["format"]["type"] = json!("json_object");
    let mut extra_schema = original.clone();
    extra_schema["text"]["format"]["schema"]["description"] = json!("changed schema");
    vec![
        missing,
        missing_schema,
        changed_schema,
        extra_text,
        extra_format,
        loose,
        name,
        format_type,
        extra_schema,
    ]
}

async fn prepared_error(provider: &OpenAiResponsesProvider, body: Vec<u8>) -> ProviderError {
    let prepared = PreparedModelRequest::new(body, Cancellation::default());
    let events = provider.stream_prepared(prepared).collect::<Vec<_>>().await;
    assert_eq!(events.len(), 1);
    events[0]
        .as_ref()
        .expect_err("prepared schema must fail")
        .clone()
}

async fn mount_stream(server: &MockServer, body: &str) {
    Mock::given(method("POST"))
        .and(path("/v1/responses"))
        .respond_with(ResponseTemplate::new(200).set_body_raw(body, "text/event-stream"))
        .expect(1)
        .mount(server)
        .await;
}
