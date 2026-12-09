package sourcealignedindex

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/releaseworkflowlexical"
)

const (
	overlayReleaseAPI      = "forgeos.governance.source-bound-release-workflow-declarations/v1"
	overlayReleaseProfile  = "forgeos-closed-deploy-planning-workflow-v1"
	overlayEventAPI        = "forgeos.governance.source-bound-event-topology-prescan/v1"
	overlayEventProfile    = "explicit-asyncapi-event-topology-prescan-v1"
	overlayAsyncProfile    = "asyncapi-3.0-declarations-v1"
	overlayRegistryProfile = "explicit-event-topology-registry-v1"
)

// EventOverlayInput selects one event declaration and expected roles. The
// overlay supplies its own common project capture to the native projector.
// Only exact regular document/registry bytes can witness declared topology.
type EventOverlayInput struct {
	Documents             []eventtopology.DocumentSource
	RegistryPath          string
	RegistrySource        []byte
	Sender                eventtopology.Endpoint
	ExpectedConsumerRoles []string
}

type releaseOverlayNative struct {
	APIVersion              string `json:"api_version"`
	DeclarationsSHA256      string `json:"declarations_sha256"`
	Profile                 string `json:"profile"`
	ProjectID               string `json:"project_id"`
	ReleaseWorkflowCoverage string `json:"release_workflow_coverage"`
	RunID                   string `json:"run_id"`
	Source                  struct {
		Bytes          int64  `json:"bytes"`
		ContentSHA256  string `json:"content_sha256"`
		EntrySHA256    string `json:"entry_sha256"`
		EnvelopeSHA256 string `json:"envelope_sha256"`
		ManifestSHA256 string `json:"manifest_sha256"`
		Path           string `json:"path"`
		PathSHA256     string `json:"path_sha256"`
		SnapshotSHA256 string `json:"snapshot_sha256"`
	} `json:"source"`
}

func releaseOverlay(envelope projectsnapshot.Envelope, production, source []byte) (overlayAttachment, error) {
	wire, err := releaseworkflowlexical.Project(production, source)
	if err != nil {
		return overlayAttachment{}, fmt.Errorf("release workflow overlay: %w", err)
	}
	snapshot := envelope.Snapshot
	path := releaseworkflowlexical.WorkflowPath
	witness, err := overlayWitness(snapshot.SourceManifest.Entries, path, overlayReleaseProfile, source)
	if err != nil {
		return overlayAttachment{}, err
	}
	var native releaseOverlayNative
	if err := json.Unmarshal(wire, &native); err != nil || native.APIVersion != overlayReleaseAPI ||
		native.Profile != overlayReleaseProfile || native.ProjectID != snapshot.ProjectID || native.RunID != snapshot.RunID ||
		native.ReleaseWorkflowCoverage != "partial" || native.DeclarationsSHA256 == "" ||
		native.Source.EnvelopeSHA256 != envelope.EnvelopeSHA256 ||
		native.Source.ManifestSHA256 != snapshot.SourceManifestSHA256 || native.Source.SnapshotSHA256 != snapshot.SnapshotSHA256 ||
		native.Source.Path != witness.Path || native.Source.Bytes != witness.Bytes ||
		native.Source.ContentSHA256 != witness.ContentSHA256 || native.Source.EntrySHA256 != witness.EntrySHA256 ||
		native.Source.PathSHA256 != witness.PathSHA256 {
		return overlayAttachment{}, fmt.Errorf("release workflow attachment differs from its exact native source witness")
	}
	return overlayAttachment{
		APIVersion: native.APIVersion, ArtifactSHA256: rawDigest(wire), NativeSHA256: native.DeclarationsSHA256,
		ObservationStatus: native.ReleaseWorkflowCoverage, Profile: native.Profile, Witnesses: []preimage{witness},
	}, nil
}

