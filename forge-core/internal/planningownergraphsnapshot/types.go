package planningownergraphsnapshot

type Request struct {
	APIVersion                            string `json:"api_version"`
	Canonicalization                      string `json:"canonicalization"`
	OwnershipProjectionBase64URL          string `json:"ownership_projection_base64url"`
	OwnershipProjectionSHA256             string `json:"ownership_projection_sha256"`
	ProjectID                             string `json:"project_id"`
	ProjectSourceSnapshotEnvelopeSHA256   string `json:"project_source_snapshot_envelope_sha256"`
	ProjectSourceSnapshotProductionBase64 string `json:"project_source_snapshot_production_base64url"`
	ProjectorProfileID                    string `json:"projector_profile_id"`
	RequestSHA256                         string `json:"request_sha256"`
	RunID                                 string `json:"run_id"`
}

// Source is a strict tagged union. Ownership-only and project-only fields are
// omitted from the other variant; common identity/seal fields are always set.
type Source struct {
	Atomic                           *bool  `json:"atomic,omitempty"`
	Currentness                      string `json:"currentness,omitempty"`
	Freshness                        string `json:"freshness,omitempty"`
	OwnershipProjectionAPIVersion    string `json:"ownership_projection_api_version,omitempty"`
	OwnershipProjectionMode          string `json:"ownership_projection_mode,omitempty"`
	OwnershipProjectionRequestSHA256 string `json:"ownership_projection_request_sha256,omitempty"`
	OwnershipProjectionSHA256        string `json:"ownership_projection_sha256,omitempty"`
	OwnershipProjectionStatus        string `json:"ownership_projection_status,omitempty"`
	ProductionAPIVersion             string `json:"production_api_version,omitempty"`
	ProductionEnvelopeSHA256         string `json:"production_envelope_sha256,omitempty"`
	ProfileID                        string `json:"profile_id,omitempty"`
	ProjectID                        string `json:"project_id,omitempty"`
	ProjectSnapshotAPIVersion        string `json:"project_snapshot_api_version,omitempty"`
	ProjectSnapshotID                string `json:"project_snapshot_id,omitempty"`
	ProjectSnapshotSHA256            string `json:"project_snapshot_sha256,omitempty"`
	RunID                            string `json:"run_id,omitempty"`
	SourceID                         string `json:"source_id"`
	SourceIdentitySHA256             string `json:"source_identity_sha256"`
	SourceManifestSHA256             string `json:"source_manifest_sha256,omitempty"`
	SourceRevision                   string `json:"source_revision,omitempty"`
	SourceSHA256                     string `json:"source_sha256"`
	SourceType                       string `json:"source_type"`
	SystemCompleteness               string `json:"system_completeness,omitempty"`
}

type Extractor struct {
	ExtractorID             string   `json:"extractor_id"`
	ExtractorIdentitySHA256 string   `json:"extractor_identity_sha256"`
	ExtractorSHA256         string   `json:"extractor_sha256"`
	ExtractorType           string   `json:"extractor_type"`
	ExtractorVersion        string   `json:"extractor_version"`
	InputSourceIDs          []string `json:"input_source_ids"`
	ProducerID              string   `json:"producer_id"`
	ProducerType            string   `json:"producer_type"`
	ProducerVersion         string   `json:"producer_version"`
	ProjectorProfileID      string   `json:"projector_profile_id"`
}

type SourceLocator struct {
	ContentSHA256 *string `json:"content_sha256"`
	Path          string  `json:"path"`
	Role          string  `json:"role"`
	SourceID      string  `json:"source_id"`
}

type Node struct {
	ClaimRecordIDs          []string        `json:"claim_record_ids"`
	DataClassification      string          `json:"data_classification"`
	EpistemicStatus         string          `json:"epistemic_status"`
	EvidenceRecordIDs       []string        `json:"evidence_record_ids"`
	ExtractorSHA256s        []string        `json:"extractor_sha256s"`
	FreshnessStatus         string          `json:"freshness_status"`
	IdentityNamespace       string          `json:"identity_namespace"`
	IdentityProfileID       string          `json:"identity_profile_id"`
	LifecycleStatus         string          `json:"lifecycle_status"`
	NodeID                  string          `json:"node_id"`
	NodeIdentitySHA256      string          `json:"node_identity_sha256"`
	NodeSHA256              string          `json:"node_sha256"`
	NodeType                string          `json:"node_type"`
	OwnerNodeIDs            []string        `json:"owner_node_ids"`
	OwnerStatus             string          `json:"owner_status"`
	ProjectID               string          `json:"project_id"`
	ProvenanceStatus        string          `json:"provenance_status"`
	QualifiedNameComponents []string        `json:"qualified_name_components"`
	SourceIDs               []string        `json:"source_ids"`
	SourceLocators          []SourceLocator `json:"source_locators"`
	ValidityStatus          string          `json:"validity_status"`
}

