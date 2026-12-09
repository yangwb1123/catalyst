use crate::runtime_domain::{ModelEvent, ModelFinishReason, ProviderError, ToolCall};
use serde_json::{Value, json};

use super::super::sse::SseDecoder;

const SECRET: &str = "arguments-done-fixture";

#[test]
fn official_arguments_done_without_name_uses_added_call_identity() {
    let mut decoder = SseDecoder::new(SECRET);
    let arguments = "{\"path\":\"README.md\"}";
    assert!(
        push(&mut decoder, &added("item-a", "call-a", "read_file"))
            .expect("added identity")
            .is_empty()
    );
    assert!(
        push(&mut decoder, &done("item-a", arguments))
            .expect("official arguments-done event omits name")
            .is_empty()
    );

    let events = push(
        &mut decoder,
        &completed(&[item("item-a", "call-a", "read_file", arguments)]),
    )
    .expect("matching terminal output");

    assert_eq!(
        calls(&events),
        vec![ToolCall {
            id: "call-a".into(),
            name: "read_file".into(),
            arguments: json!({"path": "README.md"}),
        }]
    );
    assert_eq!(
        events.last(),
        Some(&ModelEvent::Finished {
            reason: ModelFinishReason::ToolUse,
        })
    );
}

#[test]
fn interleaved_unnamed_done_events_keep_distinct_item_and_call_identities() {
    let specs = [
        ("item-a", "call-a", "read_file", "{\"path\":\"a.md\"}"),
        ("item-b", "call-b", "search_text", "{\"query\":\"b\"}"),
        ("item-c", "call-c", "read_file", "{\"path\":\"c.md\"}"),
    ];
    let mut decoder = SseDecoder::new(SECRET);
    for (id, call_id, name, _) in &specs {
        assert!(
            push(&mut decoder, &added(id, call_id, name))
                .expect("parallel identity")
                .is_empty()
        );
    }
    for index in [2, 0, 1] {
        assert!(
            push(&mut decoder, &done(specs[index].0, specs[index].3))
                .expect("out-of-order arguments")
                .is_empty()
        );
    }
    let output = [1, 2, 0].map(|index| {
        let (id, call_id, name, arguments) = specs[index];
        item(id, call_id, name, arguments)
    });
    let events = push(&mut decoder, &completed(&output)).expect("verified calls");
    let actual = calls(&events);

    assert_eq!(
        actual
            .iter()
            .map(|call| call.id.as_str())
            .collect::<Vec<_>>(),
        ["call-b", "call-c", "call-a"]
    );
    assert_eq!(
        actual
            .iter()
            .map(|call| call.name.as_str())
            .collect::<Vec<_>>(),
        ["search_text", "read_file", "read_file"]
    );
    assert_eq!(actual[0].arguments, json!({"query": "b"}));
    assert_eq!(actual[1].arguments, json!({"path": "c.md"}));
    assert_eq!(actual[2].arguments, json!({"path": "a.md"}));
}

#[test]
fn matching_legacy_done_name_remains_compatible() {
    let mut decoder = pending();
    let mut event = done("item-a", "{}");
    event["name"] = json!("read_file");
    assert!(
        push(&mut decoder, &event)
            .expect("matching optional name")
            .is_empty()
    );

    let events = push(
        &mut decoder,
        &completed(&[item("item-a", "call-a", "read_file", "{}")]),
    )
    .expect("legacy stream remains accepted");

    assert_eq!(calls(&events)[0].name, "read_file");
}

#[test]
fn changed_or_empty_legacy_done_name_is_rejected() {
    for name in ["search_text", ""] {
        let mut decoder = pending();
        let mut event = done("item-a", "{}");
        event["name"] = json!(name);

        let error = push(&mut decoder, &event).expect_err("name must match added item");

        assert_protocol_failure(&error);
        assert!(error.message.contains("function name changed"));
    }
}

#[test]
fn explicit_null_or_wrong_type_legacy_done_name_is_rejected() {
    for name in [Value::Null, json!(23), json!(true), json!([]), json!({})] {
        let mut decoder = pending();
        let mut event = done("item-a", "{}");
        event["name"] = name;

        let error = push(&mut decoder, &event).expect_err("present name must be a string");

        assert_protocol_failure(&error);
    }
}

