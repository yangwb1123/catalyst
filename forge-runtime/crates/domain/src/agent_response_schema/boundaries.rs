use serde_json::{Value, json};

use super::{
    AgentResponseSchemaConfig, MAX_AGENT_RESPONSE_ANSWER_BYTES, MAX_AGENT_RESPONSE_SCHEMA_BYTES,
    json::Limits,
    tests::{config, object},
};

fn array_chain(depth: usize) -> Value {
    let mut schema = json!({"type":"string"});
    for _ in 0..depth {
        schema = json!({"type":"array", "items":schema});
    }
    object(&json!({"v":schema}))
}

#[test]
fn schema_byte_limit_is_checked_before_json_decoding() {
    let base = config(&object(&json!({}))).schema_json;
    let mut exact = base.into_bytes();
    exact.resize(MAX_AGENT_RESPONSE_SCHEMA_BYTES, b' ');
    AgentResponseSchemaConfig::from_schema_bytes(&exact).unwrap();
    exact.push(0xff);
    assert!(AgentResponseSchemaConfig::from_schema_bytes(&exact).is_err());
}

#[test]
fn answer_byte_limit_accepts_boundary_and_rejects_the_next_byte() {
    let schema = config(&object(&json!({"x":{"type":"string"}})))
        .validate()
        .unwrap();
    let exact = format!(
        r#"{{"x":"{}"}}"#,
        "a".repeat(MAX_AGENT_RESPONSE_ANSWER_BYTES - 8)
    );
    assert_eq!(exact.len(), MAX_AGENT_RESPONSE_ANSWER_BYTES);
    schema.validate_answer(&exact).unwrap();
    assert!(schema.validate_answer(&(exact + " ")).is_err());
}

#[test]
fn logical_schema_depth_does_not_confuse_properties_containers_with_nodes() {
    let allowed = array_chain(6);
    config(&allowed).validate().unwrap();
    let forbidden = array_chain(7);
    assert!(
        AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&forbidden).unwrap())
            .is_err()
    );
    let schema = config(&allowed).validate().unwrap();
    let mut value = json!("brackets inside text: [[[]]]");
    for _ in 0..6 {
        value = json!([value]);
    }
    schema
        .validate_answer(&serde_json::to_string(&json!({"v":value})).unwrap())
        .unwrap();
}

#[test]
fn raw_json_depth_and_duplicate_keys_are_rejected_without_materializing_a_large_tree() {
    let too_deep = format!("{}0{}", "[".repeat(33), "]".repeat(33));
    assert!(super::json::decode(too_deep.as_bytes(), Limits::SCHEMA).is_err());
    let duplicate = br#"{"x":{"y":0,"y":1}}"#;
    assert!(super::json::decode(duplicate, Limits::ANSWER).is_err());
    let escaped = br#"{"x":"\\\"[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[["}"#;
    super::json::decode(escaped, Limits::ANSWER).unwrap();
}

#[test]
fn raw_schema_json_has_its_own_materialization_node_budget() {
    let mut rows = vec![vec![0; 255]; 4];
    rows[3].truncate(254);
    let exact = serde_json::to_vec(&rows).unwrap();
    super::json::decode(&exact, Limits::SCHEMA).unwrap();
    rows[3].push(0);
    assert!(super::json::decode(&serde_json::to_vec(&rows).unwrap(), Limits::SCHEMA).is_err());
}

#[test]
fn schema_node_budget_accepts_128_and_rejects_129() {
    let mut first = serde_json::Map::new();
    let mut second = serde_json::Map::new();
    for index in 0..63 {
        first.insert(format!("a{index}"), json!({"type":"string"}));
    }
    for index in 0..62 {
        second.insert(format!("b{index}"), json!({"type":"string"}));
    }
    let mut declared = object(
        &json!({"a":object(&Value::Object(first)),"b":object(&Value::Object(second.clone()))}),
    );
    config(&declared).validate().unwrap();
    second.insert("extra".into(), json!({"type":"string"}));
    declared["properties"]["b"] = object(&Value::Object(second));
    assert!(
        AgentResponseSchemaConfig::from_schema_bytes(&serde_json::to_vec(&declared).unwrap())
            .is_err()
    );
}

#[test]
fn object_and_array_collection_bounds_are_enforced() {
    let mut properties = serde_json::Map::new();
    for index in 0..64 {
        properties.insert(format!("p{index}"), json!({"type":"string"}));
    }
    config(&object(&Value::Object(properties.clone())))
        .validate()
        .unwrap();
    properties.insert("overflow".into(), json!({"type":"string"}));
    assert!(
        AgentResponseSchemaConfig::from_schema_bytes(
            &serde_json::to_vec(&object(&Value::Object(properties))).unwrap()
        )
        .is_err()
    );
    let schema = config(&object(
        &json!({"v":{"type":"array","items":{"type":"null"}}}),
    ))
    .validate()
    .unwrap();
    schema
        .validate_answer(&serde_json::to_string(&json!({"v":vec![Value::Null;256]})).unwrap())
        .unwrap();
    assert!(
        schema
            .validate_answer(&serde_json::to_string(&json!({"v":vec![Value::Null;257]})).unwrap())
            .is_err()
    );
}

#[test]
fn aggregate_answer_node_budget_is_independent_of_each_array_bound() {
    let schema = config(&object(&json!({"rows":{"type":"array","items":{
        "type":"array","items":{"type":"number"}}}})))
    .validate()
    .unwrap();
    let mut rows = vec![vec![0; 255]; 16];
    rows[15].truncate(253);
    let exact = serde_json::to_string(&json!({"rows":rows})).unwrap();
    schema.validate_answer(&exact).unwrap();
    rows[15].push(0);
    let over = serde_json::to_string(&json!({"rows":rows})).unwrap();
    assert!(schema.validate_answer(&over).is_err());
}

#[test]
fn output_depth_and_nonfinite_numbers_do_not_pass_shape_validation() {
    let schema = config(&array_chain(6)).validate().unwrap();
    let too_deep = format!("{{\"v\":{}\"x\"{}}}", "[".repeat(7), "]".repeat(7));
    assert!(schema.validate_answer(&too_deep).is_err());
    let number = config(&object(&json!({"n":{"type":"number"}})))
        .validate()
        .unwrap();
    for answer in [r#"{"n":NaN}"#, r#"{"n":Infinity}"#, r#"{"n":1e9999}"#] {
        assert!(number.validate_answer(answer).is_err());
    }
}
