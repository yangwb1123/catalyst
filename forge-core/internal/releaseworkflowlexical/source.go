package releaseworkflowlexical

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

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

type boundSource struct {
	evidence  sourceEvidence
	projectID string
	raw       []byte
	runID     string
}

func bindSource(production, raw []byte) (boundSource, error) {
	if len(raw) == 0 || len(raw) > maxSourceBytes {
		return boundSource{}, fmt.Errorf("deploy workflow source is outside the profile byte bounds")
	}
	project, err := projectsnapshot.Decode(production)
	if err != nil {
		return boundSource{}, fmt.Errorf("deploy workflow source capture: %w", err)
	}
	envelope := project.Envelope()
	for _, entry := range envelope.Snapshot.SourceManifest.Entries {
		if entry.Path == WorkflowPath {
			return bindEntry(raw, envelope, entry)
		}
	}
	return boundSource{}, fmt.Errorf("fixed deploy workflow path is absent from the exact capture")
}

func bindEntry(raw []byte, envelope projectsnapshot.Envelope, entry projectsnapshot.Entry) (boundSource, error) {
	if entry.Kind != "regular" || entry.Bytes != int64(len(raw)) || entry.ContentSHA256 == nil {
		return boundSource{}, fmt.Errorf("deploy workflow requires an exact regular capture entry")
	}
	raw = bytes.Clone(raw)
	if rawDigest(raw) != *entry.ContentSHA256 {
		return boundSource{}, fmt.Errorf("deploy workflow preimage disagrees with the source content digest")
	}
	snapshot := envelope.Snapshot
	return boundSource{projectID: snapshot.ProjectID, runID: snapshot.RunID, raw: raw,
		evidence: sourceEvidence{
			Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
			EnvelopeSHA256: envelope.EnvelopeSHA256, ManifestSHA256: snapshot.SourceManifestSHA256,
			Path: entry.Path, PathSHA256: entry.PathSHA256, SnapshotSHA256: snapshot.SnapshotSHA256,
		},
	}, nil
}
