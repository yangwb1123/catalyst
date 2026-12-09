use super::*;

#[test]
fn canonical_decoder_rejects_framing_unknown_and_duplicate_fields() {
    let mut trailing = fixture_bytes().to_vec();
    trailing.push(b'\n');
    assert!(decode_proposal_bound_grant_request_closure(&trailing).is_err());

    let raw = String::from_utf8(fixture_bytes().to_vec()).unwrap();
    let unknown = raw.replacen(
        "{\"api_version\":",
        "{\"aaa_unknown\":false,\"api_version\":",
        1,
    );
    assert!(decode_proposal_bound_grant_request_closure(unknown.as_bytes()).is_err());
    let duplicate = raw.replacen(
        "{\"api_version\":",
        "{\"api_version\":\"duplicate\",\"api_version\":",
        1,
    );
    assert!(decode_proposal_bound_grant_request_closure(duplicate.as_bytes()).is_err());
}

#[test]
fn request_authority_fields_and_attestations_cannot_be_promoted() {
    let golden = fixture();
    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.authorization_decision = "authorized".into();
    assert!(seal_proposal_bound_grant_request(&request).is_err());

    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.grant_authentication_state = "authenticated".into();
    assert!(seal_proposal_bound_grant_request(&request).is_err());

    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.attestations.authorization_attestation = true;
    assert!(seal_proposal_bound_grant_request(&request).is_err());

    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.selected_option_id = "Bad Option".into();
    assert!(seal_proposal_bound_grant_request(&request).is_err());
}

#[test]
fn self_identities_times_and_request_bounds_fail_closed() {
    let golden = fixture();
    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id = format!("proposal-bound-grant-request-{}", "0".repeat(64));
    assert!(validate_proposal_bound_grant_request(&request).is_err());

    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.expires_at_unix_ms = request.requested_at_unix_ms + MAX_REQUEST_VALIDITY_MS + 1;
    assert!(seal_proposal_bound_grant_request(&request).is_err());

    let mut request = golden.proposal_bound_grant_request.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    request.idempotency_key = "short".into();
    assert!(seal_proposal_bound_grant_request(&request).is_err());
}

#[test]
fn preparse_rejects_oversize_width_strings_and_depth() {
    let array = format!("[{}]", vec!["null"; 257].join(","));
    let object = format!(
        "{{{}}}",
        (0..65)
            .map(|index| format!("\"a{index}\":null"))
            .collect::<Vec<_>>()
            .join(",")
    );
    let string = format!("\"{}\"", "x".repeat(16_385));
    let depth = format!("{}null{}", "[".repeat(19), "]".repeat(19));
    for invalid in [array, object, string, depth] {
        assert!(profile::precheck(invalid.as_bytes()).is_err());
    }
    let mut leaf = "{}".to_owned();
    for _ in 0..3 {
        leaf = format!("[{}]", vec![leaf.as_str(); 101].join(","));
    }
    let bomb = format!("{{\"a\":{leaf}}}");
    let error = profile::precheck(bomb.as_bytes()).unwrap_err();
    assert!(error.message.contains("aggregate nodes"));
}
