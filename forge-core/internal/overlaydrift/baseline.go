package overlaydrift

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/releaseworkflowlexical"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	baselineBaseAPI       = "forgeos.governance.source-aligned-partial-observation-index/v2"
	baselineBaseDomain    = "forgeos.governance.source-aligned-partial-observation-index.v2\x00"
	baselineOverlayAPI    = "forgeos.governance.source-aligned-observation-overlay/v1"
	baselineOverlayDomain = "forgeos.governance.source-aligned-observation-overlay.v1\x00"
	baselineGoProfile     = "go-lexical-http-composed-view/v1"
	baselineSQLiteProfile = "sqlite-migration-declarations/v1"
	baselineReleaseAPI    = "forgeos.governance.source-bound-release-workflow-declarations/v1"
	baselineRelease       = "forgeos-closed-deploy-planning-workflow-v1"
	baselineEventAPI      = "forgeos.governance.source-bound-event-topology-prescan/v1"
	baselineEvent         = "explicit-asyncapi-event-topology-prescan-v1"
	baselineAsyncAPI      = "asyncapi-3.0-declarations-v1"
	baselineRegistry      = "explicit-event-topology-registry-v1"
	baselineCanonical     = "forgeos.canonical-json/v1"
	baselineAlignment     = "matched_input_preimages"
)

type baselineFacts struct {
	Anchor    captureAnchor
	Base      artifactIdentity
	Overlay   artifactIdentity
	Witnesses []overlayWitness
}

type overlayWitness struct {
	AttachmentProfile string
	Source            sourceWitness
}

// Mirrors only locally rebuilt artifacts. Exact re-encoding below checks the
// published field order and shape before independently checking both seals.
type builtBaseAttachment struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	Profile        string `json:"profile"`
	UpstreamSHA256 string `json:"upstream_sha256"`
}

type builtBaseWire struct {
	APIVersion               string                `json:"api_version"`
	Atomic                   bool                  `json:"atomic"`
	Attachments              []builtBaseAttachment `json:"attachments"`
	Canonicalization         string                `json:"canonicalization"`
	CrossSurfaceDependencies string                `json:"cross_surface_dependencies"`
	FreshnessStatus          string                `json:"freshness_status"`
	IndexSHA256              string                `json:"index_sha256"`
	InventoryParity          string                `json:"inventory_parity"`
	MatchedPreimages         []sourceWitness       `json:"matched_preimages"`
	ProjectID                string                `json:"project_id"`
	RunID                    string                `json:"run_id"`
	SourceAlignment          string                `json:"source_alignment"`
	SourceEnvelopeSHA256     string                `json:"source_envelope_sha256"`
	SourceManifestSHA256     string                `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string                `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string                `json:"system_knowledge_status"`
}

