package adrdeclarationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"

	"forgeos/forge-core/internal/adrv2"
	"forgeos/forge-core/internal/projectsnapshot"
)

const maxPathBytes = 16 << 10

type sourceEvidence struct {
	Bytes          int64  `json:"bytes"`
	ContentSHA256  string `json:"content_sha256"`
	EntrySHA256    string `json:"entry_sha256"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Path           string `json:"path"`
	PathSHA256     string `json:"path_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type boundDocument struct {
	projectID   string
	runID       string
	source      sourceEvidence
	frontmatter adrv2.Frontmatter
}

func bindDocument(request Request) (boundDocument, error) {
	if len(request.ADRSource) == 0 || len(request.ADRSource) > adrv2.MaxDocumentBytes ||
		len(request.Path) > maxPathBytes || !strings.HasSuffix(request.Path, ".md") {
		return boundDocument{}, fmt.Errorf("ADR path or preimage is outside profile bounds")
	}
	project, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return boundDocument{}, fmt.Errorf("ADR source capture: %w", err)
	}
	envelope := project.Envelope()
	for _, entry := range envelope.Snapshot.SourceManifest.Entries {
		if entry.Path == request.Path {
			return bindEntry(request.ADRSource, envelope, entry)
		}
	}
	return boundDocument{}, fmt.Errorf("ADR path is not admitted by the exact source capture")
}

func bindEntry(raw []byte, envelope projectsnapshot.Envelope, entry projectsnapshot.Entry) (boundDocument, error) {
	if entry.Kind != "regular" || entry.Bytes != int64(len(raw)) || entry.ContentSHA256 == nil {
		return boundDocument{}, fmt.Errorf("ADR preimage is not the exact regular source entry")
	}
	raw = bytes.Clone(raw)
	digest := sha256.Sum256(raw)
	if *entry.ContentSHA256 != hex.EncodeToString(digest[:]) {
		return boundDocument{}, fmt.Errorf("ADR preimage disagrees with source content digest")
	}
	document, err := adrv2.ValidateDocument(path.Base(entry.Path), raw)
	if err != nil {
		return boundDocument{}, fmt.Errorf("ADR is not exact Proposed-only v2: %w", err)
	}
	snapshot := envelope.Snapshot
	return boundDocument{
		projectID: snapshot.ProjectID, runID: snapshot.RunID, frontmatter: document.Frontmatter,
		source: sourceEvidence{
			Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
			EnvelopeSHA256: envelope.EnvelopeSHA256, ManifestSHA256: snapshot.SourceManifestSHA256,
			Path: entry.Path, PathSHA256: entry.PathSHA256, SnapshotSHA256: snapshot.SnapshotSHA256,
		},
	}, nil
}
