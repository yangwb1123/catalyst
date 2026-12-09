use super::*;

const FIXTURE: &[u8] =
    include_bytes!("../../../../../../docs/contracts/fixtures/grant-request-set-v1.json");

fn fixture_bytes() -> &'static [u8] {
    FIXTURE
}

fn fixture() -> GrantRequestSet {
    decode_grant_request_set(fixture_bytes()).expect("decode GrantRequestSet fixture")
}

fn unsealed() -> GrantRequestSet {
    let mut value = fixture();
    value.request_set_id.clear();
    value.request_set_sha256.clear();
    value
}

fn assert_unsealable(value: GrantRequestSet) {
    let mut value = value;
    value.request_set_id.clear();
    value.request_set_sha256.clear();
    assert!(seal_grant_request_set(&value).is_err());
}

fn json_fixture() -> serde_json::Value {
    serde_json::from_slice(fixture_bytes()).expect("parse fixture JSON")
}

fn typed_unsealed(mut value: serde_json::Value) -> GrantRequestSet {
    value["request_set_id"] = serde_json::Value::String(String::new());
    value["request_set_sha256"] = serde_json::Value::String(String::new());
    serde_json::from_value(value).expect("deserialize mutated GrantRequestSet")
}

mod contract;
mod relations;
mod strict;
