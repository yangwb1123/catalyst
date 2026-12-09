"""Frozen vocabulary for proposal-bound GrantRequest v1."""

from __future__ import annotations

CANONICALIZATION = "forgeos.canonical-json/v1"

REQUEST_API = "forgeos.aadm.proposal-bound-grant-request/v1"
REQUEST_KIND = "ProposalBoundGrantRequest"
REQUEST_DOMAIN = b"forgeos.aadm.proposal-bound-grant-request.v1\0"
REQUEST_PREFIX = "proposal-bound-grant-request-"
REQUEST_MODE = "authority_neutral_structural_proposal_binding_only"

CLOSURE_API = "forgeos.aadm.proposal-bound-grant-request-closure/v1"
CLOSURE_KIND = "ProposalBoundGrantRequestClosure"
CLOSURE_DOMAIN = b"forgeos.aadm.proposal-bound-grant-request-closure.v1\0"
CLOSURE_PREFIX = "proposal-bound-grant-request-closure-"

GRANT_ENVELOPE_DOMAIN = b"forgeos.aadm.proposal-bound-grant-request.grant-envelope.v1\0"
APPROVAL_ENVELOPE_DOMAIN = b"forgeos.aadm.proposal-bound-grant-request.approval-envelope.v1\0"

PROPOSAL_BINDING_STATE = "structurally_bound_unauthenticated"
AUTHENTICATION_STATE = "not_evaluated"
AUTHORIZATION_DECISION = "none"
SUCCESS_MARKER = "STRUCTURALLY_VALID_PROPOSAL_BOUND_GRANT_REQUEST_V1"
PROPOSAL_ARTIFACT_KIND = "decision-transaction-proposal-v1"

MAX_REQUEST_BYTES = 4_194_304
MAX_CLOSURE_BYTES = 50_331_648
MAX_REQUEST_VALIDITY_MS = 300_000
MAX_REQUESTED_TTL_MS = 86_400_000
MAX_APPROVAL_RECORDS = 32
MAX_DEPTH = 18
MAX_FIELDS = 64
MAX_ARRAY_ITEMS = 256
MAX_STRING_BYTES = 16_384
MAX_JSON_NODES = 1_000_000

REQUEST_FIELDS = {
    "api_version", "approval_authentication_state", "approval_refs", "attestations",
    "authorization_decision", "bindings", "budget", "canonicalization", "capability",
    "expires_at_unix_ms", "grant_authentication_state", "idempotency_key",
    "issuance_phase", "kind", "proposal_binding_state", "proposal_ref",
    "request_id", "request_mode", "request_sha256", "requested_action_sha256",
    "requested_at_unix_ms", "requested_ttl_ms", "requester_authentication_state",
    "scope", "selected_option_id", "separation_of_duty", "subject", "task_binding",
    "usage_policy",
}

CLOSURE_FIELDS = {
    "api_version", "approval_envelope_sha256s", "ats_projection_closure",
    "attestations", "canonicalization", "closure_id", "closure_sha256",
    "grant_envelope_sha256", "kind", "proposal_bound_grant_request", "result",
}

PROPOSAL_REF_FIELDS = {"decision_transaction_id", "decision_transaction_sha256"}
REQUEST_BINDING_FIELDS = {
    "context_sha256", "impact_sha256", "plan_sha256", "policy_sha256",
    "risk_sha256", "source_revision", "source_tree_sha256",
}
APPROVAL_REF_FIELDS = {"approval_id", "approval_sha256", "authority_domain"}
SEPARATION_FIELDS = {"requester", "required_distinctions"}
USAGE_POLICY_FIELDS = {
    "atomic_reservation_required", "concurrent_use", "consumption_mode", "replay",
    "uncertain_effect", "usage_ledger_required",
}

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

GRANT_REQUEST_FIELDS = (
    "approval_refs", "budget", "capability", "issuance_phase", "scope",
    "separation_of_duty", "subject", "task_binding", "usage_policy",
)
APPROVAL_BINDING_FIELDS = (
    "context_sha256", "impact_sha256", "plan_sha256", "policy_sha256",
    "risk_sha256", "source_revision", "source_tree_sha256",
)

FIXTURE_PATH = "docs/contracts/fixtures/proposal-bound-grant-request-v1.json"
