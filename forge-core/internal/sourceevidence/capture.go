// Package sourceevidence exposes the exact regular-file witnesses of one
// validated source capture. It does not expose discovery, exclusions, or
// authority to reinterpret a missing witness as an absent file.
package sourceevidence

import "forgeos/forge-core/internal/projectsnapshot"

// Anchor binds a bounded observation to its declared project and run.
type Anchor struct {
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	ProjectID      string `json:"project_id"`
	RunID          string `json:"run_id"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

// RegularWitness is a detached regular entry, not the original file bytes.
type RegularWitness struct {
	Bytes         int64
	ContentSHA256 string
	EntrySHA256   string
	Path          string
	PathSHA256    string
}

// Capture is a strict source capture reduced to the data needed by consumers
// that match caller-selected exact regular source paths.
type Capture struct {
	anchor  Anchor
	regular map[string]RegularWitness
}

// Decode validates the exact capture using the owning contract and derives a
// detached read-only witness set from its admitted regular entries.
func Decode(raw []byte) (*Capture, error) {
	production, err := projectsnapshot.Decode(raw)
	if err != nil {
		return nil, err
	}
	envelope := production.Envelope()
	snapshot := envelope.Snapshot
	result := &Capture{
		anchor: Anchor{
			EnvelopeSHA256: envelope.EnvelopeSHA256, ManifestSHA256: snapshot.SourceManifestSHA256,
			ProjectID: snapshot.ProjectID, RunID: snapshot.RunID, SnapshotSHA256: snapshot.SnapshotSHA256,
		},
		regular: make(map[string]RegularWitness, len(snapshot.SourceManifest.Entries)),
	}
	for _, entry := range snapshot.SourceManifest.Entries {
		if entry.Kind != "regular" || entry.ContentSHA256 == nil {
			continue
		}
		result.regular[entry.Path] = RegularWitness{
			Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
			Path: entry.Path, PathSHA256: entry.PathSHA256,
		}
	}
	return result, nil
}

// Anchor returns the five exact identity fields of this capture.
func (c *Capture) Anchor() Anchor { return c.anchor }

// Witness looks up the literal path without normalizing or opening it. A miss
// means that this capture does not supply a regular witness for that path.
func (c *Capture) Witness(path string) (RegularWitness, bool) {
	entry, ok := c.regular[path]
	return entry, ok
}
