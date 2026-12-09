use crate::{
    capability_grant_contract::{PathMatch, ScopeResource, grant_sha256, requested_action_sha256},
    kernel_decision_contract::seal_decision_transaction,
};
use sha2::{Digest, Sha256};

use super::*;

#[test]
fn golden_round_trips_and_derives_exactly() {
    let golden = fixture();
    assert_eq!(
        format!("{:x}", Sha256::digest(FIXTURE.as_bytes())),
        "c7bf09f50ba8ef07a55dc92d94f794e62ebcda29ca4391e0be81a52a82cfa4e2"
    );
    assert_eq!(
        golden.unsigned_spec.spec_sha256,
        "8977b1faecc1f80428ec30ca7e540c2fc11965fa4a486a73fc679412905499ac"
    );
    assert_eq!(
        golden.closure_sha256,
        "526567860a2cf8880c3dfd97e6f1c0b38e952b0ddd9dd9e6831f6f8d24cc4f49"
    );
    let decoded = decode_authorized_transaction_spec_projection_closure(fixture_bytes())
        .expect("decode golden closure");
    assert_eq!(decoded, golden);
    assert_eq!(canonical_json(&golden).unwrap().as_bytes(), fixture_bytes());
    assert_eq!(
        authorized_transaction_spec_unsigned_projection_digest(&golden.unsigned_spec).unwrap(),
        golden.unsigned_spec.spec_sha256
    );
    assert_eq!(
        authorized_transaction_spec_projection_closure_digest(&golden).unwrap(),
        golden.closure_sha256
    );
    assert_eq!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &golden.capability_grant,
            &golden.requested_action,
            &golden.approval_records,
        )
        .unwrap(),
        golden
    );
}

#[test]
fn projected_authority_fields_cannot_be_promoted() {
    let golden = fixture();
    let mut spec = golden.unsigned_spec.clone();
    spec.authorization_decision = "allow".into();
    assert!(validate_spec(&spec, &golden).is_err());
    let mut spec = golden.unsigned_spec.clone();
    spec.authorization_receipt_id = Some("authorization-receipt-1".into());
    assert!(validate_spec(&spec, &golden).is_err());
    let mut spec = golden.unsigned_spec.clone();
    spec.approval_policy.required_threshold = Some(1);
    assert!(validate_spec(&spec, &golden).is_err());
    let mut spec = golden.unsigned_spec.clone();
    spec.attestations.authorization_attestation = true;
    assert!(validate_spec(&spec, &golden).is_err());
}

#[test]
fn selected_action_scope_and_budgets_are_bound() {
    let golden = fixture();
    let mut action = golden.requested_action.clone();
    action.usage.output_bytes = golden.transaction.budget.max_output_bytes + 1;
    let mut transaction = golden.transaction.clone();
    let digest = requested_action_sha256(&action).unwrap();
    transaction.options[0].requested_action_sha256 = digest;
    transaction = reseal(transaction);
    assert!(derive_with_transaction(&golden, &transaction, &action).is_err());

    let mut action = golden.requested_action.clone();
    let Some(ScopeResource::RepoPath { path, .. }) = action.resources.first_mut() else {
        panic!("fixture requested action is repo path")
    };
    *path = "docs/other.md".into();
    assert!(derive(&golden, &action).is_err());

    let mut action = golden.requested_action.clone();
    let Some(ScopeResource::RepoPath { path_match, .. }) = action.resources.first_mut() else {
        panic!("fixture requested action is repo path")
    };
    *path_match = PathMatch::Subtree;
    assert!(derive(&golden, &action).is_err());
}

#[test]
fn actor_task_binding_capability_and_budget_drift_fail_independently() {
    let golden = fixture();
    let mut transaction = golden.transaction.clone();
    transaction.actor.principal_id = "different-actor".into();
    assert!(
        derive_with_transaction(&golden, &reseal(transaction), &golden.requested_action).is_err()
    );

    let mut transaction = golden.transaction.clone();
    transaction.task_binding.task_id = "different-task".into();
    assert!(
        derive_with_transaction(&golden, &reseal(transaction), &golden.requested_action).is_err()
    );

    let mut transaction = golden.transaction.clone();
    transaction.bindings.source_revision = "different-revision".into();
    assert!(
        derive_with_transaction(&golden, &reseal(transaction), &golden.requested_action).is_err()
    );

    let mut grant = golden.capability_grant.clone();
    grant.capability.capability_id = "different-capability".into();
    grant.grant_sha256 = grant_sha256(&grant).unwrap();
    grant.grant_id = format!("capability-grant-{}", grant.grant_sha256);
    assert!(derive_with_grant(&golden, &grant).is_err());

    let mut transaction = golden.transaction.clone();
    transaction.budget.max_calls = golden.capability_grant.budget.max_calls + 1;
    assert!(
        derive_with_transaction(&golden, &reseal(transaction), &golden.requested_action).is_err()
    );
}

