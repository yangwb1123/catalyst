use serde_json::{Value, json};

use super::{AgentResponseSchemaConfig, AgentResponseSchemaError};

pub(super) fn object(properties: &Value) -> Value {
    let required = properties
        .as_object()
        .expect("fixture properties")
        .keys()
        .collect::<Vec<_>>();
    json!({"type":"object", "properties":properties,
        "required":required, "additionalProperties":false})
}

pub(super) fn config(schema: &Value) -> AgentResponseSchemaConfig {
    AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(schema).unwrap()).unwrap()
}

#[test]
fn release_schema_accepts_valid_unfenced_answers_in_any_field_order() {
    let declared = object(&json!({
        "package":{"type":"string"}, "target":{"type":"string"},
        "blockers":{"type":"array", "items":{"type":"string"}}
    }));
    let schema = config(&declared).validate().unwrap();
    assert_eq!(schema.schema(), &declared);
    for answer in [
        r#"{"package":"sample","target":"linux","blockers":["pending"]}"#,
        " {\n\"blockers\":[],\"target\":\"linux\",\"package\":\"sample\"} \n",
    ] {
        schema.validate_answer(answer).unwrap();
    }
}

#[test]
fn scalar_types_allow_json_numbers_without_comparison_or_rewriting() {
    let schema = config(&object(&json!({
        "text":{"type":"string"}, "flag":{"type":"boolean"},
        "empty":{"type":"null"}, "number":{"type":"number"}
    })))
    .validate()
    .unwrap();
    for number in ["0", "-0", "0.25", "1e100", "18446744073709551615"] {
        let answer =
            format!(r#"{{"text":"line\n[]{{}}","flag":true,"empty":null,"number":{number}}}"#);
        schema.validate_answer(&answer).unwrap();
    }
}

#[test]
fn numbers_never_coerce_strings_booleans_or_containers() {
    let schema = config(&object(&json!({"n":{"type":"number"}})))
        .validate()
        .unwrap();
    for value in [json!("1"), json!(true), Value::Null, json!([]), json!({})] {
        let answer = serde_json::to_string(&json!({"n":value})).unwrap();
        assert!(schema.validate_answer(&answer).is_err());
    }
}

#[test]
fn schema_file_whitespace_and_key_order_canonicalize_but_stored_bytes_must_match() {
    let raw = br#" { "required": ["x"], "properties": {"x": {"type":"string"}},
      "additionalProperties":false, "type":"object" } "#;
    let canonical = config(&object(&json!({"x":{"type":"string"}})));
    assert_eq!(
        AgentResponseSchemaConfig::from_schema_bytes(raw).unwrap(),
        canonical
    );
    let mut stored = canonical.clone();
    stored.schema_json.push(' ');
    assert_eq!(
        stored.validate().unwrap_err(),
        AgentResponseSchemaError::InvalidSchema
    );
    stored = canonical;
    stored.profile_version = 2;
    assert_eq!(
        stored.validate().unwrap_err(),
        AgentResponseSchemaError::InvalidSchema
    );
}

#[test]
fn configuration_fields_are_required_and_unknown_fields_are_rejected() {
    for value in [
        json!({"schema_json":"{}"}),
        json!({"profile_version":1}),
        json!({"profile_version":1,"schema_json":"{}","extra":"private"}),
    ] {
        assert!(serde_json::from_value::<AgentResponseSchemaConfig>(value).is_err());
    }
}

