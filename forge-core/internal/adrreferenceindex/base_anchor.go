package adrreferenceindex

import (
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourcealignedindex"
)

const extendedAPI = "forgeos.governance.source-aligned-partial-observation-index/v2"

type baseAnchor struct {
	APIVersion           string `json:"api_version"`
	ArtifactSHA256       string `json:"-"`
	IndexSHA256          string `json:"index_sha256"`
	ProjectID            string `json:"project_id"`
	RunID                string `json:"run_id"`
	SourceEnvelopeSHA256 string `json:"source_envelope_sha256"`
	SourceManifestSHA256 string `json:"source_manifest_sha256"`
	SourceSnapshotSHA256 string `json:"source_snapshot_sha256"`
}

// Only opaque results produced by sourcealignedindex reach this boundary.
// Caller-supplied index bytes and replay expectations cannot seed the anchor.
func readBaseAnchor(base *sourcealignedindex.ExtendedProjection) (baseAnchor, error) {
	raw := base.JSON()
	if len(raw) == 0 || len(raw) > maxWireBytes {
		return baseAnchor{}, fmt.Errorf("ADR reference index requires an opaque extended source index")
	}
	var anchor baseAnchor
	if err := json.Unmarshal(raw, &anchor); err != nil {
		return baseAnchor{}, fmt.Errorf("decode opaque ADR reference base: %w", err)
	}
	if anchor.APIVersion != extendedAPI || anchor.ProjectID == "" || anchor.RunID == "" ||
		!isADRReferenceDigest(anchor.IndexSHA256) || !isADRReferenceDigest(anchor.SourceEnvelopeSHA256) ||
		!isADRReferenceDigest(anchor.SourceManifestSHA256) || !isADRReferenceDigest(anchor.SourceSnapshotSHA256) {
		return baseAnchor{}, fmt.Errorf("opaque extended source index lacks the exact ADR capture anchor")
	}
	anchor.ArtifactSHA256 = rawDigest(raw)
	return anchor, nil
}
