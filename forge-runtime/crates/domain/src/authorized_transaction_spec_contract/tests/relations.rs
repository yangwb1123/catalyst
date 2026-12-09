use crate::{
    approval_record_contract::{
        ApprovalRecord, approval_ref, approval_sha256, canonical_approval_record_json,
    },
    capability_grant_contract::{CapabilityGrant, canonical_grant_json, grant_sha256},
};

use super::*;

#[test]
fn source_aware_projection_apis_round_trip_the_golden() {
    let golden = fixture();
    let encoded = canonical_json(&golden.unsigned_spec).unwrap();
    let decoded = decode_authorized_transaction_spec_unsigned_projection(
        encoded.as_bytes(),
        &golden.transaction,
        &golden.capability_grant,
        &golden.approval_records,
    )
    .unwrap();
    assert_eq!(decoded, golden.unsigned_spec);
    let mut blank = golden.unsigned_spec.clone();
    blank.spec_sha256.clear();
    let sealed = seal_authorized_transaction_spec_unsigned_projection(
        &blank,
        &golden.transaction,
        &golden.capability_grant,
        &golden.approval_records,
    )
    .unwrap();
    assert_eq!(sealed, golden.unsigned_spec);
}

#[test]
fn two_legal_approvals_must_resolve_in_grant_order() {
    let golden = fixture();
    let (grant, records) = grant_with_two_approvals(&golden);
    assert!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &grant,
            &golden.requested_action,
            &records,
        )
        .is_ok()
    );
    let mut reordered = records;
    reordered.reverse();
    assert!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &grant,
            &golden.requested_action,
            &reordered,
        )
        .is_err()
    );
}

#[test]
fn an_exact_deny_match_overrides_an_allow_match() {
    let golden = fixture();
    let mut grant = golden.capability_grant.clone();
    grant.scope.deny = golden.requested_action.resources.clone();
    let grant = reseal_grant(grant);
    assert!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &grant,
            &golden.requested_action,
            &golden.approval_records,
        )
        .is_err()
    );
}

#[test]
fn source_aware_projection_apis_reject_a_resealed_attacker_grant_ref() {
    let golden = fixture();
    let mut forged = golden.unsigned_spec.clone();
    forged.capability_grant_ref.authority_domain = "attacker.example".into();
    forged.spec_sha256.clear();
    forged.spec_sha256 = authorized_transaction_spec_unsigned_projection_digest(&forged).unwrap();
    assert!(validate_spec(&forged, &golden).is_err());
    forged.spec_sha256.clear();
    assert!(
        seal_authorized_transaction_spec_unsigned_projection(
            &forged,
            &golden.transaction,
            &golden.capability_grant,
            &golden.approval_records,
        )
        .is_err()
    );
}

#[test]
fn closure_digest_blanks_any_stale_identity_before_validation() {
    let golden = fixture();
    let mut stale = golden.clone();
    stale.closure_id = "arbitrary-stale-id".into();
    stale.closure_sha256 = "arbitrary-stale-digest".into();
    assert_eq!(
        authorized_transaction_spec_projection_closure_digest(&stale).unwrap(),
        golden.closure_sha256
    );
    assert!(validate_authorized_transaction_spec_projection_closure(&stale).is_err());
}

fn validate_spec(
    value: &AuthorizedTransactionSpecUnsignedProjection,
    golden: &AuthorizedTransactionSpecProjectionClosure,
) -> Result<(), AuthorizedTransactionSpecContractError> {
    validate_authorized_transaction_spec_unsigned_projection(
        value,
        &golden.transaction,
        &golden.capability_grant,
        &golden.approval_records,
    )
}

fn grant_with_two_approvals(
    golden: &AuthorizedTransactionSpecProjectionClosure,
) -> (CapabilityGrant, Vec<ApprovalRecord>) {
    let mut records = vec![golden.approval_records[0].clone(), second_approval(golden)];
    records.sort_by_key(|record| canonical_json(&approval_ref(record).unwrap()).unwrap());
    let mut grant = golden.capability_grant.clone();
    grant.approval_refs = records
        .iter()
        .map(|record| approval_ref(record).unwrap())
        .collect();
    (reseal_grant(grant), records)
}

fn second_approval(golden: &AuthorizedTransactionSpecProjectionClosure) -> ApprovalRecord {
    let mut record = golden.approval_records[0].clone();
    record.approval_id.clear();
    record.approval_sha256.clear();
    record.decision_basis.rationale_ref = "fixture/read-rationale-v2".into();
    record.decision_basis.rationale_sha256 = "5".repeat(64);
    record.approval_sha256 = approval_sha256(&record).unwrap();
    record.approval_id = format!("approval-record-{}", record.approval_sha256);
    canonical_approval_record_json(&record).unwrap();
    record
}

fn reseal_grant(mut grant: CapabilityGrant) -> CapabilityGrant {
    grant.grant_id.clear();
    grant.grant_sha256.clear();
    grant.grant_sha256 = grant_sha256(&grant).unwrap();
    grant.grant_id = format!("capability-grant-{}", grant.grant_sha256);
    canonical_grant_json(&grant).unwrap();
    grant
}