#[test]
fn schema_rejects_duplicate_keys_and_trailing_documents_at_every_depth() {
    let good = config(&object(&json!({"x":{"type":"string"}})));
    let duplicate = good
        .schema_json
        .replace(r#""type":"string""#, r#""type":"string","type":"string""#);
    let duplicated_property = good.schema_json.replace(
        r#""x":{"type":"string"}"#,
        r#""x":{"type":"string"},"x":{"type":"string"}"#,
    );
    for raw in [
        duplicate,
        duplicated_property,
        format!("{} {{}}", good.schema_json),
    ] {
        assert!(AgentResponseSchemaConfig::from_schema_bytes(raw.as_bytes()).is_err());
        let declaration = AgentResponseSchemaConfig {
            profile_version: 1,
            schema_json: raw,
        };
        assert!(declaration.validate().is_err());
    }
}

#[test]
fn unknown_keywords_and_types_never_become_ignored_constraints() {
    for keyword in [
        "$ref",
        "$defs",
        "$schema",
        "enum",
        "description",
        "format",
        "pattern",
        "default",
        "anyOf",
    ] {
        let mut schema = object(&json!({"x":{"type":"string"}}));
        schema["properties"]["x"][keyword] = json!("unreviewed");
        assert!(
            AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&schema).unwrap())
                .is_err()
        );
    }
    for invalid in [
        json!({"type":"integer"}),
        json!({"type":["string","null"]}),
        json!({"type":"array", "items":[]}),
        json!(true),
    ] {
        let schema = object(&json!({"x":invalid}));
        assert!(
            AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&schema).unwrap())
                .is_err()
        );
    }
    assert!(AgentResponseSchemaConfig::from_schema_bytes(br#"{"type":"string"}"#).is_err());
}

#[test]
fn object_requires_exact_closed_properties_and_all_required_names() {
    let original = object(&json!({"a":{"type":"string"},"b":{"type":"boolean"}}));
    for (field, replacement) in [
        ("additionalProperties", json!(true)),
        ("additionalProperties", json!({})),
        ("required", json!(["a"])),
        ("required", json!(["a", "a"])),
        ("required", json!(["a", "unknown"])),
        ("required", json!(["a", 7])),
    ] {
        let mut candidate = original.clone();
        candidate[field] = replacement;
        assert!(
            AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&candidate).unwrap())
                .is_err()
        );
    }
    for field in ["type", "properties", "required", "additionalProperties"] {
        let mut candidate = original.clone();
        candidate.as_object_mut().unwrap().remove(field);
        assert!(
            AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&candidate).unwrap())
                .is_err()
        );
    }
}

#[test]
fn final_answer_rejects_fences_duplicates_extra_fields_and_wrong_shapes() {
    let schema = config(&object(&json!({"x":{"type":"string"}})))
        .validate()
        .unwrap();
    for answer in [
        "```json\n{\"x\":\"v\"}\n```",
        "{\"x\":\"v\"} trailing",
        "{} {}",
        r#"{"x":"v","x":"v"}"#,
        r#"{"x":"v","extra":null}"#,
        "{}",
        r#"{"x":false}"#,
        "null",
        "[]",
        "NaN",
        "{\"x\":NaN}",
    ] {
        assert_eq!(
            schema.validate_answer(answer),
            Err(AgentResponseSchemaError::InvalidAnswer)
        );
    }
}

#[test]
fn nested_objects_and_arrays_are_checked_recursively() {
    let nested = object(&json!({"flag":{"type":"boolean"}}));
    let schema = config(&object(&json!({"rows":{"type":"array","items":nested}})))
        .validate()
        .unwrap();
    schema
        .validate_answer(r#"{"rows":[{"flag":false}]}"#)
        .unwrap();
    for answer in [
        r#"{"rows":[{}]}"#,
        r#"{"rows":[{"flag":null}]}"#,
        r#"{"rows":[{"flag":true,"flag":false}]}"#,
    ] {
        assert!(schema.validate_answer(answer).is_err());
    }
}

#[test]
fn error_display_never_contains_untrusted_json() {
    let sentinel = "private-schema-token";
    let error = AgentResponseSchemaConfig::from_schema_bytes(sentinel.as_bytes()).unwrap_err();
    assert_eq!(error.to_string(), "invalid_agent_response_schema");
    let schema = config(&object(&json!({}))).validate().unwrap();
    let error = schema.validate_answer(sentinel).unwrap_err();
    assert_eq!(error.to_string(), "invalid_agent_response_schema_answer");
}
