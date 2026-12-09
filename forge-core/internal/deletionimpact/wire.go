package deletionimpact

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	wireAPI      = "forgeos.governance.source-bound-delete-data-impact/v1"
	wireDomain   = "forgeos.governance.source-bound-delete-data-impact.v1\x00"
	maxWireBytes = 2 << 20
)

type artifactIdentity struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ReportSHA256   string `json:"report_sha256"`
}

type sourceProof struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

func proofForWitness(w sourceevidence.RegularWitness) sourceProof {
	return sourceProof{Bytes: w.Bytes, ContentSHA256: w.ContentSHA256, EntrySHA256: w.EntrySHA256, Path: w.Path, PathSHA256: w.PathSHA256}
}

type httpPathProof struct {
	Steps        []httpStepProof `json:"steps"`
	TargetNodeID string          `json:"target_node_id"`
}

type httpStepProof struct {
	Direction    string                   `json:"direction"`
	EdgeID       string                   `json:"edge_id"`
	FromNodeID   string                   `json:"from_node_id"`
	Relation     string                   `json:"relation"`
	SourceRanges []golexicalhttp.Evidence `json:"source_ranges"`
	ToNodeID     string                   `json:"to_node_id"`
}

type httpLinkEvidence struct {
	GoTarget       goTargetProof
	Path           httpPathProof
	TestReferences []golexicalhttp.OverlayTestReference
}

type byteRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type tableLinkEvidence struct {
	AssetID     string        `json:"asset_id"`
	NameRange   byteRange     `json:"name_range"`
	SourceRange byteRange     `json:"source_range"`
	SQLite      sqliteLocator `json:"sqlite"`
}

type deleteLink struct {
	GoTarget       goTargetProof                        `json:"go_target"`
	HTTPPrefix     httpPathProof                        `json:"http_prefix"`
	Relation       string                               `json:"relation"`
	Table          tableLinkEvidence                    `json:"table"`
	TestReferences []golexicalhttp.OverlayTestReference `json:"test_references"`
}

type report struct {
	APIVersion               string                `json:"api_version"`
	Association              *sourceProof          `json:"association"`
	Atomic                   bool                  `json:"atomic"`
	Authorization            string                `json:"authorization"`
	Canonicalization         string                `json:"canonicalization"`
	Capture                  sourceevidence.Anchor `json:"capture"`
	Data                     artifactIdentity      `json:"data"`
	FreshnessStatus          string                `json:"freshness_status"`
	HTTP                     artifactIdentity      `json:"http"`
	Link                     *deleteLink           `json:"link"`
	MigrationExecutionStatus string                `json:"migration_execution_status"`
	PIIStatus                string                `json:"pii_status"`
	ReportSHA256             string                `json:"report_sha256"`
	RequiresInvestigation    bool                  `json:"requires_investigation"`
	Status                   string                `json:"status"`
	SystemImpactStatus       string                `json:"system_impact_status"`
	TestExecutionStatus      string                `json:"test_execution_status"`
	UnknownReasonCodes       []string              `json:"unknown_reason_codes"`
	UnobservedSurfaces       []string              `json:"unobserved_surfaces"`
}

func newReport(capture sourceevidence.Anchor, association *sourceProof, http, data artifactIdentity) report {
	return report{
		APIVersion: wireAPI, Association: association, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1",
		Capture: capture, Data: data, FreshnessStatus: "unknown", HTTP: http, MigrationExecutionStatus: "not_observed",
		PIIStatus: "not_verified", RequiresInvestigation: true, Status: "unknown", SystemImpactStatus: "unknown",
		TestExecutionStatus: "not_observed", UnknownReasonCodes: []string{"runtime_delete_not_observed", "system_impact_not_established"},
		UnobservedSurfaces: []string{"api_behavior", "audit_behavior", "data_erasure", "deployed_schema", "query_filter", "rbac", "restore_validation", "retention_execution", "ui_behavior"},
	}
}

func sealReport(value report) ([]byte, error) {
	value.UnknownReasonCodes = slices.Clone(value.UnknownReasonCodes)
	slices.Sort(value.UnknownReasonCodes)
	value.ReportSHA256 = ""
	preimage, err := encodeCanonical(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(wireDomain, preimage)
	return encodeCanonical(value)
}

func encodeCanonical(value any) ([]byte, error) {
	return encodeCanonicalWithin(value, maxWireBytes)
}

func encodeCanonicalWithin(value any, limit int) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > limit+1 {
		return nil, fmt.Errorf("deletion impact encoding exceeds its byte bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func domainDigest(domain string, value []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(value)
	return hex.EncodeToString(h.Sum(nil))
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, ch := range value {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			return false
		}
	}
	return true
}
