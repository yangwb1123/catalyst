package sourcealignedindex

import "forgeos/forge-core/internal/projectsnapshot"

const (
	observationOverlayAPI    = "forgeos.governance.source-aligned-observation-overlay/v1"
	observationOverlayDomain = "forgeos.governance.source-aligned-observation-overlay.v1\x00"
)

type overlayAttachment struct {
	APIVersion        string     `json:"api_version"`
	ArtifactSHA256    string     `json:"artifact_sha256"`
	NativeSHA256      string     `json:"native_sha256"`
	ObservationStatus string     `json:"observation_status"`
	Profile           string     `json:"profile"`
	Witnesses         []preimage `json:"witnesses"`
}

type overlayBaseIndex struct {
	APIVersion     string `json:"api_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	IndexSHA256    string `json:"index_sha256"`
}

type observationOverlayWire struct {
	APIVersion               string              `json:"api_version"`
	Atomic                   bool                `json:"atomic"`
	Attachments              []overlayAttachment `json:"attachments"`
	Authority                string              `json:"authority"`
	BaseIndex                overlayBaseIndex    `json:"base_index"`
	Canonicalization         string              `json:"canonicalization"`
	CoverageAggregation      string              `json:"coverage_aggregation"`
	CrossSurfaceDependencies string              `json:"cross_surface_dependencies"`
	FreshnessStatus          string              `json:"freshness_status"`
	G3Eligible               bool                `json:"g3_eligible"`
	InvestigationRequired    bool                `json:"investigation_required"`
	OverlaySHA256            string              `json:"overlay_sha256"`
	ProjectID                string              `json:"project_id"`
	RunID                    string              `json:"run_id"`
	SourceAlignment          string              `json:"source_alignment"`
	SourceEnvelopeSHA256     string              `json:"source_envelope_sha256"`
	SourceManifestSHA256     string              `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string              `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string              `json:"system_knowledge_status"`
}

func newObservationOverlay(spine projectsnapshot.Envelope, index *ExtendedProjection, attachments []overlayAttachment) observationOverlayWire {
	return observationOverlayWire{
		APIVersion: observationOverlayAPI, Attachments: attachments, Authority: "none",
		BaseIndex:        overlayBaseIndex{APIVersion: extendedAPI, ArtifactSHA256: rawDigest(index.wire), IndexSHA256: index.view.IndexSHA256},
		Canonicalization: "forgeos.canonical-json/v1", CoverageAggregation: "not_performed",
		CrossSurfaceDependencies: "unknown", FreshnessStatus: "unknown", InvestigationRequired: true,
		ProjectID: spine.Snapshot.ProjectID, RunID: spine.Snapshot.RunID,
		SourceAlignment: "matched_input_preimages", SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256, SourceSnapshotSHA256: spine.Snapshot.SnapshotSHA256,
		SystemKnowledgeStatus: "unknown",
	}
}

func sealObservationOverlay(value observationOverlayWire) ([]byte, error) {
	value.OverlaySHA256 = ""
	preimage, err := encodeCanonicalWire(value)
	if err != nil {
		return nil, err
	}
	value.OverlaySHA256 = domainDigest(observationOverlayDomain, preimage)
	return encodeCanonicalWire(value)
}
