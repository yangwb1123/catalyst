package assessmentinput

import (
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const partialGraphAPI = "forgeos.governance.source-aligned-partial-observation-index/v2"

type partialGraphIdentity struct {
	APIVersion           string `json:"api_version"`
	IndexSHA256          string `json:"index_sha256"`
	ProjectID            string `json:"project_id"`
	RunID                string `json:"run_id"`
	SourceEnvelopeSHA256 string `json:"source_envelope_sha256"`
	SourceManifestSHA256 string `json:"source_manifest_sha256"`
	SourceSnapshotSHA256 string `json:"source_snapshot_sha256"`
}

type graphEvidence struct {
	ArtifactSHA256        string `json:"artifact_sha256"`
	FreshnessStatus       string `json:"freshness_status"`
	IndexSHA256           string `json:"index_sha256"`
	Status                string `json:"status"`
	SystemKnowledgeStatus string `json:"system_knowledge_status"`
}

func projectGraph(index *sourcealignedindex.ExtendedProjection, spine projectsnapshot.Envelope) (graphEvidence, error) {
	result := graphEvidence{Status: "not_observed", FreshnessStatus: "unknown", SystemKnowledgeStatus: "unknown"}
	if index == nil {
		return result, nil
	}
	raw := index.JSON()
	var selected partialGraphIdentity
	if len(raw) == 0 || len(raw) > maxWireBytes ||
		json.Unmarshal(raw, &selected) != nil || selected.APIVersion != partialGraphAPI ||
		!validDigest(selected.IndexSHA256) {
		return graphEvidence{}, fmt.Errorf("requires an opaque initialized v2 partial index")
	}
	if selected.ProjectID != spine.Snapshot.ProjectID {
		return graphEvidence{}, fmt.Errorf("partial index belonged to a different declared project")
	}
	if selected.RunID != spine.Snapshot.RunID || selected.SourceEnvelopeSHA256 != spine.EnvelopeSHA256 ||
		selected.SourceManifestSHA256 != spine.Snapshot.SourceManifestSHA256 ||
		selected.SourceSnapshotSHA256 != spine.Snapshot.SnapshotSHA256 {
		result.Status = "index_not_bound_to_capture"
		return result, nil
	}
	result.Status = "source_bound_partial_only"
	result.ArtifactSHA256, result.IndexSHA256 = rawDigest(raw), selected.IndexSHA256
	return result, nil
}