type builtOverlayBase struct {
	APIVersion     string `json:"api_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	IndexSHA256    string `json:"index_sha256"`
}

type builtOverlayAttachment struct {
	APIVersion        string          `json:"api_version"`
	ArtifactSHA256    string          `json:"artifact_sha256"`
	NativeSHA256      string          `json:"native_sha256"`
	ObservationStatus string          `json:"observation_status"`
	Profile           string          `json:"profile"`
	Witnesses         []sourceWitness `json:"witnesses"`
}

type builtOverlayWire struct {
	APIVersion               string                   `json:"api_version"`
	Atomic                   bool                     `json:"atomic"`
	Attachments              []builtOverlayAttachment `json:"attachments"`
	Authority                string                   `json:"authority"`
	BaseIndex                builtOverlayBase         `json:"base_index"`
	Canonicalization         string                   `json:"canonicalization"`
	CoverageAggregation      string                   `json:"coverage_aggregation"`
	CrossSurfaceDependencies string                   `json:"cross_surface_dependencies"`
	FreshnessStatus          string                   `json:"freshness_status"`
	G3Eligible               bool                     `json:"g3_eligible"`
	InvestigationRequired    bool                     `json:"investigation_required"`
	OverlaySHA256            string                   `json:"overlay_sha256"`
	ProjectID                string                   `json:"project_id"`
	RunID                    string                   `json:"run_id"`
	SourceAlignment          string                   `json:"source_alignment"`
	SourceEnvelopeSHA256     string                   `json:"source_envelope_sha256"`
	SourceManifestSHA256     string                   `json:"source_manifest_sha256"`
	SourceSnapshotSHA256     string                   `json:"source_snapshot_sha256"`
	SystemKnowledgeStatus    string                   `json:"system_knowledge_status"`
}

type selectedBaselineWitness struct {
	profile string
	raw     []byte
}

type selectedBaselineAttachment struct {
	api       string
	status    string
	witnesses map[string]selectedBaselineWitness
}

func rebuildBaseline(request Request) (baselineFacts, error) {
	captured, err := sourceevidence.Decode(request.Baseline.ProjectProduction)
	if err != nil {
		return baselineFacts{}, fmt.Errorf("overlay drift baseline capture: %w", err)
	}
	base, err := sourcealignedindex.BuildExtended(request.Baseline)
	if err != nil {
		return baselineFacts{}, fmt.Errorf("overlay drift rebuild base: %w", err)
	}
	overlay, err := sourcealignedindex.BuildObservationOverlay(base, request.Baseline.ProjectProduction, request.Overlay)
	if err != nil {
		return baselineFacts{}, fmt.Errorf("overlay drift rebuild baseline overlay: %w", err)
	}
	baseID, err := readBuiltBase(base.JSON(), request.Baseline, captured)
	if err != nil {
		return baselineFacts{}, err
	}
	overlayID, witnesses, err := readBuiltOverlay(overlay, baseID, request.Overlay, captured)
	if err != nil {
		return baselineFacts{}, err
	}
	return baselineFacts{Anchor: captured.Anchor(), Base: baseID, Overlay: overlayID, Witnesses: witnesses}, nil
}

func readBuiltBase(raw []byte, request sourcealignedindex.ExtendedRequest, captured *sourceevidence.Capture) (artifactIdentity, error) {
	anchor := captured.Anchor()
	var value builtBaseWire
	if !decodeBuiltArtifact(raw, &value) || !verifyBuiltSeal(raw, &value, baselineBaseDomain, &value.IndexSHA256) {
		return artifactIdentity{}, fmt.Errorf("overlay drift baseline v2 index has invalid canonical bytes or seal")
	}
	if value.APIVersion != baselineBaseAPI || value.Atomic || value.Canonicalization != baselineCanonical ||
		value.CrossSurfaceDependencies != "unknown" || value.FreshnessStatus != "unknown" ||
		value.InventoryParity != "not_evaluated" || value.SourceAlignment != baselineAlignment ||
		value.SystemKnowledgeStatus != "unknown" || value.sourceAnchor() != anchor ||
		!validBaseAttachments(value.Attachments, anchor.EnvelopeSHA256) {
		return artifactIdentity{}, fmt.Errorf("overlay drift baseline v2 index lacks the exact authority-neutral capture binding")
	}
	selected := make(map[string]selectedBaselineWitness, len(request.GoFiles)+3)
	for _, item := range request.GoFiles {
		selected[item.Path] = selectedBaselineWitness{profile: baselineGoProfile, raw: item.Content}
	}
	selected[request.SQLitePath] = selectedBaselineWitness{profile: baselineSQLiteProfile, raw: request.SQLiteSource}
	eventProfile, httpProfile := apicontractlexical.ClosedEventEnvelope202012, apicontractlexical.OpenAPI31PayloadDeclarations
	selected[request.Event.Path] = selectedBaselineWitness{profile: eventProfile, raw: request.Event.Source}
	selected[request.HTTP.Path] = selectedBaselineWitness{profile: httpProfile, raw: request.HTTP.Source}
	if len(selected) != len(request.GoFiles)+3 || !exactWitnesses(value.MatchedPreimages, selected, captured) {
		return artifactIdentity{}, fmt.Errorf("overlay drift baseline v2 index has inexact source witnesses")
	}
	return artifactIdentity{APIVersion: value.APIVersion, ArtifactSHA256: rawDigest(raw), SealSHA256: value.IndexSHA256}, nil
}

func validBaseAttachments(items []builtBaseAttachment, envelopeSHA256 string) bool {
	profiles := [...]string{
		baselineGoProfile, baselineSQLiteProfile,
		apicontractlexical.ClosedEventEnvelope202012, apicontractlexical.OpenAPI31PayloadDeclarations,
	}
	if len(items) != len(profiles) {
		return false
	}
	for i, item := range items {
		if item.Profile != profiles[i] || !validDigest(item.ArtifactSHA256) || !validDigest(item.UpstreamSHA256) ||
			i > 0 && item.UpstreamSHA256 != envelopeSHA256 {
			return false
		}
	}
	return true
}

func readBuiltOverlay(raw []byte, base artifactIdentity, inputs sourcealignedindex.OverlayInputs, captured *sourceevidence.Capture) (artifactIdentity, []overlayWitness, error) {
	var value builtOverlayWire
	if !decodeBuiltArtifact(raw, &value) || !verifyBuiltSeal(raw, &value, baselineOverlayDomain, &value.OverlaySHA256) {
		return artifactIdentity{}, nil, fmt.Errorf("overlay drift baseline overlay has invalid canonical bytes or seal")
	}
	if value.APIVersion != baselineOverlayAPI || value.Atomic || value.Authority != "none" ||
		value.Canonicalization != baselineCanonical || value.CoverageAggregation != "not_performed" ||
		value.CrossSurfaceDependencies != "unknown" || value.FreshnessStatus != "unknown" ||
		value.G3Eligible || !value.InvestigationRequired || value.SourceAlignment != baselineAlignment ||
		value.SystemKnowledgeStatus != "unknown" || value.sourceAnchor() != captured.Anchor() ||
		value.BaseIndex != (builtOverlayBase{APIVersion: base.APIVersion, ArtifactSHA256: base.ArtifactSHA256, IndexSHA256: base.SealSHA256}) {
		return artifactIdentity{}, nil, fmt.Errorf("overlay drift baseline overlay differs from its exact base or capture boundary")
	}
	selected, err := selectOverlayAttachments(inputs)
	if err != nil {
		return artifactIdentity{}, nil, err
	}
	witnesses, err := checkOverlayAttachments(value.Attachments, selected, captured)
	if err != nil {
		return artifactIdentity{}, nil, err
	}
	return artifactIdentity{APIVersion: value.APIVersion, ArtifactSHA256: rawDigest(raw), SealSHA256: value.OverlaySHA256}, witnesses, nil
}

func selectOverlayAttachments(inputs sourcealignedindex.OverlayInputs) (map[string]selectedBaselineAttachment, error) {
	selected := make(map[string]selectedBaselineAttachment, 2)
	if inputs.ReleaseWorkflow != nil {
		if len(inputs.ReleaseWorkflow) == 0 || len(inputs.ReleaseWorkflow) > 64<<10 {
			return nil, fmt.Errorf("overlay drift release workflow witness is outside bounds")
		}
		witnesses := map[string]selectedBaselineWitness{
			releaseworkflowlexical.WorkflowPath: {profile: baselineRelease, raw: inputs.ReleaseWorkflow},
		}
		selected[baselineRelease] = selectedBaselineAttachment{api: baselineReleaseAPI, status: "partial", witnesses: witnesses}
	}
	if event := inputs.Event; event != nil {
		witnesses, err := selectEventWitnesses(event)
		if err != nil {
			return nil, err
		}
		selected[baselineEvent] = selectedBaselineAttachment{api: baselineEventAPI, status: "unknown", witnesses: witnesses}
	}
	return selected, nil
}

func selectEventWitnesses(event *sourcealignedindex.EventOverlayInput) (map[string]selectedBaselineWitness, error) {
	if len(event.Documents) > 32 || len(event.RegistrySource) > 64<<10 {
		return nil, fmt.Errorf("overlay drift event selection exceeds witness bounds")
	}
	selected := make(map[string]selectedBaselineWitness, len(event.Documents)+1)
	for _, item := range event.Documents {
		if len(item.Source) == 0 || len(item.Source) > 512<<10 {
			return nil, fmt.Errorf("overlay drift AsyncAPI witness is outside bounds")
		}
		if _, duplicate := selected[item.Path]; duplicate {
			return nil, fmt.Errorf("overlay drift event witness paths must be distinct")
		}
		selected[item.Path] = selectedBaselineWitness{profile: baselineAsyncAPI, raw: item.Source}
	}
	if len(event.RegistrySource) != 0 {
		if _, duplicate := selected[event.RegistryPath]; duplicate {
			return nil, fmt.Errorf("overlay drift event witness paths must be distinct")
		}
		selected[event.RegistryPath] = selectedBaselineWitness{profile: baselineRegistry, raw: event.RegistrySource}
	}
	return selected, nil
}

func checkOverlayAttachments(items []builtOverlayAttachment, selected map[string]selectedBaselineAttachment, captured *sourceevidence.Capture) ([]overlayWitness, error) {
	if len(items) == 0 || len(items) > 2 || len(items) != len(selected) {
		return nil, fmt.Errorf("overlay drift baseline overlay has an inexact attachment family selection")
	}
	results := make([]overlayWitness, 0, 34)
	for i, item := range items {
		want, ok := selected[item.Profile]
		if !ok || i > 0 && items[i-1].Profile >= item.Profile ||
			item.APIVersion != want.api || item.ObservationStatus != want.status ||
			!validDigest(item.ArtifactSHA256) || !validDigest(item.NativeSHA256) ||
			!exactWitnesses(item.Witnesses, want.witnesses, captured) {
			return nil, fmt.Errorf("overlay drift baseline overlay has an inexact attachment or source witness")
		}
		for _, witness := range item.Witnesses {
			results = append(results, overlayWitness{AttachmentProfile: item.Profile, Source: witness})
		}
	}
	return results, nil
}

func exactWitnesses(witnesses []sourceWitness, selected map[string]selectedBaselineWitness, captured *sourceevidence.Capture) bool {
	if witnesses == nil || len(witnesses) != len(selected) {
		return false
	}
	for i, witness := range witnesses {
		want, ok := selected[witness.Path]
		entry, present := captured.Witness(witness.Path)
		if !ok || !present || i > 0 && witnesses[i-1].Path >= witness.Path ||
			witness.Profile != want.profile || witness.Bytes != int64(len(want.raw)) ||
			witness.ContentSHA256 != rawDigest(want.raw) || witness.Path != entry.Path ||
			witness.Bytes != entry.Bytes || witness.ContentSHA256 != entry.ContentSHA256 ||
			witness.EntrySHA256 != entry.EntrySHA256 || witness.PathSHA256 != entry.PathSHA256 {
			return false
		}
	}
	return true
}

func (value builtBaseWire) sourceAnchor() captureAnchor {
	return captureAnchor{
		EnvelopeSHA256: value.SourceEnvelopeSHA256, ManifestSHA256: value.SourceManifestSHA256,
		ProjectID: value.ProjectID, RunID: value.RunID, SnapshotSHA256: value.SourceSnapshotSHA256,
	}
}

func (value builtOverlayWire) sourceAnchor() captureAnchor {
	return captureAnchor{
		EnvelopeSHA256: value.SourceEnvelopeSHA256, ManifestSHA256: value.SourceManifestSHA256,
		ProjectID: value.ProjectID, RunID: value.RunID, SnapshotSHA256: value.SourceSnapshotSHA256,
	}
}

func decodeBuiltArtifact(raw []byte, value any) bool {
	return len(raw) != 0 && len(raw) <= maxWireBytes && json.Unmarshal(raw, value) == nil
}

func verifyBuiltSeal(raw []byte, value any, domain string, seal *string) bool {
	if !validDigest(*seal) {
		return false
	}
	canonical, err := encodeCanonical(value)
	if err != nil || !bytes.Equal(raw, canonical) {
		return false
	}
	expected := *seal
	*seal = ""
	preimage, err := encodeCanonical(value)
	*seal = expected
	return err == nil && domainDigest(domain, preimage) == expected
}
