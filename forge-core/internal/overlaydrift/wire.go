package overlaydrift

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	wireAPI      = "forgeos.governance.source-aligned-observation-overlay-drift/v1"
	wireDomain   = "forgeos.governance.source-aligned-observation-overlay-drift.v1\x00"
	maxWireBytes = 2 << 20
)

type captureAnchor = sourceevidence.Anchor

type artifactIdentity struct {
	APIVersion     string `json:"api_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	SealSHA256     string `json:"seal_sha256"`
}

type sourceWitness struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	Profile       string `json:"profile"`
}

type comparisonRow struct {
	AttachmentProfile      string         `json:"attachment_profile"`
	Baseline               sourceWitness  `json:"baseline"`
	Comparison             *sourceWitness `json:"comparison"`
	EntryMetadataStatus    string         `json:"entry_metadata_status"`
	Reason                 string         `json:"reason"`
	RequiresInvestigation  bool           `json:"requires_investigation"`
	RetirePreviousEvidence bool           `json:"retire_previous_evidence"`
	Status                 string         `json:"status"`
}

type report struct {
	APIVersion             string           `json:"api_version"`
	Atomic                 bool             `json:"atomic"`
	Authority              string           `json:"authority"`
	Baseline               captureAnchor    `json:"baseline"`
	BaselineBaseIndex      artifactIdentity `json:"baseline_base_index"`
	BaselineOverlay        artifactIdentity `json:"baseline_overlay"`
	Canonicalization       string           `json:"canonicalization"`
	Comparison             captureAnchor    `json:"comparison"`
	FreshnessStatus        string           `json:"freshness_status"`
	ImpactStatus           string           `json:"impact_status"`
	InvestigationRequired  bool             `json:"investigation_required"`
	MissingWitnessProfiles []string         `json:"missing_witness_profiles"`
	ReportSHA256           string           `json:"report_sha256"`
	Rows                   []comparisonRow  `json:"rows"`
	SystemKnowledgeStatus  string           `json:"system_knowledge_status"`
}

func seal(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonical(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(wireDomain, preimage)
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
		return nil, fmt.Errorf("overlay drift encoding exceeds wire bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}

func domainDigest(domain string, value []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(value)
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
