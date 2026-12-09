"""Frozen vocabulary for the unsigned ATS structural projection v1."""

from __future__ import annotations

CANONICALIZATION = "forgeos.canonical-json/v1"

PROJECTION_API = "forgeos.aadm.authorized-transaction-spec-unsigned-projection/v1"
PROJECTION_KIND = "AuthorizedTransactionSpecUnsignedProjection"
PROJECTION_DOMAIN = b"forgeos.aadm.authorized-transaction-spec-unsigned-projection.v1\0"
PROJECTION_MODE = "unsigned_pre_signing_structural_projection_only"

CLOSURE_API = "forgeos.aadm.authorized-transaction-spec-projection-closure/v1"
CLOSURE_KIND = "AuthorizedTransactionSpecProjectionClosure"
CLOSURE_DOMAIN = b"forgeos.aadm.authorized-transaction-spec-projection-closure.v1\0"
CLOSURE_PREFIX = "authorized-transaction-spec-projection-closure-"

AUTHORIZATION_DECISION = "none"
POLICY_STATE = "not_evaluated"
PROPOSAL_BINDING_STATE = "unavailable_in_upstream_v1"
SUCCESS_MARKER = "STRUCTURALLY_VALID_UNSIGNED_AUTHORIZED_TRANSACTION_SPEC_PROJECTION_V1"

MAX_PROJECTION_BYTES = 2_097_152
MAX_REQUESTED_ACTION_BYTES = 2_097_152
MAX_CLOSURE_BYTES = 41_943_040
MAX_APPROVAL_RECORDS = 32
MAX_DEPTH = 18
MAX_FIELDS = 64
MAX_ARRAY_ITEMS = 256
MAX_STRING_BYTES = 16_384
MAX_SHORT_BYTES = 160
MAX_REFERENCE_BYTES = 4_096
MIN_I64 = -(2**63)
MAX_I64 = 2**63 - 1

PROJECTION_FIELDS = {
    "accountable_owner", "actor", "api_version", "approval_policy",
    "attestations", "authorization_decision", "authorization_receipt_id",
    "bindings", "budget", "canonicalization", "capability_grant_ref",
    "compensation", "completion_condition", "created_at_unix_ms",
    "decision_transaction_id", "goal_atom_ref", "grant_issuance_receipt_id",
    "guard_atom_refs", "idempotency_key", "kernel_signature", "kind",
    "options", "projection_mode", "proof_obligations",
    "proposal_authority_binding_state", "proposal_sha256",
    "read_artifact_receipt_refs", "selected_option_id",
    "selection_basis_sha256", "spec_sha256", "task_binding",
    "trigger_atom_refs", "verifier", "write_preconditions", "write_slots",
}

CLOSURE_FIELDS = {
    "api_version", "approval_records", "attestations", "canonicalization",
    "capability_grant", "closure_id", "closure_sha256", "kind",
    "requested_action", "result", "transaction", "unsigned_spec",
}

APPROVAL_POLICY_FIELDS = {
    "authority_domains", "policy_state", "record_refs", "required_threshold",
    "separation_of_duties_proof",
}

GRANT_REF_FIELDS = {"authority_domain", "grant_id", "grant_sha256"}

ATTESTATION_FIELDS = {
    "approval_authentication_attestation", "authority_attestation",
    "authorization_attestation", "binding_authentication_attestation",
    "cas_attestation", "completion_attestation", "content_provenance_attestation",
    "effect_attestation", "event_append_attestation", "execution_attestation",
    "grant_authentication_attestation", "hard_guard_attestation",
    "instruction_attestation", "outcome_attestation", "permission_attestation",
    "persistence_attestation", "principal_authentication_attestation",
    "source_resolution_attestation", "transition_attestation", "truth_attestation",
    "usage_measurement_attestation", "verifier_independence_attestation",
}

PROJECTED_TRANSACTION_FIELDS = (
    "accountable_owner", "actor", "attestations", "bindings", "budget",
    "completion_condition", "compensation", "created_at_unix_ms", "goal_atom_ref",
    "guard_atom_refs", "idempotency_key", "options", "proof_obligations",
    "read_artifact_receipt_refs", "selected_option_id", "selection_basis_sha256",
    "task_binding", "trigger_atom_refs", "verifier", "write_preconditions",
    "write_slots",
)

COMMON_BINDING_FIELDS = (
    "context_sha256", "policy_sha256", "source_revision", "source_tree_sha256",
)

BUDGET_USAGE_PAIRS = (
    ("max_calls", "call_count"),
    ("max_cost_usd_micros", "cost_usd_micros"),
    ("max_input_tokens", "input_tokens"),
    ("max_network_bytes", "network_bytes"),
    ("max_output_bytes", "output_bytes"),
    ("max_output_tokens", "output_tokens"),
    ("timeout_ms", "timeout_ms"),
)

FIXTURE_PATH = (
    "docs/contracts/fixtures/"
    "authorized-transaction-spec-unsigned-projection-v1.json"
)
