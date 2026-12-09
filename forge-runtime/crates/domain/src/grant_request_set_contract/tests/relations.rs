use crate::{
    kernel_decision_contract::seal_decision_transaction,
    proposal_bound_grant_request_contract::seal_proposal_bound_grant_request,
};

use super::*;

fn reseal_entry(value: &mut GrantRequestSet, index: usize) {
    let old_sha = value.entries[index]
        .proposal_bound_grant_request
        .request_sha256
        .clone();
    let entry = &mut value.entries[index];
    entry.transaction.decision_transaction_id.clear();
    entry.transaction.decision_transaction_sha256.clear();
    entry.transaction = seal_decision_transaction(&entry.transaction).unwrap();
    let request = &mut entry.proposal_bound_grant_request;
    request.proposal_ref.decision_transaction_id =
        entry.transaction.decision_transaction_id.clone();
    request.proposal_ref.decision_transaction_sha256 =
        entry.transaction.decision_transaction_sha256.clone();
    request.request_id.clear();
    request.request_sha256.clear();
    *request = seal_proposal_bound_grant_request(request).unwrap();
    let new_sha = request.request_sha256.clone();
    replace_matrix_sha(value, &old_sha, &new_sha);
    sort_entries_and_matrix(value);
}

fn replace_matrix_sha(value: &mut GrantRequestSet, old: &str, new: &str) {
    for row in &mut value.grant_relation_matrix {
        if row.primary_request_sha256 == old {
            row.primary_request_sha256 = new.to_owned();
        }
        if row.request_sha256 == old {
            row.request_sha256 = new.to_owned();
        }
    }
}

fn sort_entries_and_matrix(value: &mut GrantRequestSet) {
    value.entries.sort_by(|left, right| {
        left.proposal_bound_grant_request
            .request_sha256
            .cmp(&right.proposal_bound_grant_request.request_sha256)
    });
    value.grant_relation_matrix.sort_by(|left, right| {
        (
            &left.primary_request_sha256,
            left.request_role,
            &left.request_sha256,
        )
            .cmp(&(
                &right.primary_request_sha256,
                right.request_role,
                &right.request_sha256,
            ))
    });
}

fn entry_index(value: &GrantRequestSet, role: &str) -> usize {
    value
        .entries
        .iter()
        .position(|entry| entry.proposal_bound_grant_request.task_binding.role == role)
        .unwrap()
}

fn recompute_aggregate(value: &mut GrantRequestSet) {
    let mut total = value.aggregate_budget.clone();
    total.max_calls = 0;
    total.max_cost_usd_micros = 0;
    total.max_input_tokens = 0;
    total.max_network_bytes = 0;
    total.max_output_bytes = 0;
    total.max_output_tokens = 0;
    total.timeout_ms = 0;
    for entry in &value.entries {
        let budget = &entry.proposal_bound_grant_request.budget;
        total.max_calls += budget.max_calls;
        total.max_cost_usd_micros += budget.max_cost_usd_micros;
        total.max_input_tokens += budget.max_input_tokens;
        total.max_network_bytes += budget.max_network_bytes;
        total.max_output_bytes += budget.max_output_bytes;
        total.max_output_tokens += budget.max_output_tokens;
        total.timeout_ms += budget.timeout_ms;
    }
    value.aggregate_budget = total;
}

#[test]
fn all_root_attestations_are_false() {
    let fields = json_fixture()["attestations"]
        .as_object()
        .unwrap()
        .keys()
        .cloned()
        .collect::<Vec<_>>();
    assert_eq!(fields.len(), 22);
    for field in fields {
        let mut value = json_fixture();
        value["attestations"][&field] = serde_json::Value::Bool(true);
        assert_unsealable(typed_unsealed(value));
    }
}

#[test]
fn every_fixed_authority_state_is_closed() {
    let fields = [
        "api_version",
        "approval_authentication_state",
        "authorization_decision",
        "budget_evaluation_state",
        "canonicalization",
        "final_risk_evaluation_state",
        "grant_authentication_state",
        "grant_issuance_state",
        "issuance_phase",
        "kind",
        "persistence",
        "policy_evaluation_state",
        "proposal_binding_state",
        "request_set_mode",
        "requester_authentication_state",
        "scope_evaluation_state",
        "separation_of_duty_evaluation_state",
    ];
    for field in fields {
        let mut value = json_fixture();
        value[field] = serde_json::Value::String("drifted".into());
        value["request_set_id"] = serde_json::Value::String(String::new());
        value["request_set_sha256"] = serde_json::Value::String(String::new());
        let parsed = serde_json::from_value::<GrantRequestSet>(value);
        assert!(parsed.is_err() || seal_grant_request_set(&parsed.unwrap()).is_err());
    }
}

