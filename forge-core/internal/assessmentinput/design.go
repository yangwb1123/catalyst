package assessmentinput

import (
	"fmt"

	"forgeos/forge-core/internal/outputbinding"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	designDomain               = "forgeos.governance.assessment-input-design-bindings.v1\x00"
	maxDesignFiles             = 128
	maxDesignFileBytes         = 1 << 20
	maxDesignBytes             = 8 << 20
	maxDesignManifestBytes     = 2 << 20
	maxDesignArtifactPathBytes = 4096
)

// DesignSource supplies the complete preimage of one selected manifest row.
// Sources are strictly sorted by repository-relative path and read as bytes;
// the builder never opens the path or treats the contents as instructions.
type DesignSource struct {
	Path    string
	Content []byte
}

// DesignNodeInput assigns selected file witnesses to a declared 02–07 slot.
// A declared_not_applicable slot needs both a reason label and evidence; the
// builder does not determine applicability, ownership, or review outcome.
type DesignNodeInput struct {
	NodeID string
	Status string
	Reason string
	Paths  []string
}

type designWitness struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type designNodeEvidence struct {
	NodeID    string          `json:"node_id"`
	Reason    string          `json:"reason"`
	Status    string          `json:"status"`
	Witnesses []designWitness `json:"witnesses"`
}

type designEvidence struct {
	DesignSHA256         string               `json:"design_sha256"`
	ManifestRawSHA256    string               `json:"manifest_raw_sha256"`
	ManifestSHA256       string               `json:"manifest_sha256"`
	Nodes                []designNodeEvidence `json:"nodes"`
	SourceEnvelopeSHA256 string               `json:"source_envelope_sha256"`
	SourceManifestSHA256 string               `json:"source_manifest_sha256"`
	Status               string               `json:"status"`
}

func projectDesign(manifest []byte, choices []DesignNodeInput, sources []DesignSource, spine projectsnapshot.Envelope) (designEvidence, error) {
	if len(manifest) > maxDesignManifestBytes || len(sources) > maxDesignFiles {
		return designEvidence{}, fmt.Errorf("assessment design manifest wire or file selection exceeds profile bounds")
	}
	artifact, err := outputbinding.DecodeCanonicalManifest(manifest)
	if err != nil {
		return designEvidence{}, fmt.Errorf("assessment design manifest: %w", err)
	}
	if err := matchDesignPreimages(artifact.Items, sources); err != nil {
		return designEvidence{}, err
	}
	witnesses, err := selectDesignWitnesses(artifact.Items, spine.Snapshot.SourceManifest.Entries)
	if err != nil {
		return designEvidence{}, err
	}
	nodes, err := bindDesignNodes(choices, witnesses)
	if err != nil {
		return designEvidence{}, err
	}
	result := designEvidence{
		ManifestRawSHA256: rawDigest(manifest), ManifestSHA256: artifact.ManifestSHA256,
		Nodes: nodes, SourceEnvelopeSHA256: spine.EnvelopeSHA256,
		SourceManifestSHA256: spine.Snapshot.SourceManifestSHA256, Status: "source_bound_declarations",
	}
	wire, err := encodeWire(result)
	if err != nil {
		return designEvidence{}, fmt.Errorf("assessment design bindings: %w", err)
	}
	result.DesignSHA256 = domainDigest(designDomain, wire)
	return result, nil
}

func matchDesignPreimages(items []outputbinding.ManifestItem, sources []DesignSource) error {
	if len(items) > maxDesignFiles || len(sources) != len(items) {
		return fmt.Errorf("assessment design manifest and selected preimages must match within %d files", maxDesignFiles)
	}
	remaining := int64(maxDesignBytes)
	for i, item := range items {
		source := sources[i]
		if item.Bytes > maxDesignFileBytes || item.Bytes > remaining {
			return fmt.Errorf("assessment design source exceeds per-file or aggregate limits")
		}
		remaining -= item.Bytes
		if source.Path != item.Path || int64(len(source.Content)) != item.Bytes || rawDigest(source.Content) != item.SHA256 {
			return fmt.Errorf("assessment design source %d differs from its exact ordered manifest row", i)
		}
	}
	return nil
}

func selectDesignWitnesses(items []outputbinding.ManifestItem, entries []projectsnapshot.Entry) (map[string]designWitness, error) {
	selected := make(map[string]outputbinding.ManifestItem, len(items))
	for _, item := range items {
		selected[item.Path] = item
	}
	witnesses := make(map[string]designWitness, len(items))
	for _, entry := range entries {
		item, wanted := selected[entry.Path]
		if !wanted {
			continue
		}
		if _, duplicate := witnesses[entry.Path]; duplicate ||
			entry.Kind != "regular" || entry.ContentSHA256 == nil || entry.Bytes != item.Bytes ||
			*entry.ContentSHA256 != item.SHA256 || entry.EntrySHA256 == "" || entry.PathSHA256 == "" {
			return nil, fmt.Errorf("assessment design preimage is not one exact included regular capture entry")
		}
		witnesses[entry.Path] = designWitness{
			Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EntrySHA256: entry.EntrySHA256,
			Path: entry.Path, PathSHA256: entry.PathSHA256,
		}
	}
	if len(witnesses) != len(selected) {
		return nil, fmt.Errorf("assessment design selects a file not included in the capture")
	}
	return witnesses, nil
}

func bindDesignNodes(choices []DesignNodeInput, available map[string]designWitness) ([]designNodeEvidence, error) {
	ids := [...]string{"02", "03", "04", "05", "06", "07"}
	if len(choices) != len(ids) {
		return nil, fmt.Errorf("assessment design must enumerate exactly six slot declarations")
	}
	nodes := make([]designNodeEvidence, 0, len(ids))
	for i, chosen := range choices {
		if chosen.NodeID != ids[i] || !validDesignChoice(chosen) {
			return nil, fmt.Errorf("assessment design node %s has an invalid status, reason, or file selection", ids[i])
		}
		rows := make([]designWitness, 0, len(chosen.Paths))
		for j, path := range chosen.Paths {
			if len(path) == 0 || len(path) > maxDesignArtifactPathBytes || j > 0 && chosen.Paths[j-1] >= path {
				return nil, fmt.Errorf("assessment design node %s has an empty, oversized, or unordered witness path", ids[i])
			}
			entry, ok := available[path]
			if !ok {
				return nil, fmt.Errorf("assessment design node %s has a missing or duplicate witness", ids[i])
			}
			delete(available, path)
			rows = append(rows, entry)
		}
		nodes = append(nodes, designNodeEvidence{
			NodeID: chosen.NodeID, Reason: chosen.Reason, Status: chosen.Status, Witnesses: rows,
		})
	}
	if len(available) != 0 {
		return nil, fmt.Errorf("assessment design manifest contains files not assigned to a slot")
	}
	return nodes, nil
}

func validDesignChoice(choice DesignNodeInput) bool {
	if len(choice.Paths) > maxDesignFiles {
		return false
	}
	switch choice.Status {
	case "present":
		return len(choice.Paths) != 0 && choice.Reason == ""
	case "declared_not_applicable":
		return len(choice.Paths) != 0 && validLabel(choice.Reason)
	case "unknown":
		return len(choice.Paths) == 0 && validLabel(choice.Reason)
	default:
		return false
	}
}
