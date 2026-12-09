package sourcealignedindex

import (
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	impactAPI    = "forgeos.governance.source-bound-http-contract-impact-prescan/v1"
	impactDomain = "forgeos.governance.source-bound-http-contract-impact-prescan.v1\x00"
)

type impactWire struct {
	APIVersion                string                               `json:"api_version"`
	Binding                   *bindingProof                        `json:"binding"`
	Canonicalization          string                               `json:"canonicalization"`
	Contract                  *contractEvidence                    `json:"contract"`
	FreshnessStatus           string                               `json:"freshness_status"`
	GoArtifactSHA256          string                               `json:"go_artifact_sha256"`
	ImpactStatus              string                               `json:"impact_status"`
	IndexSHA256               string                               `json:"index_sha256"`
	IndexSourceEnvelopeSHA256 string                               `json:"index_source_envelope_sha256"`
	NativeNodes               []golexicalhttp.OverlayNode          `json:"native_nodes"`
	Paths                     []impactPath                         `json:"paths"`
	ProjectID                 string                               `json:"project_id"`
	ReportSHA256              string                               `json:"report_sha256"`
	RequiresInvestigation     bool                                 `json:"requires_investigation"`
	Selector                  ContractOperation                    `json:"selector"`
	SourceEnvelopeSHA256      string                               `json:"source_envelope_sha256"`
	TestReferences            []golexicalhttp.OverlayTestReference `json:"test_references"`
	TraceStatus               string                               `json:"trace_status"`
	Unknown                   []string                             `json:"unknown_reason_codes"`
}

func newImpactReport(index *ExtendedProjection, envelope projectsnapshot.Envelope, selector ContractOperation) impactWire {
	return impactWire{
		APIVersion: impactAPI, Canonicalization: "forgeos.canonical-json/v1",
		FreshnessStatus: "unknown", ImpactStatus: "unknown", TraceStatus: "unknown",
		GoArtifactSHA256: rawDigest(index.goView), IndexSHA256: index.view.IndexSHA256,
		IndexSourceEnvelopeSHA256: index.view.SourceEnvelopeSHA256,
		NativeNodes:               []golexicalhttp.OverlayNode{}, Paths: []impactPath{},
		ProjectID: index.view.ProjectID, RequiresInvestigation: true, Selector: selector,
		SourceEnvelopeSHA256: envelope.EnvelopeSHA256, TestReferences: []golexicalhttp.OverlayTestReference{},
		Unknown: []string{
			"compatibility_not_evaluated", "remaining_cross_surface_impact_not_established",
		},
	}
}
