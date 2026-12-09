package changeplanning

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	wireAPI      = "forgeos.governance.change-planning-assessment-preview/v1"
	wireDomain   = "forgeos.governance.change-planning-assessment-preview.v1\x00"
	maxWireBytes = 2 << 20
)

type planningWire struct {
	APIVersion            string         `json:"api_version"`
	AssessmentJoinStatus  string         `json:"assessment_join_status"`
	Authority             string         `json:"authority"`
	Canonicalization      string         `json:"canonicalization"`
	ChangeID              string         `json:"change_id"`
	Context               Witness        `json:"context"`
	Cost                  costEstimate   `json:"cost"`
	Design                Witness        `json:"design"`
	Evidence              []Witness      `json:"evidence"`
	Floor                 floorResult    `json:"floor"`
	FreshnessStatus       string         `json:"freshness_status"`
	G3Eligible            bool           `json:"g3_eligible"`
	Impact                impactContext  `json:"impact"`
	IndependentRiskReview string         `json:"independent_risk_review"`
	ProjectID             string         `json:"project_id"`
	ReportSHA256          string         `json:"report_sha256"`
	RequiresInvestigation bool           `json:"requires_investigation"`
	Risk                  riskAssessment `json:"risk"`
	RunID                 string         `json:"run_id"`
	SourceEnvelopeSHA256  string         `json:"source_envelope_sha256"`
	SourceManifestSHA256  string         `json:"source_manifest_sha256"`
}

func newPlanningReport(spine projectsnapshot.Envelope, request Request, sources map[string]capturedSource, ordered []Witness) (planningWire, error) {
	context, contextBound := sources[request.ContextPath]
	design, designBound := sources[request.DesignPath]
	if !contextBound || !designBound || context.proof.Bytes == 0 || design.proof.Bytes == 0 {
		return planningWire{}, fmt.Errorf("context and design require separate nonempty exact captured evidence")
	}
	return planningWire{
		APIVersion: wireAPI, AssessmentJoinStatus: "not_performed", Authority: "none",
		Canonicalization: "forgeos.canonical-json/v1", ChangeID: request.ChangeID,
		Context: context.proof, Design: design.proof, Evidence: ordered,
		FreshnessStatus: "unknown", ProjectID: spine.Snapshot.ProjectID, RequiresInvestigation: true,
		RunID: spine.Snapshot.RunID, SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256,
	}, nil
}

func sealPlanning(value planningWire) ([]byte, error) {
	return sealPlanningVersion(value, wireDomain)
}

func sealPlanningVersion(value planningWire, domain string) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodePlanning(value)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain))
	_, _ = digest.Write(preimage)
	value.ReportSHA256 = hex.EncodeToString(digest.Sum(nil))
	return encodePlanning(value)
}

func encodePlanning(value planningWire) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("planning wire exceeds output bounds")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
