package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	assessmentAPI          = "forgeos.governance.source-bound-delete-assessment/v1"
	assessmentDomain       = "forgeos.governance.source-bound-delete-assessment.v1\x00"
	maxAssessmentWireBytes = (3 * maxWireBytes) + (8 << 10)
)

type deletionAssessment struct {
	APIVersion            string                `json:"api_version"`
	Atomic                bool                  `json:"atomic"`
	Authorization         string                `json:"authorization"`
	Canonicalization      string                `json:"canonicalization"`
	Capture               sourceevidence.Anchor `json:"capture"`
	DataLifecycle         json.RawMessage       `json:"data_lifecycle"`
	DeleteDataImpact      json.RawMessage       `json:"delete_data_impact"`
	FreshnessStatus       string                `json:"freshness_status"`
	QueryFilter           json.RawMessage       `json:"query_filter"`
	ReportSHA256          string                `json:"report_sha256"`
	RequiresInvestigation bool                  `json:"requires_investigation"`
	SystemImpactStatus    string                `json:"system_impact_status"`
}

// BuildAssessment returns the intact, source-only deletion path and lifecycle
// previews plus, when the lifecycle table is observed, its independent lexical
// query-filter report. It does not assert that the DELETE path uses the query
// or that a strategy, permission, test outcome, or runtime effect exists.
func BuildAssessment(req Request) ([]byte, error) {
	impact, data, err := reconstructDeletionImpact(req)
	if err != nil {
		return nil, err
	}
	impactWire, err := sealReport(impact)
	if err != nil {
		return nil, err
	}
	filter, err := assessmentFilter(req, impact.Capture, data)
	if err != nil {
		return nil, err
	}
	value := deletionAssessment{
		APIVersion: assessmentAPI, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1",
		Capture: impact.Capture, DataLifecycle: data.raw, DeleteDataImpact: impactWire,
		FreshnessStatus: "unknown", QueryFilter: filter, RequiresInvestigation: true, SystemImpactStatus: "unknown",
	}
	return sealAssessment(value)
}

// ReplayAssessment independently reconstructs the assessment; the expected
// report cannot act as a selector, observation, or authority input.
func ReplayAssessment(expected []byte, req Request) error {
	if len(expected) == 0 || len(expected) > maxAssessmentWireBytes {
		return fmt.Errorf("expected deletion assessment is outside byte bounds")
	}
	actual, err := BuildAssessment(req)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("deletion assessment is not the exact input reconstruction")
	}
	return nil
}

func sealAssessment(value deletionAssessment) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonicalWithin(value, maxAssessmentWireBytes)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(assessmentDomain, preimage)
	return encodeCanonicalWithin(value, maxAssessmentWireBytes)
}
