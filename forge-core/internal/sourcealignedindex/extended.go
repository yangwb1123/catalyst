package sourcealignedindex

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	extendedAPI      = "forgeos.governance.source-aligned-partial-observation-index/v2"
	extendedDomain   = "forgeos.governance.source-aligned-partial-observation-index.v2\x00"
	eventProfile     = apicontractlexical.ClosedEventEnvelope202012
	httpProfile      = apicontractlexical.OpenAPI31PayloadDeclarations
	maxContractBytes = 512 << 10
)

type extendedWire = indexWire

// ContractSource is an explicitly selected whole document, not a schema
// resolved from a remote reference.
type ContractSource struct {
	Path   string
	Source []byte
}

// ExtendedRequest carries a common strict ADR-0070 capture and selected
// preimages for the four independently bounded native profiles. Inputs may
// not be mutated during any build, refresh, or replay.
type ExtendedRequest struct {
	ProjectProduction []byte
	GoProduction      []byte
	GoFiles           []golexicalhttp.SourceFile
	SQLitePath        string
	SQLiteConstant    string
	SQLiteSource      []byte
	Event             ContractSource
	HTTP              ContractSource
}

// Reuse reports implementation decisions only. It is outside the wire and
// does not attest currentness, selection parity, or unchanged impact.
type Reuse struct {
	Go     bool
	SQLite bool
	Event  bool
	HTTP   bool
}

// ExtendedProjection is opaque validated state. No caller-supplied index bytes
// can instantiate a reuse seed. Native outputs and index bytes are read-only.
type ExtendedProjection struct {
	wire        []byte
	view        extendedWire
	goView      []byte
	goComposite *golexicalhttp.CompositeProjection
	goSources   []golexicalhttp.SourceFile
	goSeal      string
	goScope     visibleGoScope
	sqlite      *sqlitemigrationlexical.Projection
	event, http *apicontractlexical.Projection
}

func (p *ExtendedProjection) JSON() []byte {
	if p == nil {
		return nil
	}
	return bytes.Clone(p.wire)
}

// BuildExtended is the independent cold derivation of the v2 index.
func BuildExtended(request ExtendedRequest) (*ExtendedProjection, error) {
	result, _, err := RefreshExtended(nil, request)
	return result, err
}

// RefreshExtended binds the new request first and only reuses exact validated
// native lexical facts. It rebinds each new crosswalk row and recomputes every
// necessary artifact and seal; failed refreshes publish no partial result.
func RefreshExtended(previous *ExtendedProjection, request ExtendedRequest) (*ExtendedProjection, Reuse, error) {
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, Reuse{}, fmt.Errorf("extended source index capture: %w", err)
	}
	spine := capture.Envelope()
	if previous != nil && len(previous.wire) == 0 {
		previous = nil
	}
	if previous != nil && previous.view.ProjectID != spine.Snapshot.ProjectID {
		return nil, Reuse{}, fmt.Errorf("extended refresh requires the same declared project")
	}
	matches, err := matchExtendedPreimages(spine.Snapshot.SourceManifest.Entries, request)
	if err != nil {
		return nil, Reuse{}, err
	}
	result := &ExtendedProjection{view: newExtendedWire(spine, matches)}
	var reuse Reuse
	reuse.Go, err = result.refreshGo(previous, request, spine.Snapshot.SourceManifest.Entries)
	if err != nil {
		return nil, Reuse{}, err
	}
	if err := result.refreshDocuments(previous, request, &reuse); err != nil {
		return nil, Reuse{}, err
	}
	result.view.Attachments = result.collectAttachments()
	result.wire, err = sealIndex(&result.view, extendedDomain)
	if err != nil {
		return nil, Reuse{}, err
	}
	return result, reuse, nil
}

// ReplayExtended reads no fields from expected and never supplies a reusable
// seed. A changed, forged or semantically equivalent noncanonical wire fails.
func ReplayExtended(expected []byte, request ExtendedRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected extended source index exceeds wire bounds")
	}
	actual, err := BuildExtended(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual.wire) {
		return fmt.Errorf("extended source index is not the exact input reassembly")
	}
	return nil
}

func newExtendedWire(spine projectsnapshot.Envelope, matches []preimage) extendedWire {
	return extendedWire{
		APIVersion: extendedAPI, Canonicalization: "forgeos.canonical-json/v1",
		CrossSurfaceDependencies: "unknown", FreshnessStatus: "unknown",
		InventoryParity: "not_evaluated", MatchedPreimages: matches,
		ProjectID: spine.Snapshot.ProjectID, RunID: spine.Snapshot.RunID,
		SourceAlignment: "matched_input_preimages", SystemKnowledgeStatus: "unknown",
		SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256,
		SourceSnapshotSHA256: spine.Snapshot.SnapshotSHA256,
	}
}

func (p *ExtendedProjection) collectAttachments() []attachment {
	anchor := p.view.SourceEnvelopeSHA256
	return []attachment{
		{ArtifactSHA256: rawDigest(p.goView), Profile: goProfile, UpstreamSHA256: p.goSeal},
		{ArtifactSHA256: rawDigest(p.sqlite.JSON()), Profile: sqliteProfile, UpstreamSHA256: anchor},
		{ArtifactSHA256: rawDigest(p.event.JSON()), Profile: eventProfile, UpstreamSHA256: anchor},
		{ArtifactSHA256: rawDigest(p.http.JSON()), Profile: httpProfile, UpstreamSHA256: anchor},
	}
}
