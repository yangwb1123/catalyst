package apicontractlexical

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
)

const (
	httpCompatibilityAPI    = "forgeos.governance.source-bound-openapi-declared-compatibility/v1"
	httpCompatibilityDomain = "forgeos.governance.source-bound-openapi-declared-compatibility.v1\x00"
)

type httpCompatibilityReport struct {
	APIVersion            string               `json:"api_version"`
	Atomic                bool                 `json:"atomic"`
	Authority             string               `json:"authority"`
	Baseline              deltaSideEvidence    `json:"baseline"`
	Candidate             deltaSideEvidence    `json:"candidate"`
	Canonicalization      string               `json:"canonicalization"`
	ComparisonDirection   string               `json:"comparison_direction"`
	ComparisonScope       string               `json:"comparison_scope"`
	Compatibility         string               `json:"compatibility"`
	ComponentChanges      []httpComponentDelta `json:"component_changes"`
	FreshnessStatus       string               `json:"freshness_status"`
	G3Eligible            bool                 `json:"g3_eligible"`
	MigrationStatus       string               `json:"migration_status"`
	Operations            []httpOperationDelta `json:"operations"`
	ProjectID             string               `json:"project_id"`
	ReportSHA256          string               `json:"report_sha256"`
	RequiresInvestigation bool                 `json:"requires_investigation"`
	ReversibilityStatus   string               `json:"reversibility_status"`
	SelectedPath          string               `json:"selected_path"`
	SourceAncestryStatus  string               `json:"source_ancestry_status"`
	SystemImpactStatus    string               `json:"system_impact_status"`
	Unknown               []string             `json:"unknown_reason_codes"`
}

func newHTTPCompatibilityReport(path string, baseline, candidate deltaSideEvidence) httpCompatibilityReport {
	return httpCompatibilityReport{
		APIVersion: httpCompatibilityAPI, Authority: "none", Baseline: baseline, Candidate: candidate,
		Canonicalization: "forgeos.canonical-json/v1", ComparisonDirection: "baseline_client_to_candidate_contract",
		ComparisonScope: "selected_openapi_wire_declarations_only", Compatibility: "unknown",
		ComponentChanges: []httpComponentDelta{}, Operations: []httpOperationDelta{},
		FreshnessStatus: "unknown", MigrationStatus: "not_evaluated", ProjectID: baseline.ProjectID,
		RequiresInvestigation: true, ReversibilityStatus: "unknown", SelectedPath: path, SourceAncestryStatus: "unknown",
		SystemImpactStatus: "unknown", Unknown: []string{"deployed_interface_not_observed", "system_impact_not_established"},
	}
}

func sealHTTPCompatibility(report httpCompatibilityReport) ([]byte, error) {
	slices.Sort(report.Unknown)
	report.Unknown = slices.Compact(report.Unknown)
	report.ReportSHA256 = ""
	raw, err := encodeContractWire(report)
	if err != nil {
		return nil, err
	}
	checksum := sha256.New()
	_, _ = checksum.Write([]byte(httpCompatibilityDomain))
	_, _ = checksum.Write(raw)
	report.ReportSHA256 = hex.EncodeToString(checksum.Sum(nil))
	return encodeContractWire(report)
}
