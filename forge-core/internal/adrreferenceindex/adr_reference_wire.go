package adrreferenceindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	adrReferenceAPI    = "forgeos.governance.source-aligned-adr-reference-index/v1"
	adrReferenceDomain = "forgeos.governance.source-aligned-adr-reference-index.v1\x00"
	maxWireBytes       = 2 << 20
)

// ADRReferenceDeclaration identifies the source bytes and sealed native result
// from which a row was derived. A receipt is not an acceptance or authorization.
type ADRReferenceDeclaration struct {
	ADRID             string `json:"adr_id"`
	ArtifactSHA256    string `json:"artifact_sha256"`
	BodySHA256        string `json:"body_sha256"`
	Bytes             int64  `json:"bytes"`
	ContentSHA256     string `json:"content_sha256"`
	DeclarationSHA256 string `json:"declaration_sha256"`
	DocumentName      string `json:"document_name"`
	EntrySHA256       string `json:"entry_sha256"`
	Path              string `json:"path"`
	PathSHA256        string `json:"path_sha256"`
	SelfSHA256        string `json:"self_sha256"`
	Status            string `json:"status"`
}

type adrReferenceRow struct {
	Family string   `json:"family"`
	Paths  []string `json:"paths"`
	Token  string   `json:"token"`
}

type adrReferenceWire struct {
	ADRCoverage               string                    `json:"adr_coverage"`
	APIVersion                string                    `json:"api_version"`
	Atomic                    bool                      `json:"atomic"`
	AuthorityAttested         bool                      `json:"authority_attested"`
	BaseAPIVersion            string                    `json:"base_api_version"`
	BaseArtifactSHA256        string                    `json:"base_artifact_sha256"`
	BaseIndexSHA256           string                    `json:"base_index_sha256"`
	Canonicalization          string                    `json:"canonicalization"`
	Documents                 []ADRReferenceDeclaration `json:"documents"`
	FreshnessStatus           string                    `json:"freshness_status"`
	IndexSHA256               string                    `json:"index_sha256"`
	ProjectID                 string                    `json:"project_id"`
	ReferenceResolutionStatus string                    `json:"reference_resolution_status"`
	ReferenceRows             []adrReferenceRow         `json:"reference_rows"`
	RunID                     string                    `json:"run_id"`
	SourceEnvelopeSHA256      string                    `json:"source_envelope_sha256"`
	SourceManifestSHA256      string                    `json:"source_manifest_sha256"`
	SourceSnapshotSHA256      string                    `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus     string                    `json:"system_knowledge_status"`
}

func newADRReferenceWire(base baseAnchor, documents []ADRReferenceDeclaration, rows []adrReferenceRow) adrReferenceWire {
	coverage := "not_observed"
	if len(documents) != 0 {
		coverage = "partial"
	}
	return adrReferenceWire{
		ADRCoverage: coverage, APIVersion: adrReferenceAPI, BaseAPIVersion: base.APIVersion,
		BaseArtifactSHA256: base.ArtifactSHA256, BaseIndexSHA256: base.IndexSHA256,
		Canonicalization: "forgeos.canonical-json/v1", Documents: documents,
		FreshnessStatus: "unknown", ProjectID: base.ProjectID,
		ReferenceResolutionStatus: "not_performed", ReferenceRows: rows, RunID: base.RunID,
		SourceEnvelopeSHA256: base.SourceEnvelopeSHA256, SourceManifestSHA256: base.SourceManifestSHA256,
		SourceSnapshotSHA256: base.SourceSnapshotSHA256, SystemKnowledgeStatus: "unknown",
	}
}

func sealADRReferenceWire(value *adrReferenceWire) ([]byte, error) {
	value.IndexSHA256 = ""
	preimage, err := encodeCanonicalWire(*value)
	if err != nil {
		return nil, err
	}
	value.IndexSHA256 = domainDigest(adrReferenceDomain, preimage)
	return encodeCanonicalWire(*value)
}

func encodeCanonicalWire(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("ADR reference index encoding exceeds wire bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func domainDigest(domain string, preimage []byte) string {
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain))
	_, _ = digest.Write(preimage)
	return hex.EncodeToString(digest.Sum(nil))
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
