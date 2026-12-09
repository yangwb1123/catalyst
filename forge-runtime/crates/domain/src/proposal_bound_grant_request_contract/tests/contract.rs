use sha2::{Digest, Sha256};

use super::*;

#[test]
fn golden_round_trips_and_all_domain_digests_match_python() {
    let golden = fixture();
    assert_eq!(fixture_bytes().len(), 22_949);
    assert_eq!(
        format!("{:x}", Sha256::digest(fixture_bytes())),
        "75c3f28c91ea30d6f988bdc4576dddb3d9a99c42a718f1343fd1075bc8b73074"
    );
    assert_eq!(
        golden.proposal_bound_grant_request.request_sha256,
        "d296fce4a48d648215a24abee45bfb7a04d73f509a0825ff8a9083d7de1278ac"
    );
    assert_eq!(
        golden.closure_sha256,
        "367427204e6198ac9b47900432055d85cfe2b0a9820420f140a88ae3c9d90b14"
    );
    assert_eq!(
        golden.grant_envelope_sha256,
        "3b7ecf4c87697400a860a61595e9404fdfa487b61ad1843155b39468615c67f9"
    );
    assert_eq!(
        golden.approval_envelope_sha256s,
        ["3e302cddb2bbf27b16a6f7aa26f6bd5579d4e71ddde7aac1afa9b1f2b240e721"]
    );

    let decoded = decode_proposal_bound_grant_request_closure(fixture_bytes())
        .expect("decode golden closure");
    assert_eq!(decoded, golden);
    assert_eq!(canonical_json(&golden).unwrap().as_bytes(), fixture_bytes());
    assert_eq!(
        proposal_bound_grant_request_digest(&golden.proposal_bound_grant_request).unwrap(),
        golden.proposal_bound_grant_request.request_sha256
    );
    assert_eq!(
        proposal_bound_grant_request_closure_digest(&golden).unwrap(),
        golden.closure_sha256
    );
    assert_eq!(
        grant_envelope_digest(&golden.ats_projection_closure.capability_grant).unwrap(),
        golden.grant_envelope_sha256
    );
    assert_eq!(
        approval_envelope_digests(&golden.ats_projection_closure.approval_records).unwrap(),
        golden.approval_envelope_sha256s
    );
}

#[test]
fn request_and_closure_derive_and_reseal_exactly() {
    let golden = fixture();
    let request = &golden.proposal_bound_grant_request;
    let derived = derive_proposal_bound_grant_request(
        &golden.ats_projection_closure,
        request.requested_at_unix_ms,
        request.expires_at_unix_ms,
        request.requested_ttl_ms,
        &request.idempotency_key,
    )
    .expect("derive request");
    assert_eq!(derived, *request);
    assert_eq!(
        derive_proposal_bound_grant_request_closure(&golden.ats_projection_closure, request)
            .expect("derive closure"),
        golden
    );

    let mut blank_request = request.clone();
    blank_request.request_id.clear();
    blank_request.request_sha256.clear();
    assert_eq!(
        seal_proposal_bound_grant_request(&blank_request).expect("reseal request"),
        *request
    );
    let mut blank_closure = golden.clone();
    blank_closure.closure_id.clear();
    blank_closure.closure_sha256.clear();
    assert_eq!(
        seal_proposal_bound_grant_request_closure(&blank_closure).expect("reseal closure"),
        golden
    );
}

#[test]
fn request_decoder_accepts_only_the_exact_request_bytes() {
    let golden = fixture();
    let request = &golden.proposal_bound_grant_request;
    let raw = canonical_json(request).unwrap();
    assert_eq!(raw.len(), 4_090);
    assert_eq!(
        decode_proposal_bound_grant_request(raw.as_bytes()).unwrap(),
        *request
    );
}

#[test]
fn authority_neutrality_is_explicit_and_all_attestations_are_false() {
    let golden = fixture();
    let request = &golden.proposal_bound_grant_request;
    assert_eq!(request.requester_authentication_state, "not_evaluated");
    assert_eq!(request.grant_authentication_state, "not_evaluated");
    assert_eq!(request.approval_authentication_state, "not_evaluated");
    assert_eq!(request.authorization_decision, "none");
    assert_eq!(
        request.proposal_binding_state,
        "structurally_bound_unauthenticated"
    );
    assert_eq!(request.attestations, primitives::false_attestations());
    assert_eq!(golden.attestations, primitives::false_attestations());
}

#[test]
fn approval_envelope_digest_cardinality_is_bounded() {
    let golden = fixture();
    let approvals = vec![golden.ats_projection_closure.approval_records[0].clone(); 33];
    assert!(approval_envelope_digests(&approvals).is_err());
}
