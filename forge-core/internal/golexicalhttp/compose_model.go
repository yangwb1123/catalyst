package golexicalhttp

type OverlayNode struct {
	IdentityProfile string     `json:"identity_profile"`
	NodeID          string     `json:"node_id"`
	NodeType        string     `json:"node_type"`
	ProjectID       string     `json:"project_id"`
	Components      []string   `json:"qualified_name_components"`
	Evidence        []Evidence `json:"source_ranges"`
}

type OverlayEdge struct {
	Axis          string     `json:"category_axis"`
	EdgeID        string     `json:"edge_id"`
	FromID        string     `json:"from_node_id"`
	Discriminator string     `json:"parallel_discriminator"`
	Relation      string     `json:"relation"`
	Evidence      []Evidence `json:"source_ranges"`
	SourceRole    string     `json:"source_role"`
	ToID          string     `json:"to_node_id"`
}

// overlayRoute connects a literal operation selector to nodes with exact
// base-package membership. It does not resolve runtime mux behavior.
type overlayRoute struct {
	APINodeID         string `json:"api_node_id"`
	PackageNodeID     string `json:"base_package_node_id"`
	ConstructorNodeID string `json:"constructor_node_id"`
	HandlerNodeID     string `json:"handler_node_id"`
	Selection         Query  `json:"selection"`
}

// OverlayTestReference records a lexical test request in an exact ADR-0066
// source-set; it is neither verified_by nor a result of executing that test.
type OverlayTestReference struct {
	APINodeID            string   `json:"api_node_id"`
	TestSourceNodeID     string   `json:"base_test_source_set_node_id"`
	ReferenceEdgeID      string   `json:"reference_edge_id"`
	RequestHelper        Evidence `json:"request_helper"`
	Source               Evidence `json:"request_source_range"`
	RequestTargetLiteral string   `json:"request_target_literal"`
	RequestTargetShape   string   `json:"request_target_shape"`
	TestDefinition       Evidence `json:"test_definition"`
	TestNodeID           string   `json:"test_function_node_id"`
	TestServer           Evidence `json:"test_server"`
}

// Keep fields in ASCII JSON-key order; exact wire tests guard this order
// recursively rather than relying on reflection map marshaling in production.
type CompositeView struct {
	ADR0053ProductionSHA256 string                 `json:"adr_0053_production_sha256"`
	APIVersion              string                 `json:"api_version"`
	BaseEnvelopeBase64URL   string                 `json:"base_envelope_base64url"`
	BaseEnvelopeSHA256      string                 `json:"base_envelope_sha256"`
	BaseSnapshotSHA256      string                 `json:"base_snapshot_sha256"`
	Canonicalization        string                 `json:"canonicalization"`
	ViewSHA256              string                 `json:"composed_view_sha256"`
	FreshnessStatus         string                 `json:"freshness_status"`
	OverlayCoverage         []OverlayCoverage      `json:"overlay_coverage"`
	OverlayCoverageSHA256   string                 `json:"overlay_coverage_sha256"`
	OverlayEdgeSetSHA256    string                 `json:"overlay_edge_set_sha256"`
	OverlayEdges            []OverlayEdge          `json:"overlay_edges"`
	EpistemicStatus         string                 `json:"overlay_epistemic_status"`
	OverlayNodeSetSHA256    string                 `json:"overlay_node_set_sha256"`
	OverlayNodes            []OverlayNode          `json:"overlay_nodes"`
	ProjectID               string                 `json:"project_id"`
	Routes                  []overlayRoute         `json:"route_anchors"`
	SystemKnowledgeStatus   string                 `json:"system_knowledge_status"`
	TestReferences          []OverlayTestReference `json:"test_references"`
	Unknown                 []string               `json:"unknown_reason_codes"`
	MethodGaps              []composedMethodGap    `json:"unresolved_method_partitions"`
}

type OverlayCoverage struct {
	EdgeCount   int      `json:"overlay_edge_count"`
	NodeCount   int      `json:"overlay_node_count"`
	ReasonCodes []string `json:"reason_codes"`
	Status      string   `json:"status"`
	Surface     string   `json:"surface"`
}

type composedMethodGap struct {
	PackageNodeID string             `json:"base_package_node_id"`
	Gap           methodPartitionGap `json:"gap"`
}

// CompositeProjection owns the exact base graph plus source-rebuilt overlay
// records. Neither a supplied CompositeView nor naked graph bytes can create it.
type CompositeProjection struct {
	view CompositeView
}