#[test]
fn ordered_approval_records_must_exactly_resolve_grant_refs() {
    let golden = fixture();
    assert!(!golden.approval_records.is_empty());
    assert!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &golden.capability_grant,
            &golden.requested_action,
            &[],
        )
        .is_err()
    );
    let mut records = golden.approval_records.clone();
    records.push(records[0].clone());
    assert!(
        derive_authorized_transaction_spec_projection_closure(
            &golden.transaction,
            &golden.capability_grant,
            &golden.requested_action,
            &records,
        )
        .is_err()
    );
}

#[test]
fn required_compensation_fails_closed_even_when_proposal_is_valid() {
    let golden = fixture();
    let mut transaction = golden.transaction.clone();
    transaction.decision_transaction_id.clear();
    transaction.decision_transaction_sha256.clear();
    transaction.compensation.applicability = "required".into();
    transaction.compensation.capability = Some(golden.capability_grant.capability.clone());
    transaction.compensation.requested_action_sha256 = Some(
        golden.transaction.options[0]
            .requested_action_sha256
            .clone(),
    );
    let transaction = seal_decision_transaction(&transaction).expect("valid required proposal");
    let mut standalone = golden.unsigned_spec.clone();
    standalone.compensation = transaction.compensation.clone();
    standalone.decision_transaction_id = transaction.decision_transaction_id.clone();
    standalone.proposal_sha256 = transaction.decision_transaction_sha256.clone();
    standalone.spec_sha256.clear();
    assert!(
        seal_authorized_transaction_spec_unsigned_projection(
            &standalone,
            &transaction,
            &golden.capability_grant,
            &golden.approval_records,
        )
        .is_err()
    );
    assert!(
        derive_authorized_transaction_spec_unsigned_projection(
            &transaction,
            &golden.capability_grant,
            &golden.approval_records,
        )
        .is_err()
    );
}

#[test]
fn standalone_approval_ref_identity_must_bind_its_digest() {
    let golden = fixture();
    let mut spec = golden.unsigned_spec.clone();
    spec.spec_sha256.clear();
    spec.approval_policy.record_refs[0].approval_id = "approval-record-unbound".into();
    assert!(
        seal_authorized_transaction_spec_unsigned_projection(
            &spec,
            &golden.transaction,
            &golden.capability_grant,
            &golden.approval_records,
        )
        .is_err()
    );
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

fn derive(
    golden: &AuthorizedTransactionSpecProjectionClosure,
    action: &crate::capability_grant_contract::RequestedAction,
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    derive_authorized_transaction_spec_projection_closure(
        &golden.transaction,
        &golden.capability_grant,
        action,
        &golden.approval_records,
    )
}

fn derive_with_transaction(
    golden: &AuthorizedTransactionSpecProjectionClosure,
    transaction: &crate::kernel_decision_contract::DecisionTransaction,
    action: &crate::capability_grant_contract::RequestedAction,
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    derive_authorized_transaction_spec_projection_closure(
        transaction,
        &golden.capability_grant,
        action,
        &golden.approval_records,
    )
}

fn derive_with_grant(
    golden: &AuthorizedTransactionSpecProjectionClosure,
    grant: &crate::capability_grant_contract::CapabilityGrant,
) -> Result<AuthorizedTransactionSpecProjectionClosure, AuthorizedTransactionSpecContractError> {
    derive_authorized_transaction_spec_projection_closure(
        &golden.transaction,
        grant,
        &golden.requested_action,
        &golden.approval_records,
    )
}

fn reseal(
    mut transaction: crate::kernel_decision_contract::DecisionTransaction,
) -> crate::kernel_decision_contract::DecisionTransaction {
    transaction.decision_transaction_id.clear();
    transaction.decision_transaction_sha256.clear();
    seal_decision_transaction(&transaction).expect("reseal valid transaction mutation")
}
