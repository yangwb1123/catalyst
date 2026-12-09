"""Frozen vocabulary and limits for GrantRequestSet v1."""

CANONICALIZATION = "forgeos.canonical-json/v1"
SET_API = "forgeos.aadm.grant-request-set/v1"
SET_KIND = "GrantRequestSet"
SET_MODE = "authority_neutral_proposal_bound_preissuance_aggregation_only"
SET_DOMAIN = b"forgeos.aadm.grant-request-set.v1\0"
SET_PREFIX = "grant-request-set-"
SUCCESS_MARKER = "STRUCTURALLY_VALID_GRANT_REQUEST_SET_V1"

MAX_SET_BYTES = 67_108_864
MAX_ENTRIES = 64
MAX_DEPTH = 20
MAX_FIELDS = 64
MAX_ARRAY_ITEMS = 256
MAX_STRING_BYTES = 16_384
MAX_JSON_NODES = 1_000_000

SET_FIELDS = {
    "aggregate_budget", "api_version", "approval_authentication_state",
    "attestations", "authorization_decision", "bindings", "budget_evaluation_state",
    "canonicalization", "entries", "expires_at_unix_ms",
    "final_risk_evaluation_state", "grant_authentication_state",
    "grant_issuance_state", "grant_relation_matrix", "idempotency_key",
    "issuance_phase", "kind", "persistence", "policy_evaluation_state",
    "proposal_binding_state", "request_set_id", "request_set_mode",
    "request_set_sha256", "requested_at_unix_ms", "requester_authentication_state",
    "scope_evaluation_state", "separation_of_duty_evaluation_state",
}
ENTRY_FIELDS = {"proposal_bound_grant_request", "requested_action", "transaction"}
RELATION_FIELDS = {"primary_request_sha256", "request_role", "request_sha256"}
BINDING_FIELDS = {
    "context_sha256", "impact_sha256", "plan_sha256", "policy_sha256",
    "risk_sha256", "source_revision", "source_tree_sha256",
}
BUDGET_FIELDS = (
    "max_calls", "max_cost_usd_micros", "max_input_tokens", "max_network_bytes",
    "max_output_bytes", "max_output_tokens", "timeout_ms",
)
USAGE_PAIRS = (
    ("max_calls", "call_count"), ("max_cost_usd_micros", "cost_usd_micros"),
    ("max_input_tokens", "input_tokens"), ("max_network_bytes", "network_bytes"),
    ("max_output_bytes", "output_bytes"), ("max_output_tokens", "output_tokens"),
    ("timeout_ms", "timeout_ms"),
)
COMMON_BINDING_FIELDS = (
    "context_sha256", "policy_sha256", "source_revision", "source_tree_sha256",
)
COHORT_TASK_FIELDS = (
    "change_id", "environment_class", "environment_id", "project_id", "run_id",
)
ROLE_VALUES = ("compensation", "primary", "verifier")
FIXTURE_PATH = "docs/contracts/fixtures/grant-request-set-v1.json"

