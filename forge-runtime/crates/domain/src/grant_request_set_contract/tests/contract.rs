use sha2::{Digest, Sha256};

use super::*;

const PHYSICAL_SHA256: &str = "2e92ba76e78767f1d96ff5ebded40349eea5d08838472791368ce7dfbf256886";
const SET_SHA256: &str = "eed88e1d6a9abd92d8b65a9c5a281e667c6ddf06028caa822ecae7634dbb6f4d";

#[test]
fn golden_bytes_and_identity_are_frozen() {
    assert_eq!(fixture_bytes().len(), 29_608);
    assert_ne!(fixture_bytes().last(), Some(&b'\n'));
    assert_eq!(
        format!("{:x}", Sha256::digest(fixture_bytes())),
        PHYSICAL_SHA256
    );
    let value = fixture();
    assert_eq!(value.request_set_sha256, SET_SHA256);
    assert_eq!(
        value.request_set_id,
        format!("grant-request-set-{SET_SHA256}")
    );
}

#[test]
fn canonical_decode_and_domain_digest_match_golden() {
    let value = fixture();
    assert_eq!(canonical_json(&value).unwrap().as_bytes(), fixture_bytes());
    assert_eq!(grant_request_set_digest(&value).unwrap(), SET_SHA256);
    validate_grant_request_set(&value).unwrap();
}

#[test]
fn blank_fixture_reseals_byte_for_byte() {
    let candidate = unsealed();
    let sealed = seal_grant_request_set(&candidate).unwrap();
    assert_eq!(sealed, fixture());
    assert_eq!(canonical_json(&sealed).unwrap().as_bytes(), fixture_bytes());
}

#[test]
fn sealing_does_not_mutate_the_caller() {
    let candidate = unsealed();
    let before = candidate.clone();
    let sealed = seal_grant_request_set(&candidate).unwrap();
    assert_eq!(candidate, before);
    assert!(sealed.request_set_id.starts_with("grant-request-set-"));
    assert!(!sealed.request_set_sha256.is_empty());
}

#[test]
fn authority_neutral_result_is_explicit() {
    let value = fixture();
    assert_eq!(value.authorization_decision, "none");
    assert_eq!(value.grant_issuance_state, "not_performed");
    assert_eq!(value.persistence, "none");
    assert_eq!(
        value.issuance_phase,
        crate::capability_grant_contract::IssuancePhase::PlanFinalization
    );
    assert_eq!(SUCCESS_MARKER, "STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1");
}

#[test]
fn entry_and_matrix_order_are_frozen() {
    let value = fixture();
    let request_ids = value
        .entries
        .iter()
        .map(|entry| entry.proposal_bound_grant_request.request_sha256.as_str())
        .collect::<Vec<_>>();
    assert_eq!(
        request_ids,
        [
            "00265e5eae1515e79c91c4b38f1e097341b1af2f8bf4008e27770f0a75f1d3fb",
            "773d399503bf1b1048aec6825872b588c27b08dcba57152a999ad1d069526bac",
            "b347f7784d4febc0798c9066441c76eaf332eb7acf82ea238d1d225deccc74c4",
        ]
    );
    let keys = value
        .grant_relation_matrix
        .iter()
        .map(|row| {
            (
                row.primary_request_sha256.as_str(),
                row.request_role.as_str(),
                row.request_sha256.as_str(),
            )
        })
        .collect::<Vec<_>>();
    assert!(keys.windows(2).all(|pair| pair[0] < pair[1]));
}
