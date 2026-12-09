"""Frozen ADR-0138 APIs, domains, vocabulary, fields, and bounds."""

CANONICAL = "forgeos.canonical-json/v1"
REQUEST_API = (
    "forgeos.governance.planning-capability-owner-graph-snapshot-"
    "projection-request/v1"
)
ENVELOPE_API = (
    "forgeos.governance.planning-capability-owner-graph-snapshot-projection/v1"
)
SNAPSHOT_API = "forgeos.governance.planning-capability-owner-graph-snapshot/v1"
PROFILE_ID = "planning-capability-owner-partial-graph-snapshot-v1"
FIXTURE_API = (
    "forgeos.governance.planning-capability-owner-graph-snapshot.fixture/v1"
)
FIXTURE_PATH = (
    "docs/contracts/fixtures/graph-snapshot-planning-capability-owner-v1.json"
)
FIXTURE_SHA256 = "cf2be5e8bec4269106fe8f4e4f79a98a9969ebc37be9526861c3886129e15868"
SCHEMA_PATH = "docs/contracts/graph-snapshot-planning-capability-owner-v1.schema.json"
OWNERSHIP_FIXTURE_PATH = (
    "docs/contracts/fixtures/planning-capability-ownership-projection-v1.json"
)
CATALOG_PATH = "docs/design/ai-engineering-os/capability-catalog.v1.yml"
MAPPING_PATH = "docs/design/ai-engineering-os/capability-skill-map.v1.yml"

RESULT = (
    "PROJECTED_PLANNING_CAPABILITY_OWNER_PARTIAL_GRAPH_SNAPSHOT (exact planning "
    "ownership projection cross-bound to exact bounded project-source snapshot "
    "entries; declared Skill-package owner/fine-capability ownership topology only; "
    "owner_policy coverage partial and system/freshness unknown; no physical Skill "
    "resolution, owner/source authentication, policy semantics, complete system "
    "knowledge, impact, cost/risk, G3, truth, authority, completion, persistence, "
    "execution, or effect attestation)"
)
FIXTURE_SEMANTICS = (
    "PURE_CONTRACT_FIXTURE (deterministic caller-supplied exact upstream bytes; "
    "declared planning ownership topology only; partial/unknown and authority-free)"
)
CHECKED = (
    "VALID_PLANNING_CAPABILITY_OWNER_PARTIAL_GRAPH_SNAPSHOT_V1 "
    "(exact two-input declared ownership projection; partial/unknown; no authority)"
)

_DOMAIN_PREFIX = "forgeos.governance.planning-capability-owner-graph-snapshot-"
DOMAINS = {
    "request": (_DOMAIN_PREFIX + "projection-request.v1").encode() + b"\0",
    "source_identity": (_DOMAIN_PREFIX + "source-identity.v1").encode() + b"\0",
    "source": (_DOMAIN_PREFIX + "source.v1").encode() + b"\0",
    "source_set": (_DOMAIN_PREFIX + "source-set.v1").encode() + b"\0",
    "extractor_identity": (_DOMAIN_PREFIX + "extractor-identity.v1").encode() + b"\0",
    "extractor": (_DOMAIN_PREFIX + "extractor.v1").encode() + b"\0",
    "extractor_set": (_DOMAIN_PREFIX + "extractor-set.v1").encode() + b"\0",
    "node_identity": (_DOMAIN_PREFIX + "node-identity.v1").encode() + b"\0",
    "node": (_DOMAIN_PREFIX + "node.v1").encode() + b"\0",
    "node_set": (_DOMAIN_PREFIX + "node-set.v1").encode() + b"\0",
    "edge_identity": (_DOMAIN_PREFIX + "edge-identity.v1").encode() + b"\0",
    "edge": (_DOMAIN_PREFIX + "edge.v1").encode() + b"\0",
    "edge_set": (_DOMAIN_PREFIX + "edge-set.v1").encode() + b"\0",
    "unresolved_node_set": (_DOMAIN_PREFIX + "unresolved-node-set.v1").encode() + b"\0",
    "unresolved_edge_set": (_DOMAIN_PREFIX + "unresolved-edge-set.v1").encode() + b"\0",
    "crosswalk_set": (_DOMAIN_PREFIX + "adr-0062-node-crosswalk-set.v1").encode() + b"\0",
    "coverage": (_DOMAIN_PREFIX + "coverage.v1").encode() + b"\0",
    "snapshot_identity": (_DOMAIN_PREFIX + "identity.v1").encode() + b"\0",
    "snapshot": (_DOMAIN_PREFIX + "snapshot.v1").encode() + b"\0",
    "envelope": (_DOMAIN_PREFIX + "projection.v1").encode() + b"\0",
}