type eventOverlayNative struct {
	APIVersion         string `json:"api_version"`
	EventSupportStatus string `json:"event_support_status"`
	ProjectID          string `json:"project_id"`
	RegistryBinding    *struct {
		Bytes         int64  `json:"bytes"`
		ContentSHA256 string `json:"content_sha256"`
		EntrySHA256   string `json:"entry_sha256"`
		Path          string `json:"path"`
		PathSHA256    string `json:"path_sha256"`
	} `json:"registry_binding"`
	ReportSHA256      string `json:"report_sha256"`
	RunID             string `json:"run_id"`
	SelectedDocuments []struct {
		Path                string `json:"path"`
		SourceContentSHA256 string `json:"source_content_sha256"`
	} `json:"selected_documents"`
	SelectedRegistryPath string `json:"selected_registry_path"`
	SourceEnvelopeSHA256 string `json:"source_envelope_sha256"`
}

func eventOverlay(envelope projectsnapshot.Envelope, production []byte, input EventOverlayInput) (overlayAttachment, error) {
	wire, err := eventtopology.Build(eventtopology.Request{
		ProjectProduction: production, Documents: input.Documents, Sender: input.Sender,
		RegistryPath: input.RegistryPath, RegistrySource: input.RegistrySource,
		ExpectedConsumerRoles: input.ExpectedConsumerRoles,
	})
	if err != nil {
		return overlayAttachment{}, fmt.Errorf("event topology overlay: %w", err)
	}
	snapshot := envelope.Snapshot
	var native eventOverlayNative
	if err := json.Unmarshal(wire, &native); err != nil || native.APIVersion != overlayEventAPI ||
		native.ProjectID != snapshot.ProjectID || native.RunID != snapshot.RunID ||
		native.SourceEnvelopeSHA256 != envelope.EnvelopeSHA256 || native.ReportSHA256 == "" ||
		native.EventSupportStatus != "unknown" || native.SelectedRegistryPath != input.RegistryPath ||
		len(native.SelectedDocuments) != len(input.Documents) {
		return overlayAttachment{}, fmt.Errorf("event topology attachment differs from its native source capture or query")
	}
	witnesses, err := eventOverlayWitnesses(snapshot.SourceManifest.Entries, input, native)
	if err != nil {
		return overlayAttachment{}, err
	}
	return overlayAttachment{
		APIVersion: native.APIVersion, ArtifactSHA256: rawDigest(wire), NativeSHA256: native.ReportSHA256,
		ObservationStatus: native.EventSupportStatus, Profile: overlayEventProfile, Witnesses: witnesses,
	}, nil
}

func eventOverlayWitnesses(entries []projectsnapshot.Entry, input EventOverlayInput, native eventOverlayNative) ([]preimage, error) {
	witnesses := make([]preimage, 0, len(input.Documents)+1)
	for i, document := range input.Documents {
		witness, err := overlayWitness(entries, document.Path, overlayAsyncProfile, document.Source)
		if err != nil {
			return nil, err
		}
		selected := native.SelectedDocuments[i]
		if selected.Path != witness.Path || selected.SourceContentSHA256 != witness.ContentSHA256 {
			return nil, fmt.Errorf("event topology attachment document differs from its exact native source witness")
		}
		witnesses = append(witnesses, witness)
	}
	registry := native.RegistryBinding
	if registry == nil && len(input.RegistrySource) == 0 {
		return witnesses, nil
	}
	if registry == nil || len(input.RegistrySource) == 0 {
		return nil, fmt.Errorf("event topology attachment has an inconsistent registry witness")
	}
	witness, err := overlayWitness(entries, input.RegistryPath, overlayRegistryProfile, input.RegistrySource)
	if err != nil {
		return nil, err
	}
	if registry.Path != witness.Path || registry.Bytes != witness.Bytes || registry.ContentSHA256 != witness.ContentSHA256 ||
		registry.EntrySHA256 != witness.EntrySHA256 || registry.PathSHA256 != witness.PathSHA256 {
		return nil, fmt.Errorf("event topology attachment registry differs from its exact native source witness")
	}
	if slices.ContainsFunc(witnesses, func(other preimage) bool { return other.Path == witness.Path }) {
		return nil, fmt.Errorf("event topology attachment source witness paths must be distinct")
	}
	witnesses = append(witnesses, witness)
	slices.SortFunc(witnesses, func(left, right preimage) int { return cmp.Compare(left.Path, right.Path) })
	return witnesses, nil
}
