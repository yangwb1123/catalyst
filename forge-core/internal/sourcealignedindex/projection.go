// Package sourcealignedindex indexes two independently replayed observations
// whose consumed preimages match one strict ADR-0070 source capture. It does
// not merge graph identities or infer any relationship between observations.
package sourcealignedindex

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

// Request contains the complete original inputs and the exact native outputs
// for both profiles. None of its byte slices may be mutated during use.
type Request struct {
	ProjectProduction []byte
	GoProduction      []byte
	GoFiles           []golexicalhttp.SourceFile
	GoView            []byte
	SQLitePath        string
	SQLiteConstant    string
	SQLiteSource      []byte
	SQLiteView        []byte
}

// Build verifies common input preimages and both profile-specific replays
// before encoding an index. Equal run declarations do not prove equal
// capture intervals, identities, or complete inventories.
func Build(request Request) ([]byte, error) {
	project, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("source index project capture: %w", err)
	}
	spine := project.Envelope()
	matches, err := matchPreimages(spine.Snapshot.SourceManifest.Entries, request)
	if err != nil {
		return nil, err
	}
	attachments, err := replayAttachments(spine, request)
	if err != nil {
		return nil, err
	}
	return seal(indexWire{
		APIVersion: indexAPI, Attachments: attachments,
		Canonicalization:         "forgeos.canonical-json/v1",
		CrossSurfaceDependencies: "unknown", FreshnessStatus: "unknown",
		InventoryParity: "not_evaluated", MatchedPreimages: matches,
		ProjectID: spine.Snapshot.ProjectID, RunID: spine.Snapshot.RunID,
		SourceAlignment: "matched_input_preimages", SystemKnowledgeStatus: "unknown",
		SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256,
		SourceSnapshotSHA256: spine.Snapshot.SnapshotSHA256,
	})
}

// Replay requires byte-exact recomputation; expected bytes never steer
// reconstruction. It claims neither currentness nor authority.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("source index expected wire is outside bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("source index is not the exact native-input reassembly")
	}
	return nil
}

func replayAttachments(spine projectsnapshot.Envelope, request Request) ([]attachment, error) {
	goProduction, err := gopackagedependencyobservationproducer.DecodeProduction(request.GoProduction)
	if err != nil {
		return nil, fmt.Errorf("source index Go production: %w", err)
	}
	goPackage := goProduction.Package()
	if goPackage.GraphObservation.Producer.RunID != spine.Snapshot.RunID {
		return nil, fmt.Errorf("source index Go run declaration does not match the source spine")
	}
	if _, err := golexicalhttp.ReplayComposite(request.GoView, request.GoProduction,
		request.GoFiles, spine.Snapshot.ProjectID); err != nil {
		return nil, fmt.Errorf("source index Go view replay: %w", err)
	}
	if _, err := sqlitemigrationlexical.Replay(request.SQLiteView, request.ProjectProduction,
		request.SQLiteSource, request.SQLitePath, request.SQLiteConstant); err != nil {
		return nil, fmt.Errorf("source index SQLite declaration replay: %w", err)
	}
	return []attachment{
		{ArtifactSHA256: rawDigest(request.GoView), Profile: goProfile, UpstreamSHA256: goProduction.SHA256()},
		{ArtifactSHA256: rawDigest(request.SQLiteView), Profile: sqliteProfile, UpstreamSHA256: spine.EnvelopeSHA256},
	}, nil
}
