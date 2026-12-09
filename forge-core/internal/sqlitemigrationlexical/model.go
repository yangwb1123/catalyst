// Package sqlitemigrationlexical extracts a bounded selection of declared
// SQLite syntax. It does not execute migrations or inspect a live database.
package sqlitemigrationlexical

// span is an unadjusted half-open byte range in the bound Rust source file.
type span struct {
	start, end int
}

const (
	maxSourceBytes       = 256 << 10
	maxSelectedPathBytes = 16 << 10
)

type sourceProof struct {
	Bytes          int64  `json:"bytes"`
	ContentSHA256  string `json:"content_sha256"`
	EntrySHA256    string `json:"entry_sha256"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Path           string `json:"path"`
	PathSHA256     string `json:"path_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type boundFile struct {
	projectID string
	runID     string
	proof     sourceProof
	raw       []byte
}