#[test]
fn unnamed_done_cannot_borrow_another_items_identity() {
    let mut decoder = pending();

    let error =
        push(&mut decoder, &done("unknown-item", "{}")).expect_err("exact added item is required");

    assert_protocol_failure(&error);
    assert!(error.message.contains("lacked an output item"));
}

#[test]
fn duplicate_unnamed_done_is_rejected_before_any_tool_is_emitted() {
    let mut decoder = pending();
    assert!(
        push(&mut decoder, &done("item-a", "{}"))
            .expect("first completion")
            .is_empty()
    );

    let error =
        push(&mut decoder, &done("item-a", "{}")).expect_err("item completion cannot be repeated");

    assert_protocol_failure(&error);
    assert!(error.message.contains("lacked an output item"));
}

#[test]
fn unnamed_done_still_rejects_malformed_arguments() {
    for arguments in [Value::Null, json!({}), json!(7), json!("not-json")] {
        let mut decoder = pending();
        let mut event = done("item-a", "{}");
        event["arguments"] = arguments;

        let error = push(&mut decoder, &event).expect_err("valid encoded JSON required");

        assert_protocol_failure(&error);
    }
}

#[test]
fn unnamed_done_still_requires_terminal_name_arguments_and_identity_to_match() {
    for (field, replacement) in [
        ("name", "search_text"),
        ("arguments", "{\"path\":\"changed.md\"}"),
        ("id", "different-item"),
        ("call_id", "different-call"),
    ] {
        let mut decoder = pending();
        assert!(
            push(&mut decoder, &done("item-a", "{}"))
                .expect("arguments alone do not authorize a call")
                .is_empty()
        );
        let mut terminal_item = item("item-a", "call-a", "read_file", "{}");
        terminal_item[field] = json!(replacement);

        let error = push(&mut decoder, &completed(&[terminal_item]))
            .expect_err("terminal projection drift");

        assert_protocol_failure(&error);
        assert!(
            error
                .message
                .contains("did not match streamed assistant events")
        );
    }
}

fn pending() -> SseDecoder {
    let mut decoder = SseDecoder::new(SECRET);
    assert!(
        push(&mut decoder, &added("item-a", "call-a", "read_file"))
            .expect("added call identity")
            .is_empty()
    );
    decoder
}

fn added(id: &str, call_id: &str, name: &str) -> Value {
    json!({
        "type": "response.output_item.added",
        "item": {
            "type": "function_call", "id": id, "call_id": call_id, "name": name,
            "arguments": "", "status": "in_progress"
        }
    })
}

fn done(id: &str, arguments: &str) -> Value {
    // Official Responses SSE event: name belongs to the added function-call item.
    json!({
        "type": "response.function_call_arguments.done", "item_id": id,
        "output_index": 0, "sequence_number": 1, "arguments": arguments
    })
}

fn item(id: &str, call_id: &str, name: &str, arguments: &str) -> Value {
    json!({
        "type": "function_call", "id": id, "call_id": call_id,
        "name": name, "arguments": arguments, "status": "completed"
    })
}

fn completed(output: &[Value]) -> Value {
    json!({
        "type": "response.completed",
        "response": {"status": "completed", "output": output, "usage": null}
    })
}

fn push(decoder: &mut SseDecoder, event: &Value) -> Result<Vec<ModelEvent>, ProviderError> {
    decoder.push(
        format!(
            "event: {}\ndata: {event}\n\n",
            event["type"].as_str().unwrap()
        )
        .as_bytes(),
    )
}

fn calls(events: &[ModelEvent]) -> Vec<ToolCall> {
    events
        .iter()
        .filter_map(|event| match event {
            ModelEvent::ToolCall { call } => Some(call.clone()),
            _ => None,
        })
        .collect()
}

fn assert_protocol_failure(error: &ProviderError) {
    assert_eq!(error.code, "provider_protocol");
    assert!(!error.retryable);
}
