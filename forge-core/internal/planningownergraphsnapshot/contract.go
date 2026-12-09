// Package planningownergraphsnapshot projects an exact planning ownership
// projection and an exact bounded project-source snapshot into one deliberately
// partial, authority-neutral owner graph. It never reads ambient state.
package planningownergraphsnapshot

const (
	canonicalization = "forgeos.canonical-json/v1"
	requestVersion   = "forgeos.governance.planning-capability-owner-graph-snapshot-projection-request/v1"
	envelopeVersion  = "forgeos.governance.planning-capability-owner-graph-snapshot-projection/v1"
	snapshotVersion  = "forgeos.governance.planning-capability-owner-graph-snapshot/v1"
	profileID        = "planning-capability-owner-partial-graph-snapshot-v1"

	extractorType    = "planning_capability_owner_graph_snapshot_projector"
	extractorVersion = "v1"
	producerID       = "forgeos.planning-capability-owner-graph-snapshot-projector"
	producerType     = "tool"
	producerVersion  = "v1"

	ownershipSourceType = "planning_capability_ownership_projection"
	projectSourceType   = "project_source_snapshot"
	catalogPath         = "docs/design/ai-engineering-os/capability-catalog.v1.yml"
	mappingPath         = "docs/design/ai-engineering-os/capability-skill-map.v1.yml"
)

const resultText = "PROJECTED_PLANNING_CAPABILITY_OWNER_PARTIAL_GRAPH_SNAPSHOT (exact planning ownership projection cross-bound to exact bounded project-source snapshot entries; declared Skill-package owner/fine-capability ownership topology only; owner_policy coverage partial and system/freshness unknown; no physical Skill resolution, owner/source authentication, policy semantics, complete system knowledge, impact, cost/risk, G3, truth, authority, completion, persistence, execution, or effect attestation)"

const (
	requestDomain           = "forgeos.governance.planning-capability-owner-graph-snapshot-projection-request.v1"
	sourceIdentityDomain    = "forgeos.governance.planning-capability-owner-graph-snapshot-source-identity.v1"
	sourceDomain            = "forgeos.governance.planning-capability-owner-graph-snapshot-source.v1"
	sourceSetDomain         = "forgeos.governance.planning-capability-owner-graph-snapshot-source-set.v1"
	extractorIdentityDomain = "forgeos.governance.planning-capability-owner-graph-snapshot-extractor-identity.v1"
	extractorDomain         = "forgeos.governance.planning-capability-owner-graph-snapshot-extractor.v1"
	extractorSetDomain      = "forgeos.governance.planning-capability-owner-graph-snapshot-extractor-set.v1"
	nodeIdentityDomain      = "forgeos.governance.planning-capability-owner-graph-snapshot-node-identity.v1"
	nodeDomain              = "forgeos.governance.planning-capability-owner-graph-snapshot-node.v1"
	nodeSetDomain           = "forgeos.governance.planning-capability-owner-graph-snapshot-node-set.v1"
	edgeIdentityDomain      = "forgeos.governance.planning-capability-owner-graph-snapshot-edge-identity.v1"
	edgeDomain              = "forgeos.governance.planning-capability-owner-graph-snapshot-edge.v1"
	edgeSetDomain           = "forgeos.governance.planning-capability-owner-graph-snapshot-edge-set.v1"
	unresolvedNodeSetDomain = "forgeos.governance.planning-capability-owner-graph-snapshot-unresolved-node-set.v1"
	unresolvedEdgeSetDomain = "forgeos.governance.planning-capability-owner-graph-snapshot-unresolved-edge-set.v1"
	crosswalkSetDomain      = "forgeos.governance.planning-capability-owner-graph-snapshot-adr-0062-node-crosswalk-set.v1"
	coverageDomain          = "forgeos.governance.planning-capability-owner-graph-snapshot-coverage.v1"
	snapshotIdentityDomain  = "forgeos.governance.planning-capability-owner-graph-snapshot-identity.v1"
	snapshotDomain          = "forgeos.governance.planning-capability-owner-graph-snapshot-snapshot.v1"
	envelopeDomain          = "forgeos.governance.planning-capability-owner-graph-snapshot-projection.v1"
)

const (
	maxOwnershipBytes       = 4 << 20
	maxOwnershipBase64Bytes = 5_592_406
	maxProjectBytes         = 32 << 20
	maxProjectBase64Bytes   = 44_739_243
	maxRequestBytes         = 52 << 20
	maxSnapshotBytes        = 16 << 20
	maxEnvelopeBytes        = 72 << 20
	maxOwners               = 64
	maxCapabilities         = 512
	maxNodes                = 576
	maxEdges                = 512
	maxAggregateLocators    = 2_112
	maxIdentifierBytes      = 160
)

var surfaceNames = []string{
	"adr_decision", "api_event_contract", "business_domain",
	"data_schema_migration", "deployment_environment", "go_module_package_lexical",
	"operations_runtime_signal", "other_language_module_package", "owner_policy",
	"symbol_call_runtime", "test_verification",
}

var ownerCoverageReasons = []string{
	"complete_declared_primary_owner_coverage_for_supplied_sources_only",
	"declared_planning_primary_ownership_only",
	"logical_adapter_physical_resolution_not_performed",
	"owner_authentication_not_attested",
	"ownership_authority_not_attested",
	"policy_semantics_not_observed",
	"project_source_snapshot_currentness_unknown",
	"skill_availability_not_evaluated",
	"source_observation_not_atomic_snapshot",
}

var freshnessReasons = []string{
	"project_source_snapshot_capture_time_not_observed",
	"project_source_snapshot_currentness_unknown",
	"source_observation_not_atomic_snapshot",
	"temporal_attestation_not_provided",
}

var systemUnknownReasons = []string{
	"complete_system_knowledge_graph_not_observed",
	"freshness_not_attested",
	"impact_cost_risk_not_assessed",
	"owner_authentication_not_attested",
	"owner_skill_physical_resolution_not_performed",
	"policy_semantics_not_observed",
	"project_source_snapshot_currentness_unknown",
	"source_observation_not_atomic_snapshot",
}