#[test]
fn entries_must_be_sorted_unique_and_nonempty() {
    let mut reversed = unsealed();
    reversed.entries.swap(0, 1);
    assert_unsealable(reversed);

    let mut duplicate = unsealed();
    duplicate.entries[1] = duplicate.entries[0].clone();
    assert_unsealable(duplicate);

    let mut empty = unsealed();
    empty.entries.clear();
    empty.grant_relation_matrix.clear();
    assert_unsealable(empty);
}

#[test]
fn matrix_rejects_unsorted_duplicate_and_orphan_rows() {
    let mut unsorted = unsealed();
    unsorted.grant_relation_matrix.swap(0, 1);
    assert_unsealable(unsorted);

    let mut duplicate = unsealed();
    duplicate.grant_relation_matrix[2].request_sha256 =
        duplicate.grant_relation_matrix[0].request_sha256.clone();
    assert_unsealable(duplicate);

    let mut orphan = unsealed();
    orphan.grant_relation_matrix[0].primary_request_sha256 = "f".repeat(64);
    orphan.grant_relation_matrix.sort_by(|left, right| {
        (
            &left.primary_request_sha256,
            left.request_role,
            &left.request_sha256,
        )
            .cmp(&(
                &right.primary_request_sha256,
                right.request_role,
                &right.request_sha256,
            ))
    });
    assert_unsealable(orphan);
}

#[test]
fn verifier_and_compensation_relations_are_exact() {
    let mut swapped = unsealed();
    let compensation = swapped.grant_relation_matrix[0].request_sha256.clone();
    swapped.grant_relation_matrix[0].request_sha256 =
        swapped.grant_relation_matrix[2].request_sha256.clone();
    swapped.grant_relation_matrix[2].request_sha256 = compensation;
    assert_unsealable(swapped);

    let mut declaration = unsealed();
    let primary = entry_index(&declaration, "primary");
    declaration.entries[primary]
        .transaction
        .verifier
        .capability
        .capability_id = "different-verifier".into();
    reseal_entry(&mut declaration, primary);
    assert_unsealable(declaration);
}

#[test]
fn verifier_action_request_and_transaction_timeouts_are_bounded() {
    for target in ["action", "request", "transaction"] {
        let mut value = unsealed();
        let verifier = entry_index(&value, "verifier");
        match target {
            "action" => value.entries[verifier].requested_action.usage.timeout_ms = 2_001,
            "request" => {
                value.entries[verifier]
                    .proposal_bound_grant_request
                    .budget
                    .timeout_ms = 2_001;
                recompute_aggregate(&mut value);
            }
            _ => value.entries[verifier].transaction.budget.timeout_ms = 2_001,
        }
        assert_unsealable(value);
    }
}

#[test]
fn common_bindings_window_and_cohort_task_are_exact() {
    let mut bindings = unsealed();
    bindings.bindings.context_sha256 = "a".repeat(64);
    assert_unsealable(bindings);

    let mut window = unsealed();
    window.requested_at_unix_ms += 1;
    assert_unsealable(window);

    let mut cohort = unsealed();
    let verifier = entry_index(&cohort, "verifier");
    cohort.entries[verifier]
        .proposal_bound_grant_request
        .task_binding
        .run_id = "different-run".into();
    cohort.entries[verifier].transaction.task_binding.run_id = "different-run".into();
    reseal_entry(&mut cohort, verifier);
    assert_unsealable(cohort);
}

#[test]
fn entry_projection_binds_action_capability_subject_and_budget() {
    let mut action = unsealed();
    action.entries[0].requested_action.usage.output_bytes += 1;
    assert_unsealable(action);

    let mut capability = unsealed();
    let primary = entry_index(&capability, "primary");
    capability.entries[primary]
        .proposal_bound_grant_request
        .capability
        .capability_id = "different-capability".into();
    assert_unsealable(capability);

    let mut subject = unsealed();
    subject.entries[primary]
        .proposal_bound_grant_request
        .subject
        .principal_id = "different-subject".into();
    assert_unsealable(subject);

    let mut budget = unsealed();
    budget.entries[primary].transaction.budget.max_calls = 5;
    reseal_entry(&mut budget, primary);
    assert_unsealable(budget);
}

#[test]
fn scope_aggregate_and_range_mutations_are_rejected() {
    let mut scope = unsealed();
    scope.entries[0].requested_action.resources.clear();
    assert_unsealable(scope);

    let mut aggregate = unsealed();
    aggregate.aggregate_budget.max_output_bytes += 1;
    assert_unsealable(aggregate);

    let mut overflow = unsealed();
    overflow.aggregate_budget.max_cost_usd_micros = i64::MAX;
    assert_unsealable(overflow);
}

#[test]
fn duplicate_transaction_and_request_keys_are_rejected() {
    let mut transaction = unsealed();
    transaction.entries[1].transaction.idempotency_key =
        transaction.entries[0].transaction.idempotency_key.clone();
    assert_unsealable(transaction);

    let mut request = unsealed();
    request.entries[1]
        .proposal_bound_grant_request
        .idempotency_key = request.entries[0]
        .proposal_bound_grant_request
        .idempotency_key
        .clone();
    assert_unsealable(request);
}
