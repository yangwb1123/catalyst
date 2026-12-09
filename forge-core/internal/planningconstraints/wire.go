package planningconstraints

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	wireAPI      = "forgeos.governance.planning-control-constraints-preview/v1"
	wireAPIV2    = "forgeos.governance.planning-control-constraints-preview/v2"
	wireDomain   = "forgeos.governance.planning-control-constraints-preview.v1\x00"
	wireDomainV2 = "forgeos.governance.planning-control-constraints-preview.v2\x00"
	maxWireBytes = 2 << 20
)

type prerequisiteEvidence struct {
	AssessmentArtifactSHA256 string `json:"assessment_artifact_sha256"`
	AssessmentReportSHA256   string `json:"assessment_report_sha256"`
	ContextPackageRawSHA256  string `json:"context_package_raw_sha256"`
	ContextSHA256            string `json:"context_sha256"`
	ContextSourceTreeSHA256  string `json:"context_source_tree_sha256"`
	ContextTreeAlignment     string `json:"context_tree_alignment"`
	DesignBindingsSHA256     string `json:"design_bindings_sha256"`
	DesignManifestRawSHA256  string `json:"design_manifest_raw_sha256"`
	GraphStatus              string `json:"graph_status"`
	PlanningArtifactSHA256   string `json:"planning_artifact_sha256"`
	PlanningReportSHA256     string `json:"planning_report_sha256"`
	SharedDocumentBinding    string `json:"shared_document_binding"`
}

type constraintWire struct {
	APIVersion            string               `json:"api_version"`
	AssessmentJoinStatus  string               `json:"assessment_join_status"`
	AuthorizationDecision string               `json:"authorization_decision"`
	Canonicalization      string               `json:"canonicalization"`
	ChangeID              string               `json:"change_id"`
	ExecutionReady        bool                 `json:"execution_ready"`
	FreshnessStatus       string               `json:"freshness_status"`
	FrontendFloor         *frontendEvidence    `json:"frontend_floor,omitempty"`
	G3Eligible            bool                 `json:"g3_eligible"`
	Obligations           obligationEvidence   `json:"obligations"`
	Prerequisites         prerequisiteEvidence `json:"prerequisites"`
	ProjectID             string               `json:"project_id"`
	ReportSHA256          string               `json:"report_sha256"`
	RequiresInvestigation bool                 `json:"requires_investigation"`
	RunID                 string               `json:"run_id"`
	SourceEnvelopeSHA256  string               `json:"source_envelope_sha256"`
	SourceManifestSHA256  string               `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string               `json:"source_snapshot_sha256"`
	Topology              topologyEvidence     `json:"topology"`
}

func newConstraintWire(selected nativeProjections, planningRaw, assessmentRaw []byte) constraintWire {
	p, a := selected.planning, selected.assessment
	return constraintWire{
		APIVersion: wireAPI, AssessmentJoinStatus: "not_performed", AuthorizationDecision: "none",
		Canonicalization: "forgeos.canonical-json/v1", ChangeID: p.ChangeID, FreshnessStatus: "unknown",
		FrontendFloor: selected.frontend,
		Prerequisites: prerequisiteEvidence{
			AssessmentArtifactSHA256: rawDigest(assessmentRaw), AssessmentReportSHA256: a.ReportSHA256,
			ContextPackageRawSHA256: a.Context.PackageArtifactSHA256, ContextSHA256: a.Context.ContextSHA256,
			ContextSourceTreeSHA256: a.Context.SourceTreeSHA256, ContextTreeAlignment: "unknown",
			DesignBindingsSHA256: a.Design.DesignSHA256, DesignManifestRawSHA256: a.Design.ManifestRawSHA256,
			GraphStatus: a.Graph.Status, PlanningArtifactSHA256: rawDigest(planningRaw), PlanningReportSHA256: p.ReportSHA256,
			SharedDocumentBinding: "matched_captured_raw_files",
		},
		ProjectID: p.ProjectID, RequiresInvestigation: true, RunID: p.RunID,
		SourceEnvelopeSHA256: p.SourceEnvelopeSHA256, SourceManifestSHA256: p.SourceManifestSHA256,
		SourceSnapshotSHA256: a.SourceSnapshotSHA256,
	}
}

func sealConstraints(value constraintWire) ([]byte, error) {
	return sealConstraintsInDomain(value, wireDomain)
}

func sealConstraintsInDomain(value constraintWire, domain string) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeWire(value)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(preimage)
	value.ReportSHA256 = hex.EncodeToString(hash.Sum(nil))
	return encodeWire(value)
}

func encodeWire(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("planning constraints exceed wire bounds")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