type Edge struct {
	CategoryAxes          []string        `json:"category_axes"`
	ClaimRecordIDs        []string        `json:"claim_record_ids"`
	DataClassification    string          `json:"data_classification"`
	EdgeID                string          `json:"edge_id"`
	EdgeIdentitySHA256    string          `json:"edge_identity_sha256"`
	EdgeSHA256            string          `json:"edge_sha256"`
	EpistemicStatus       string          `json:"epistemic_status"`
	EvidenceRecordIDs     []string        `json:"evidence_record_ids"`
	ExtractorSHA256s      []string        `json:"extractor_sha256s"`
	FreshnessStatus       string          `json:"freshness_status"`
	FromNodeID            string          `json:"from_node_id"`
	IdentityProfileID     string          `json:"identity_profile_id"`
	ImportDiscriminator   *string         `json:"import_discriminator"`
	LifecycleStatus       string          `json:"lifecycle_status"`
	OwnerNodeIDs          []string        `json:"owner_node_ids"`
	OwnerStatus           string          `json:"owner_status"`
	ParallelDiscriminator string          `json:"parallel_discriminator"`
	ProvenanceStatus      string          `json:"provenance_status"`
	Relation              string          `json:"relation"`
	SourceIDs             []string        `json:"source_ids"`
	SourceLocators        []SourceLocator `json:"source_locators"`
	SourceRole            *string         `json:"source_role"`
	ToNodeID              string          `json:"to_node_id"`
	ValidityStatus        string          `json:"validity_status"`
}

type Crosswalk struct {
	ADR0062NodeID     string `json:"adr_0062_node_id"`
	ADR0062NodeSHA256 string `json:"adr_0062_node_sha256"`
	GraphNodeID       string `json:"graph_node_id"`
}

type CoverageSurface struct {
	EdgeCount   int64    `json:"edge_count"`
	NodeCount   int64    `json:"node_count"`
	ReasonCodes []string `json:"reason_codes"`
	Status      string   `json:"status"`
	Surface     string   `json:"surface"`
}

type Coverage struct {
	Status       string            `json:"status"`
	SurfaceCount int64             `json:"surface_count"`
	Surfaces     []CoverageSurface `json:"surfaces"`
}

type Freshness struct {
	ExpiresAtUnixMS  *int64   `json:"expires_at_unix_ms"`
	ObservedAtUnixMS *int64   `json:"observed_at_unix_ms"`
	ReasonCodes      []string `json:"reason_codes"`
	Status           string   `json:"status"`
}

type emptyRecord struct{}

type Snapshot struct {
	ADR0062NodeCrosswalk     []Crosswalk   `json:"adr_0062_node_crosswalk"`
	APIVersion               string        `json:"api_version"`
	Canonicalization         string        `json:"canonicalization"`
	Coverage                 Coverage      `json:"coverage"`
	CoverageSHA256           string        `json:"coverage_sha256"`
	CrosswalkSetSHA256       string        `json:"crosswalk_set_sha256"`
	EdgeSetSHA256            string        `json:"edge_set_sha256"`
	Edges                    []Edge        `json:"edges"`
	ExtractorSetSHA256       string        `json:"extractor_set_sha256"`
	Extractors               []Extractor   `json:"extractors"`
	Freshness                Freshness     `json:"freshness"`
	NodeSetSHA256            string        `json:"node_set_sha256"`
	Nodes                    []Node        `json:"nodes"`
	ProfileID                string        `json:"profile_id"`
	ProjectID                string        `json:"project_id"`
	RequestSHA256            string        `json:"request_sha256"`
	Result                   string        `json:"result"`
	SnapshotID               string        `json:"snapshot_id"`
	SnapshotIdentitySHA256   string        `json:"snapshot_identity_sha256"`
	SnapshotSHA256           string        `json:"snapshot_sha256"`
	SourceSetSHA256          string        `json:"source_set_sha256"`
	Sources                  []Source      `json:"sources"`
	SystemKnowledgeStatus    string        `json:"system_knowledge_status"`
	SystemUnknownReasonCodes []string      `json:"system_unknown_reason_codes"`
	UnresolvedEdgeSetSHA256  string        `json:"unresolved_edge_set_sha256"`
	UnresolvedEdges          []emptyRecord `json:"unresolved_edges"`
	UnresolvedNodeSetSHA256  string        `json:"unresolved_node_set_sha256"`
	UnresolvedNodes          []emptyRecord `json:"unresolved_nodes"`
}

type Envelope struct {
	APIVersion       string   `json:"api_version"`
	Canonicalization string   `json:"canonicalization"`
	EnvelopeSHA256   string   `json:"envelope_sha256"`
	Request          Request  `json:"request"`
	Snapshot         Snapshot `json:"snapshot"`
}

type Production struct {
	envelope     Envelope
	envelopeJSON []byte
	requestJSON  []byte
	snapshotJSON []byte
}
