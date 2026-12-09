package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"forgeos/forge-core/internal/projectsnapshot"
)

// bindFile matches a caller-supplied file against exactly one regular entry
// of strict ADR-0070 production. It never reads a path or a repository.
func bindFile(production, raw []byte, path string) (boundFile, error) {
	if len(raw) == 0 || len(raw) > maxSourceBytes ||
		len(path) > maxSelectedPathBytes || !strings.HasSuffix(path, ".rs") {
		return boundFile{}, fmt.Errorf("selected Rust source or path is outside lexical bounds")
	}
	value, err := projectsnapshot.Decode(production)
	if err != nil {
		return boundFile{}, fmt.Errorf("bind exact ADR-0070 project source: %w", err)
	}
	envelope := value.Envelope()
	snapshot := envelope.Snapshot
	for _, entry := range snapshot.SourceManifest.Entries {
		if entry.Path == path {
			return retainFile(raw, entry, envelope)
		}
	}
	return boundFile{}, fmt.Errorf("selected path is not in the exact project source inventory")
}

func retainFile(raw []byte, entry projectsnapshot.Entry, envelope projectsnapshot.Envelope) (boundFile, error) {
	if entry.Kind != "regular" || entry.ContentSHA256 == nil || entry.Bytes != int64(len(raw)) {
		return boundFile{}, fmt.Errorf("selected file contradicts the regular source entry or byte count")
	}
	content := bytes.Clone(raw)
	sum := sha256.Sum256(content)
	if hex.EncodeToString(sum[:]) != *entry.ContentSHA256 {
		return boundFile{}, fmt.Errorf("selected file contradicts the source content digest")
	}
	snapshot := envelope.Snapshot
	return boundFile{
		projectID: snapshot.ProjectID, runID: snapshot.RunID, raw: content,
		proof: sourceProof{
			Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
			EnvelopeSHA256: envelope.EnvelopeSHA256, ManifestSHA256: snapshot.SourceManifestSHA256,
			Path: entry.Path, PathSHA256: entry.PathSHA256, SnapshotSHA256: snapshot.SnapshotSHA256,
		},
	}, nil
}
