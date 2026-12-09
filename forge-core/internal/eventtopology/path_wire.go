package eventtopology

import "forgeos/forge-core/internal/projectsnapshot"

const (
	declaredPathAPI    = "forgeos.governance.source-bound-declared-event-impact-paths/v1"
	declaredPathDomain = "forgeos.governance.source-bound-declared-event-impact-paths.v1\x00"
)

type declaredPathReport struct {
	ActualConsumerStatus  string                 `json:"actual_consumer_status"`
	APIVersion            string                 `json:"api_version"`
	Atomic                bool                   `json:"atomic"`
	Authority             string                 `json:"authority"`
	Canonicalization      string                 `json:"canonicalization"`
	Documents             []pathDocumentEvidence `json:"documents"`
	Edges                 []pathEdge             `json:"edges"`
	EventSupportStatus    string                 `json:"event_support_status"`
	FreshnessStatus       string                 `json:"freshness_status"`
	G3Eligible            bool                   `json:"g3_eligible"`
	Handoffs              pathHandoffEvidence    `json:"handoffs"`
	Nodes                 []*endpointEvidence    `json:"nodes"`
	ProjectID             string                 `json:"project_id"`
	ReportSHA256          string                 `json:"report_sha256"`
	RequiresInvestigation bool                   `json:"requires_investigation"`
	Routes                []pathRouteEvidence    `json:"routes"`
	RunID                 string                 `json:"run_id"`
	Seeds                 []pathSeed             `json:"seeds"`
	SourceEnvelopeSHA256  string                 `json:"source_envelope_sha256"`
	SourceManifestSHA256  string                 `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string                 `json:"source_snapshot_sha256"`
	SystemImpactStatus    string                 `json:"system_impact_status"`
	TraversalScope        string                 `json:"traversal_scope"`
}

func newDeclaredPathReport(spine projectsnapshot.Envelope) declaredPathReport {
	return declaredPathReport{
		ActualConsumerStatus: "not_observed", APIVersion: declaredPathAPI, Authority: "none",
		Canonicalization: "forgeos.canonical-json/v1", EventSupportStatus: "unknown", FreshnessStatus: "unknown",
		Nodes: []*endpointEvidence{}, ProjectID: spine.Snapshot.ProjectID, RequiresInvestigation: true, RunID: spine.Snapshot.RunID,
		Seeds: []pathSeed{}, SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256, SourceSnapshotSHA256: spine.Snapshot.SnapshotSHA256,
		SystemImpactStatus: "unknown", TraversalScope: "selected_bound_declarations_only",
	}
}

func sealDeclaredPathReport(report declaredPathReport) ([]byte, error) {
	report.ReportSHA256 = ""
	raw, err := encodeCanonical(report)
	if err != nil {
		return nil, err
	}
	report.ReportSHA256 = domainDigest(declaredPathDomain, raw)
	return encodeCanonical(report)
}
