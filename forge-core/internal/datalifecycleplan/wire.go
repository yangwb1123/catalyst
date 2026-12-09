package datalifecycleplan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	reportAPI    = "forgeos.governance.source-bound-data-lifecycle-preview/v1"
	reportDomain = "forgeos.governance.source-bound-data-lifecycle-preview.v1\x00"
	maxWireBytes = 2 << 20
)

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

type byteRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

type assetEvidence struct {
	AssetID              string         `json:"asset_id"`
	ClassificationStatus string         `json:"classification_status"`
	Migration            schemaSelector `json:"migration"`
	Source               sourceProof    `json:"source"`
}

type migrationEvidence struct {
	ArtifactSHA256           string           `json:"artifact_sha256"`
	Columns                  []columnEvidence `json:"columns"`
	Constant                 string           `json:"constant"`
	DeclarationsSHA256       string           `json:"declarations_sha256"`
	GapCount                 int              `json:"gap_count"`
	Indexes                  []indexEvidence  `json:"indexes"`
	Source                   sourceProof      `json:"source"`
	Status                   string           `json:"status"`
	Table                    *tableEvidence   `json:"table"`
	UnmatchedClassifications []string         `json:"unmatched_classifications"`
}

type columnEvidence struct {
	Classification string             `json:"classification"`
	DeclaredType   string             `json:"declared_type"`
	Name           string             `json:"name"`
	NameRange      byteRange          `json:"name_range"`
	Reference      *referenceEvidence `json:"reference"`
	SourceRange    byteRange          `json:"source_range"`
}

type referenceEvidence struct {
	Column      string    `json:"column"`
	Resolution  string    `json:"resolution"`
	SourceRange byteRange `json:"source_range"`
	Table       string    `json:"table"`
}

type tableEvidence struct {
	Name        string    `json:"name"`
	NameRange   byteRange `json:"name_range"`
	SourceRange byteRange `json:"source_range"`
}

type indexEvidence struct {
	Columns     []string  `json:"columns"`
	Name        string    `json:"name"`
	SourceRange byteRange `json:"source_range"`
	Unique      bool      `json:"unique"`
}

type report struct {
	Alternatives             []alternative         `json:"alternatives"`
	APIVersion               string                `json:"api_version"`
	Asset                    *assetEvidence        `json:"asset"`
	Atomic                   bool                  `json:"atomic"`
	Authorization            string                `json:"authorization"`
	Canonicalization         string                `json:"canonicalization"`
	Capture                  sourceevidence.Anchor `json:"capture"`
	FreshnessStatus          string                `json:"freshness_status"`
	ImpactStatus             string                `json:"impact_status"`
	Migration                *migrationEvidence    `json:"migration"`
	MigrationExecutionStatus string                `json:"migration_execution_status"`
	PIIStatus                string                `json:"pii_status"`
	ReportSHA256             string                `json:"report_sha256"`
	RequiresInvestigation    bool                  `json:"requires_investigation"`
	ReviewRequests           []reviewRequest       `json:"review_requests"`
	SelectedAlternative      *string               `json:"selected_alternative"`
	SystemKnowledgeStatus    string                `json:"system_knowledge_status"`
	UnobservedSurfaces       []string              `json:"unobserved_surfaces"`
}

func sealReport(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonical(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(reportDomain, preimage)
	return encodeCanonical(value)
}

func encodeCanonical(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("data lifecycle report exceeds encoding bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func domainDigest(domain string, preimage []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(preimage)
	return hex.EncodeToString(h.Sum(nil))
}

func validDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < 'a' || c > 'f') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
