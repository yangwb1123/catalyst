use super::*;

fn decode_fails(bytes: &[u8]) {
    assert!(decode_grant_request_set(bytes).is_err());
}

#[test]
fn exact_canonical_bytes_reject_whitespace_and_trailing_data() {
    let mut newline = fixture_bytes().to_vec();
    newline.push(b'\n');
    decode_fails(&newline);

    let pretty = serde_json::to_vec_pretty(&json_fixture()).unwrap();
    decode_fails(&pretty);

    let mut trailing = fixture_bytes().to_vec();
    trailing.extend_from_slice(b"null");
    decode_fails(&trailing);
}

#[test]
fn duplicate_and_unknown_fields_are_rejected() {
    let mut duplicate = br#"{"api_version":"forgeos.aadm.grant-request-set/v1","#.to_vec();
    duplicate.extend_from_slice(&fixture_bytes()[1..]);
    decode_fails(&duplicate);

    let mut unknown = json_fixture();
    unknown["unknown_field"] = serde_json::Value::Bool(false);
    let encoded = canonical_json(&unknown).unwrap();
    decode_fails(encoded.as_bytes());
}

#[test]
fn floats_and_non_int64_numbers_are_rejected() {
    let mut float = json_fixture();
    float["requested_at_unix_ms"] = serde_json::json!(1.5);
    let encoded = serde_json::to_vec(&float).unwrap();
    decode_fails(&encoded);

    let source = std::str::from_utf8(fixture_bytes()).unwrap();
    let oversized = source.replace(
        "\"requested_at_unix_ms\":1795000000000",
        "\"requested_at_unix_ms\":9223372036854775808",
    );
    assert_ne!(oversized.as_bytes(), fixture_bytes());
    decode_fails(oversized.as_bytes());
}

#[test]
fn invalid_utf8_and_forbidden_scalars_are_rejected() {
    decode_fails(&[b'{', b'"', b'a', b'"', b':', b'"', 0xff, b'"', b'}']);
    assert!(canonical_json(&serde_json::json!({"a": "line\nbreak"})).is_err());
    assert!(canonical_json(&serde_json::json!({"a": "\u{202e}"})).is_err());
}

#[test]
fn identity_requires_a_matching_domain_digest() {
    let mut nonblank = fixture();
    assert!(seal_grant_request_set(&nonblank).is_err());

    nonblank.request_set_sha256 = "0".repeat(64);
    nonblank.request_set_id = format!("grant-request-set-{}", nonblank.request_set_sha256);
    assert!(validate_grant_request_set(&nonblank).is_err());
}

#[test]
fn depth_width_array_and_string_bombs_are_rejected() {
    let depth = format!("{}null{}", "[".repeat(21), "]".repeat(21));
    decode_fails(depth.as_bytes());

    let fields = (0..65)
        .map(|index| format!("\"a{index}\":null"))
        .collect::<Vec<_>>()
        .join(",");
    decode_fails(format!("{{{fields}}}").as_bytes());

    let array = format!("[{}]", vec!["null"; 257].join(","));
    decode_fails(array.as_bytes());

    let string = format!("{{\"a\":\"{}\"}}", "x".repeat(16_385));
    decode_fails(string.as_bytes());
}

#[test]
fn aggregate_node_and_document_byte_bombs_are_rejected() {
    let mut nodes = String::with_capacity(5_000_016);
    nodes.push('[');
    for _ in 0..1_000_001 {
        nodes.push_str("null,");
    }
    nodes.push_str("null]");
    decode_fails(nodes.as_bytes());

    let bytes = vec![b' '; MAX_SET_BYTES + 1];
    decode_fails(&bytes);
}

#[test]
fn empty_input_and_invalid_root_type_are_rejected() {
    decode_fails(&[]);
    decode_fails(b"null");
    decode_fails(b"[]");
}
