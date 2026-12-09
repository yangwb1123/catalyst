use serde_json::{Map, Value, json};
use std::sync::Mutex;

use super::*;

static LARGE_BOUNDARY_LOCK: Mutex<()> = Mutex::new(());

#[derive(serde::Serialize)]
struct ReverseKeys {
    z_key: i64,
    a_key: i64,
}

#[test]
fn canonical_encoder_sorts_object_keys_by_utf8_bytes() {
    let value = ReverseKeys { z_key: 2, a_key: 1 };
    assert_eq!(canonical_json(&value).unwrap(), r#"{"a_key":1,"z_key":2}"#);
}

#[test]
fn wrapper_depth_eighteen_is_accepted_and_nineteen_is_rejected() {
    assert!(canonical_json(&nested_value(18)).is_ok());
    assert!(canonical_json(&nested_value(19)).is_err());
}

#[test]
fn floats_and_signed_int64_overflow_are_rejected() {
    assert!(canonical_json(&json!(1.5)).is_err());
    assert!(canonical_json(&((i64::MAX as u64) + 1)).is_err());
    assert!(canonical_json(&i64::MIN).is_ok());
    assert!(canonical_json(&i64::MAX).is_ok());
}

#[test]
fn object_array_and_string_n_plus_one_are_rejected() {
    assert!(canonical_json(&object_with_fields(64)).is_ok());
    assert!(canonical_json(&object_with_fields(65)).is_err());
    assert!(canonical_json(&vec![false; 256]).is_ok());
    assert!(canonical_json(&vec![false; 257]).is_err());
    assert!(canonical_json(&"a".repeat(16_384)).is_ok());
    assert!(canonical_json(&"a".repeat(16_385)).is_err());
}

#[test]
fn invalid_utf8_and_forbidden_unicode_are_rejected() {
    assert!(decode_authorized_transaction_spec_projection_closure(&[0xff]).is_err());
    assert!(canonical_json(&"unsafe\u{202e}text").is_err());
}

#[test]
fn public_decoders_reject_byte_ceiling_n_plus_one_before_parsing() {
    let _guard = LARGE_BOUNDARY_LOCK.lock().unwrap();
    let golden = fixture();
    let projection = vec![b' '; MAX_PROJECTION_BYTES + 1];
    assert!(
        decode_authorized_transaction_spec_unsigned_projection(
            &projection,
            &golden.transaction,
            &golden.capability_grant,
            &golden.approval_records,
        )
        .is_err()
    );
    drop(projection);
    let closure = vec![b' '; MAX_CLOSURE_BYTES + 1];
    assert!(decode_authorized_transaction_spec_projection_closure(&closure).is_err());
}

#[test]
fn projection_and_action_canonical_byte_ceiling_is_exact() {
    let _guard = LARGE_BOUNDARY_LOCK.lock().unwrap();
    assert_eq!(MAX_PROJECTION_BYTES, MAX_REQUESTED_ACTION_BYTES);
    let maximum = "x".repeat(16_384);
    let tail = "x".repeat(15_997);
    let accepted = nested_shared_strings(&maximum, &tail, 1, 128);
    assert_eq!(
        wire::premeasure(&accepted, MAX_PROJECTION_BYTES).unwrap(),
        MAX_PROJECTION_BYTES
    );
    let encoded = wire::canonical_with_max(&accepted, MAX_PROJECTION_BYTES).unwrap();
    assert_eq!(encoded.len(), MAX_PROJECTION_BYTES);
    let longer = "x".repeat(15_998);
    let rejected = nested_shared_strings(&maximum, &longer, 1, 128);
    assert!(wire::premeasure(&rejected, MAX_REQUESTED_ACTION_BYTES).is_err());
    assert!(wire::canonical_with_max(&rejected, MAX_PROJECTION_BYTES).is_err());
}

#[test]
fn closure_canonical_byte_ceiling_is_exact() {
    let _guard = LARGE_BOUNDARY_LOCK.lock().unwrap();
    let maximum = "x".repeat(16_384);
    let tail = "x".repeat(8_683);
    let accepted = nested_shared_strings(&maximum, &tail, 10, 256);
    assert_eq!(
        wire::premeasure(&accepted, MAX_CLOSURE_BYTES).unwrap(),
        MAX_CLOSURE_BYTES
    );
    let encoded = canonical_json(&accepted).unwrap();
    assert_eq!(encoded.len(), MAX_CLOSURE_BYTES);
    drop(encoded);
    let longer = "x".repeat(8_684);
    let rejected = nested_shared_strings(&maximum, &longer, 10, 256);
    assert!(wire::premeasure(&rejected, MAX_CLOSURE_BYTES).is_err());
    assert!(canonical_json(&rejected).is_err());
}

fn nested_value(depth: usize) -> Value {
    let mut value = Value::Null;
    for _ in 1..depth {
        value = Value::Array(vec![value]);
    }
    value
}

fn object_with_fields(count: usize) -> Value {
    let fields = (0..count)
        .map(|index| (format!("field_{index}"), Value::Null))
        .collect::<Map<_, _>>();
    Value::Object(fields)
}

fn nested_shared_strings<'a>(
    maximum: &'a str,
    tail: &'a str,
    rows: usize,
    columns: usize,
) -> Vec<Vec<&'a str>> {
    let mut value = vec![vec![maximum; columns]; rows];
    value[rows - 1][columns - 1] = tail;
    value
}
