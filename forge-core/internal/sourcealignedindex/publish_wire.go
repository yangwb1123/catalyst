package sourcealignedindex

import (
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	httpEventBridgeAPI    = "forgeos.governance.source-bound-http-event-impact-paths/v1"
	httpEventBridgeDomain = "forgeos.governance.source-bound-http-event-impact-paths.v1\x00"
	declaredPublishDomain = "forgeos.governance.declared-publish-association.identity.v1\x00"
)

type bridgeNativeIdentity struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ReportSHA256   string `json:"report_sha256"`
}

type declaredPublishEdge struct {
	EdgeID     string `json:"edge_id"`
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	ToNodeID   string `json:"to_node_id"`
}

type httpEventBridgeWire struct {
	APIVersion            string               `json:"api_version"`
	Association           *bindingProof        `json:"association"`
	Atomic                bool                 `json:"atomic"`
	Authority             string               `json:"authority"`
	Bridge                *declaredPublishEdge `json:"bridge"`
	Canonicalization      string               `json:"canonicalization"`
	DeliveryStatus        string               `json:"delivery_status"`
	Event                 bridgeNativeIdentity `json:"event"`
	EventMatch            *eventPublishMatch   `json:"event_match"`
	FreshnessStatus       string               `json:"freshness_status"`
	G3Eligible            bool                 `json:"g3_eligible"`
	HTTP                  bridgeNativeIdentity `json:"http"`
	HTTPPrefix            *impactPath          `json:"http_prefix"`
	ProjectID             string               `json:"project_id"`
	ReportSHA256          string               `json:"report_sha256"`
	RequiresInvestigation bool                 `json:"requires_investigation"`
	RunID                 string               `json:"run_id"`
	SourceEnvelopeSHA256  string               `json:"source_envelope_sha256"`
	SourceManifestSHA256  string               `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string               `json:"source_snapshot_sha256"`
	SystemImpactStatus    string               `json:"system_impact_status"`
	TraceStatus           string               `json:"trace_status"`
	Unknown               []string             `json:"unknown_reason_codes"`
}

func newHTTPEventBridgeWire(spine projectsnapshot.Envelope, http, event bridgeNativeIdentity, proof *bindingProof) httpEventBridgeWire {
	return httpEventBridgeWire{
		APIVersion: httpEventBridgeAPI, Association: proof, Authority: "none",
		Canonicalization: "forgeos.canonical-json/v1", DeliveryStatus: "not_observed",
		Event: event, FreshnessStatus: "unknown", HTTP: http, ProjectID: spine.Snapshot.ProjectID,
		RequiresInvestigation: true, RunID: spine.Snapshot.RunID, SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256, SourceSnapshotSHA256: spine.Snapshot.SnapshotSHA256,
		SystemImpactStatus: "unknown", TraceStatus: "unknown",
		Unknown: []string{"runtime_event_delivery_not_observed", "system_impact_not_established"},
	}
}

func newDeclaredPublishEdge(proof bindingProof, project, from, to string) (declaredPublishEdge, error) {
	key, err := encodeCanonicalWire(struct {
		AssociationPath      string `json:"association_path"`
		AssociationRawSHA256 string `json:"association_raw_sha256"`
		FromNodeID           string `json:"from_node_id"`
		ProjectID            string `json:"project_id"`
		ToNodeID             string `json:"to_node_id"`
	}{proof.Path, proof.ContentSHA256, from, project, to})
	if err != nil {
		return declaredPublishEdge{}, err
	}
	return declaredPublishEdge{
		EdgeID:     "declared-publish-association-" + domainDigest(declaredPublishDomain, key),
		FromNodeID: from, Relation: "declared_publish_association", ToNodeID: to,
	}, nil
}

func sealHTTPEventBridge(report httpEventBridgeWire) ([]byte, error) {
	slices.Sort(report.Unknown)
	report.Unknown = slices.Compact(report.Unknown)
	report.ReportSHA256 = ""
	raw, err := encodeCanonicalWire(report)
	if err != nil {
		return nil, err
	}
	report.ReportSHA256 = domainDigest(httpEventBridgeDomain, raw)
	return encodeCanonicalWire(report)
}
