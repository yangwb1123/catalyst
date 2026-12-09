package planningownergraphsnapshot

import "fmt"

type ownershipSourceIdentity struct {
	OwnershipProjectionAPIVersion    string `json:"ownership_projection_api_version"`
	OwnershipProjectionMode          string `json:"ownership_projection_mode"`
	OwnershipProjectionRequestSHA256 string `json:"ownership_projection_request_sha256"`
	OwnershipProjectionSHA256        string `json:"ownership_projection_sha256"`
	OwnershipProjectionStatus        string `json:"ownership_projection_status"`
	SourceType                       string `json:"source_type"`
}

type projectSourceIdentity struct {
	Atomic                    bool   `json:"atomic"`
	Currentness               string `json:"currentness"`
	Freshness                 string `json:"freshness"`
	ProductionAPIVersion      string `json:"production_api_version"`
	ProductionEnvelopeSHA256  string `json:"production_envelope_sha256"`
	ProfileID                 string `json:"profile_id"`
	ProjectID                 string `json:"project_id"`
	ProjectSnapshotAPIVersion string `json:"project_snapshot_api_version"`
	ProjectSnapshotID         string `json:"project_snapshot_id"`
	ProjectSnapshotSHA256     string `json:"project_snapshot_sha256"`
	RunID                     string `json:"run_id"`
	SourceManifestSHA256      string `json:"source_manifest_sha256"`
	SourceRevision            string `json:"source_revision"`
	SourceType                string `json:"source_type"`
	SystemCompleteness        string `json:"system_completeness"`
}

type extractorIdentity struct {
	ExtractorType      string   `json:"extractor_type"`
	ExtractorVersion   string   `json:"extractor_version"`
	InputSourceIDs     []string `json:"input_source_ids"`
	ProducerID         string   `json:"producer_id"`
	ProducerType       string   `json:"producer_type"`
	ProducerVersion    string   `json:"producer_version"`
	ProjectorProfileID string   `json:"projector_profile_id"`
}

type nodeIdentity struct {
	IdentityNamespace       string   `json:"identity_namespace"`
	IdentityProfileID       string   `json:"identity_profile_id"`
	NodeType                string   `json:"node_type"`
	ProjectID               string   `json:"project_id"`
	QualifiedNameComponents []string `json:"qualified_name_components"`
}

type edgeIdentity struct {
	CategoryAxes          []string `json:"category_axes"`
	FromNodeID            string   `json:"from_node_id"`
	IdentityProfileID     string   `json:"identity_profile_id"`
	ImportDiscriminator   *string  `json:"import_discriminator"`
	ParallelDiscriminator string   `json:"parallel_discriminator"`
	Relation              string   `json:"relation"`
	SourceRole            *string  `json:"source_role"`
	ToNodeID              string   `json:"to_node_id"`
}

type snapshotIdentity struct {
	CoverageSHA256          string `json:"coverage_sha256"`
	CrosswalkSetSHA256      string `json:"crosswalk_set_sha256"`
	EdgeSetSHA256           string `json:"edge_set_sha256"`
	ExtractorSetSHA256      string `json:"extractor_set_sha256"`
	NodeSetSHA256           string `json:"node_set_sha256"`
	ProfileID               string `json:"profile_id"`
	ProjectID               string `json:"project_id"`
	RequestSHA256           string `json:"request_sha256"`
	SourceSetSHA256         string `json:"source_set_sha256"`
	UnresolvedEdgeSetSHA256 string `json:"unresolved_edge_set_sha256"`
	UnresolvedNodeSetSHA256 string `json:"unresolved_node_set_sha256"`
}

type projector struct {
	capabilityNodeIDs map[string]string
	extractor         Extractor
	identityDigests   map[string]string
	inputs            joinedInputs
	nodesByID         map[string]Node
	ownerNodeIDs      map[string]string
	projectSource     Source
	sourceIDs         []string
	sources           []Source
}

func (value *projector) claimIdentity(kind, digest, id string) error {
	if digest == "" || id == "" {
		return fmt.Errorf("%s identity is empty", kind)
	}
	if prior, exists := value.identityDigests[digest]; exists {
		return fmt.Errorf("%s identity digest collides with %s", kind, prior)
	}
	value.identityDigests[digest] = kind
	return nil
}

func cloneStrings(values []string) []string {
	return append([]string(nil), values...)
}

func cloneLocators(values []SourceLocator) []SourceLocator {
	result := make([]SourceLocator, len(values))
	for index, value := range values {
		result[index] = value
		if value.ContentSHA256 != nil {
			content := *value.ContentSHA256
			result[index].ContentSHA256 = &content
		}
	}
	return result
}

func cloneSources(values []Source) []Source {
	result := append([]Source(nil), values...)
	for index := range result {
		if result[index].Atomic != nil {
			atomic := *result[index].Atomic
			result[index].Atomic = &atomic
		}
	}
	return result
}
