package sourcealignedindex

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	indexAPI      = "forgeos.governance.source-aligned-partial-observation-index/v1"
	indexDomain   = "forgeos.governance.source-aligned-partial-observation-index.v1\x00"
	goProfile     = "go-lexical-http-composed-view/v1"
	sqliteProfile = "sqlite-migration-declarations/v1"
	maxWireBytes  = 2 << 20
)

type attachment struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	Profile        string `json:"profile"`
	UpstreamSHA256 string `json:"upstream_sha256"`
}

type preimage struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	Profile       string `json:"profile"`
}

// Keep object keys ASCII sorted. The upstream digests remain in their own
// domains; attachment hashes bind raw complete native artifact bytes.
type indexWire struct {
	APIVersion               string       `json:"api_version"`
	Atomic                   bool         `json:"atomic"`
	Attachments              []attachment `json:"attachments"`
	Canonicalization         string       `json:"canonicalization"`
	CrossSurfaceDependencies string       `json:"cross_surface_dependencies"`
	FreshnessStatus          string       `json:"freshness_status"`
	IndexSHA256              string       `json:"index_sha256"`
	InventoryParity          string       `json:"inventory_parity"`
	MatchedPreimages         []preimage   `json:"matched_preimages"`
	ProjectID                string       `json:"project_id"`
	RunID                    string       `json:"run_id"`
	SourceAlignment          string       `json:"source_alignment"`
	SourceEnvelopeSHA256     string       `json:"source_envelope_sha256"`
	SourceManifestSHA256     string       `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string       `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string       `json:"system_knowledge_status"`
}

func seal(value indexWire) ([]byte, error) {
	return sealIndex(&value, indexDomain)
}

func sealIndex(value *indexWire, domain string) ([]byte, error) {
	value.IndexSHA256 = ""
	preimage, err := encodeIndex(*value)
	if err != nil {
		return nil, err
	}
	value.IndexSHA256 = domainDigest(domain, preimage)
	return encodeIndex(*value)
}

func encodeIndex(value indexWire) ([]byte, error) {
	return encodeCanonicalWire(value)
}

func encodeCanonicalWire(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("source index encoding exceeds wire bound")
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