MAX_OWNERSHIP_BYTES = 4 << 20
MAX_OWNERSHIP_BASE64URL_BYTES = 5_592_406
MAX_PROJECT_SOURCE_BYTES = 32 << 20
MAX_PROJECT_SOURCE_BASE64URL_BYTES = 44_739_243
MAX_REQUEST_BYTES = 52 << 20
MAX_SNAPSHOT_BYTES = 16 << 20
MAX_ENVELOPE_BYTES = 72 << 20
MAX_FIXTURE_BYTES = 1 << 20
MAX_DEPTH = 16
MAX_FIELDS = 64
MAX_ARRAY_ITEMS = 2_112
MAX_STRING_BYTES = 52 << 20
MAX_IDENTIFIER_BYTES = 160
MAX_OWNERS = 64
MAX_CAPABILITIES = 512
MAX_NODES = 576
MAX_EDGES = 512
MAX_LOCATORS_PER_RECORD = 2
MAX_AGGREGATE_LOCATORS = 2_112
MIN_I64 = -(1 << 63)
MAX_I64 = (1 << 63) - 1

REQUEST_FIELDS = {
    "api_version", "canonicalization", "ownership_projection_base64url",
    "ownership_projection_sha256", "project_id",
    "project_source_snapshot_envelope_sha256",
    "project_source_snapshot_production_base64url", "projector_profile_id",
    "request_sha256", "run_id",
}
ENVELOPE_FIELDS = {
    "api_version", "canonicalization", "envelope_sha256", "request", "snapshot",
}
SNAPSHOT_FIELDS = {
    "adr_0062_node_crosswalk", "api_version", "canonicalization", "coverage",
    "coverage_sha256", "crosswalk_set_sha256", "edge_set_sha256", "edges",
    "extractor_set_sha256", "extractors", "freshness", "node_set_sha256",
    "nodes", "profile_id", "project_id", "request_sha256", "result",
    "snapshot_id", "snapshot_identity_sha256", "snapshot_sha256",
    "source_set_sha256", "sources", "system_knowledge_status",
    "system_unknown_reason_codes", "unresolved_edge_set_sha256",
    "unresolved_edges", "unresolved_node_set_sha256", "unresolved_nodes",
}
FIXTURE_FIELDS = {
    "api_version", "canonicalization", "expected", "fixture_semantics", "input",
}
FIXTURE_INPUT_FIELDS = {
    "ownership_fixture_sha256", "project_id", "run_id", "source_revision",
}
FIXTURE_EXPECTED_FIELDS = {
    "canonical_envelope_json", "coverage_sha256", "crosswalk_set_sha256",
    "edge_count", "edge_set_sha256", "envelope_sha256", "extractor_set_sha256",
    "node_count", "node_set_sha256", "request_sha256", "snapshot_id",
    "snapshot_identity_sha256", "snapshot_sha256", "source_set_sha256",
    "unresolved_edge_set_sha256", "unresolved_node_set_sha256",
}

SURFACES = [
    "adr_decision", "api_event_contract", "business_domain",
    "data_schema_migration", "deployment_environment", "go_module_package_lexical",
    "operations_runtime_signal", "other_language_module_package", "owner_policy",
    "symbol_call_runtime", "test_verification",
]
OWNER_POLICY_REASONS = [
    "complete_declared_primary_owner_coverage_for_supplied_sources_only",
    "declared_planning_primary_ownership_only",
    "logical_adapter_physical_resolution_not_performed",
    "owner_authentication_not_attested",
    "ownership_authority_not_attested",
    "policy_semantics_not_observed",
    "project_source_snapshot_currentness_unknown",
    "skill_availability_not_evaluated",
    "source_observation_not_atomic_snapshot",
]
FRESHNESS_REASONS = [
    "project_source_snapshot_capture_time_not_observed",
    "project_source_snapshot_currentness_unknown",
    "source_observation_not_atomic_snapshot",
    "temporal_attestation_not_provided",
]
SYSTEM_UNKNOWN_REASONS = [
    "complete_system_knowledge_graph_not_observed",
    "freshness_not_attested",
    "impact_cost_risk_not_assessed",
    "owner_authentication_not_attested",
    "owner_skill_physical_resolution_not_performed",
    "policy_semantics_not_observed",
    "project_source_snapshot_currentness_unknown",
    "source_observation_not_atomic_snapshot",
]
