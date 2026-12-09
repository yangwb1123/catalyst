use crate::{
    approval_record_contract::{approval_ref, approval_sha256},
    authorized_transaction_spec_contract::derive_authorized_transaction_spec_projection_closure,
    capability_grant_contract::{CapabilityGrant, grant_sha256},
};

use super::*;

fn reseal_request(mut request: ProposalBoundGrantRequest) -> ProposalBoundGrantRequest {
    request.request_id.clear();
    request.request_sha256.clear();
    seal_proposal_bound_grant_request(&request).expect("reseal mutated request")
}

fn reseal_grant(mut grant: CapabilityGrant) -> CapabilityGrant {
    grant.grant_id.clear();
    grant.grant_sha256.clear();
    grant.grant_sha256 = grant_sha256(&grant).expect("compute Grant digest");
    grant.grant_id = format!("capability-grant-{}", grant.grant_sha256);
    grant
}

#[test]
fn every_core_projected_request_relation_fails_closed() {
    let golden = fixture();
    let ats = &golden.ats_projection_closure;
    let original = &golden.proposal_bound_grant_request;

    let mut request = original.clone();
    request.proposal_ref.decision_transaction_sha256 = "0".repeat(64);
    request.proposal_ref.decision_transaction_id = format!(
        "decision-transaction-{}",
        request.proposal_ref.decision_transaction_sha256
    );
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );

    let mut request = original.clone();
    request.selected_option_id = "other-option".into();
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );

    let mut request = original.clone();
    request.requested_action_sha256 = "0".repeat(64);
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );

    let mut request = original.clone();
    request.subject.principal_id = "other-subject".into();
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );

    let mut request = original.clone();
    request.bindings.context_sha256 = "0".repeat(64);
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );

    let mut request = original.clone();
    request.approval_refs.clear();
    assert!(
        validate_proposal_bound_grant_request_relations(ats, &reseal_request(request)).is_err()
    );
}

#[test]
fn grant_must_bind_request_digest() {
    let golden = fixture();
    let ats = &golden.ats_projection_closure;
    let mut grant = ats.capability_grant.clone();
    grant.bindings.grant_request_sha256 = "0".repeat(64);
    let grant = reseal_grant(grant);
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &grant,
        &ats.requested_action,
        &ats.approval_records,
    )
    .expect("derive ATS with changed Grant slot");
    assert!(
        validate_proposal_bound_grant_request_relations(
            &changed,
            &golden.proposal_bound_grant_request,
        )
        .is_err()
    );
}

#[test]
fn grant_validity_must_fit_requested_ttl_from_issuance() {
    let golden = fixture();
    let ats = &golden.ats_projection_closure;
    let mut grant = ats.capability_grant.clone();
    grant.validity.expires_at_unix_ms = grant.validity.not_before_unix_ms
        + golden.proposal_bound_grant_request.requested_ttl_ms
        + 1;
    let grant = reseal_grant(grant);
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &grant,
        &ats.requested_action,
        &ats.approval_records,
    )
    .expect("derive ATS with longer Grant validity");
    assert!(
        validate_proposal_bound_grant_request_relations(
            &changed,
            &golden.proposal_bound_grant_request,
        )
        .is_err()
    );

    let mut grant = ats.capability_grant.clone();
    let issued = grant.validity.issued_at_unix_ms;
    let ttl = golden.proposal_bound_grant_request.requested_ttl_ms;
    grant.validity.not_before_unix_ms = issued + 2 * ttl;
    grant.validity.expires_at_unix_ms = issued + 3 * ttl;
    let grant = reseal_grant(grant);
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &grant,
        &ats.requested_action,
        &ats.approval_records,
    )
    .expect("derive ATS with delayed overlong Grant lifetime");
    assert!(
        validate_proposal_bound_grant_request_relations(
            &changed,
            &golden.proposal_bound_grant_request,
        )
        .is_err()
    );
}

#[test]
fn complete_grant_and_approval_proof_bytes_are_envelope_bound() {
    let golden = fixture();
    let ats = &golden.ats_projection_closure;
    let mut grant = ats.capability_grant.clone();
    grant.authority_proof.proof_base64url = "b3RoZXItZ3JhbnQtcHJvb2Y".into();
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &grant,
        &ats.requested_action,
        &ats.approval_records,
    )
    .expect("derive ATS with different Grant proof");
    let mut candidate = golden.clone();
    candidate.ats_projection_closure = changed;
    candidate.closure_id.clear();
    candidate.closure_sha256.clear();
    assert!(seal_proposal_bound_grant_request_closure(&candidate).is_err());

    let mut approvals = ats.approval_records.clone();
    approvals[0].authority_proof.proof_base64url = "b3RoZXItYXBwcm92YWwtcHJvb2Y".into();
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &ats.capability_grant,
        &ats.requested_action,
        &approvals,
    )
    .expect("derive ATS with different Approval proof");
    let mut candidate = golden.clone();
    candidate.ats_projection_closure = changed;
    candidate.closure_id.clear();
    candidate.closure_sha256.clear();
    assert!(seal_proposal_bound_grant_request_closure(&candidate).is_err());

    let mut approvals = ats.approval_records.clone();
    approvals[0].separation_of_duty.proof_base64url = "b3RoZXItc29kLXByb29m".into();
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &ats.capability_grant,
        &ats.requested_action,
        &approvals,
    )
    .expect("derive ATS with different separation-of-duty proof");
    let mut candidate = golden.clone();
    candidate.ats_projection_closure = changed;
    candidate.closure_id.clear();
    candidate.closure_sha256.clear();
    assert!(seal_proposal_bound_grant_request_closure(&candidate).is_err());
}

#[test]
fn approval_must_bind_the_exact_proposal_artifact_profile() {
    let golden = fixture();
    let ats = &golden.ats_projection_closure;
    let mut approval = ats.approval_records[0].clone();
    approval.approval_id.clear();
    approval.approval_sha256.clear();
    approval.bindings.artifacts[0].artifact_kind = "generic-artifact".into();
    approval.approval_sha256 = approval_sha256(&approval).expect("reseal Approval digest");
    approval.approval_id = format!("approval-record-{}", approval.approval_sha256);

    let mut grant = ats.capability_grant.clone();
    grant.approval_refs = vec![approval_ref(&approval).expect("project ApprovalRef")];
    let grant = reseal_grant(grant);
    let changed = derive_authorized_transaction_spec_projection_closure(
        &ats.transaction,
        &grant,
        &ats.requested_action,
        &[approval],
    )
    .expect("derive ATS with changed Approval artifact profile");
    let request = &golden.proposal_bound_grant_request;
    assert!(
        derive_proposal_bound_grant_request(
            &changed,
            request.requested_at_unix_ms,
            request.expires_at_unix_ms,
            request.requested_ttl_ms,
            &request.idempotency_key,
        )
        .is_err()
    );
}
