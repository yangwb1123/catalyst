use super::*;

#[test]
fn canonical_decoder_rejects_framing_and_unknown_fields() {
    let mut trailing = fixture_bytes().to_vec();
    trailing.push(b'\n');
    assert!(decode_authorized_transaction_spec_projection_closure(&trailing).is_err());

    let raw = String::from_utf8(fixture_bytes().to_vec()).unwrap();
    let unknown = raw.replacen(
        "{\"api_version\":",
        "{\"aaa_unknown\":false,\"api_version\":",
        1,
    );
    assert!(decode_authorized_transaction_spec_projection_closure(unknown.as_bytes()).is_err());
    let duplicate = raw.replacen(
        "{\"api_version\":",
        "{\"api_version\":\"duplicate\",\"api_version\":",
        1,
    );
    assert!(decode_authorized_transaction_spec_projection_closure(duplicate.as_bytes()).is_err());
}

#[test]
fn canonical_decoder_rejects_non_null_signature_and_receipts() {
    let raw = String::from_utf8(fixture_bytes().to_vec()).unwrap();
    let signature = raw.replacen("\"kernel_signature\":null", "\"kernel_signature\":{}", 1);
    assert!(decode_authorized_transaction_spec_projection_closure(signature.as_bytes()).is_err());
    let receipt = raw.replacen(
        "\"authorization_receipt_id\":null",
        "\"authorization_receipt_id\":\"receipt-1\"",
        1,
    );
    assert!(decode_authorized_transaction_spec_projection_closure(receipt.as_bytes()).is_err());
}

#[test]
fn every_projection_must_equal_fresh_derivation() {
    let mut golden = fixture();
    golden.unsigned_spec.idempotency_key = "mutated-idempotency-key".into();
    assert!(validate_authorized_transaction_spec_projection_closure(&golden).is_err());

    let mut golden = fixture();
    golden
        .unsigned_spec
        .approval_policy
        .authority_domains
        .clear();
    assert!(validate_authorized_transaction_spec_projection_closure(&golden).is_err());

    let mut golden = fixture();
    golden.unsigned_spec.spec_sha256 = "0".repeat(64);
    assert!(validate_authorized_transaction_spec_projection_closure(&golden).is_err());
}

#[test]
fn derive_returns_an_isolated_clone() {
    let mut golden = fixture();
    let derived = derive_authorized_transaction_spec_projection_closure(
        &golden.transaction,
        &golden.capability_grant,
        &golden.requested_action,
        &golden.approval_records,
    )
    .unwrap();
    golden.transaction.idempotency_key = "caller-mutated".into();
    golden.capability_grant.authority_proof.proof_base64url = "QUFBQUFBQUFBQUFB".into();
    golden.approval_records.clear();
    assert_ne!(
        derived.transaction.idempotency_key,
        golden.transaction.idempotency_key
    );
    assert_ne!(
        derived.capability_grant.authority_proof.proof_base64url,
        golden.capability_grant.authority_proof.proof_base64url
    );
    assert!(!derived.approval_records.is_empty());
}
