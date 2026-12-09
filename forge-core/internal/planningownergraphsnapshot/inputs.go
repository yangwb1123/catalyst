package planningownergraphsnapshot

import (
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/planningownership"
	"forgeos/forge-core/internal/projectsnapshot"
)

type ownershipBinding struct {
	CapabilityID string `json:"capability_id"`
	OwnerSkill   string `json:"owner_skill"`
}

type ownershipCoverage struct {
	BindingCount          int64 `json:"binding_count"`
	MappingPackageCount   int64 `json:"mapping_package_count"`
	UniqueCapabilityCount int64 `json:"unique_capability_count"`
}

type ownershipEmbeddedSource struct {
	ContentBytes  int64  `json:"content_bytes"`
	ContentSHA256 string `json:"content_sha256"`
}

type ownershipRequest struct {
	CatalogSource ownershipEmbeddedSource `json:"catalog_source"`
	MappingSource ownershipEmbeddedSource `json:"mapping_source"`
}

type ownershipDocument struct {
	APIVersion       string             `json:"api_version"`
	Bindings         []ownershipBinding `json:"bindings"`
	Canonicalization string             `json:"canonicalization"`
	Coverage         ownershipCoverage  `json:"coverage"`
	ProjectionMode   string             `json:"projection_mode"`
	ProjectionSHA256 string             `json:"projection_sha256"`
	Request          ownershipRequest   `json:"request"`
	RequestSHA256    string             `json:"request_sha256"`
	Status           string             `json:"status"`
}

type ownershipInput struct {
	document ownershipDocument
	raw      []byte
}

type projectInput struct {
	envelope projectsnapshot.Envelope
	raw      []byte
}

type joinedInputs struct {
	ownership ownershipInput
	project   projectInput
}

func decodeInputs(ownershipRaw, projectRaw []byte) (joinedInputs, error) {
	ownership, err := decodeOwnershipInput(ownershipRaw)
	if err != nil {
		return joinedInputs{}, err
	}
	project, err := decodeProjectInput(projectRaw)
	if err != nil {
		return joinedInputs{}, err
	}
	if err := crossBindSourceEntries(ownership, project); err != nil {
		return joinedInputs{}, err
	}
	return joinedInputs{ownership: ownership, project: project}, nil
}

func decodeOwnershipInput(raw []byte) (ownershipInput, error) {
	if len(raw) == 0 || len(raw) > maxOwnershipBytes {
		return ownershipInput{}, fmt.Errorf("ownership projection bytes violate bounds")
	}
	projection, err := planningownership.DecodeProjection(raw)
	if err != nil {
		return ownershipInput{}, fmt.Errorf("decode ownership projection: %w", err)
	}
	if string(projection.CanonicalBytes()) != string(raw) {
		return ownershipInput{}, fmt.Errorf("ownership projection defensive bytes drifted")
	}
	var document ownershipDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return ownershipInput{}, fmt.Errorf("inspect ownership projection: %w", err)
	}
	if err := validateOwnershipCardinality(document); err != nil {
		return ownershipInput{}, err
	}
	return ownershipInput{document: document, raw: append([]byte(nil), raw...)}, nil
}

func validateOwnershipCardinality(value ownershipDocument) error {
	count := len(value.Bindings)
	if count == 0 || count > maxCapabilities || value.Coverage.BindingCount != int64(count) ||
		value.Coverage.UniqueCapabilityCount != int64(count) {
		return fmt.Errorf("ownership capability cardinality is inconsistent")
	}
	owners, capabilities := map[string]struct{}{}, map[string]struct{}{}
	previous := ""
	for _, binding := range value.Bindings {
		if binding.CapabilityID == "" || binding.OwnerSkill == "" ||
			previous >= binding.CapabilityID && previous != "" {
			return fmt.Errorf("ownership bindings are empty, duplicated, or unsorted")
		}
		if _, duplicate := capabilities[binding.CapabilityID]; duplicate {
			return fmt.Errorf("ownership capability is duplicated")
		}
		capabilities[binding.CapabilityID] = struct{}{}
		owners[binding.OwnerSkill] = struct{}{}
		previous = binding.CapabilityID
	}
	if len(owners) == 0 || len(owners) > maxOwners ||
		value.Coverage.MappingPackageCount != int64(len(owners)) {
		return fmt.Errorf("ownership package cardinality is inconsistent")
	}
	return nil
}

func decodeProjectInput(raw []byte) (projectInput, error) {
	if len(raw) == 0 || len(raw) > maxProjectBytes {
		return projectInput{}, fmt.Errorf("project snapshot production bytes violate bounds")
	}
	production, err := projectsnapshot.Decode(raw)
	if err != nil {
		return projectInput{}, fmt.Errorf("decode project snapshot production: %w", err)
	}
	if string(production.JSON()) != string(raw) {
		return projectInput{}, fmt.Errorf("project snapshot defensive bytes drifted")
	}
	return projectInput{envelope: production.Envelope(), raw: append([]byte(nil), raw...)}, nil
}

func crossBindSourceEntries(ownership ownershipInput, project projectInput) error {
	manifest := project.envelope.Snapshot.SourceManifest
	if err := bindRegularEntry(manifest.Entries, catalogPath,
		ownership.document.Request.CatalogSource); err != nil {
		return fmt.Errorf("catalog source binding: %w", err)
	}
	if err := bindRegularEntry(manifest.Entries, mappingPath,
		ownership.document.Request.MappingSource); err != nil {
		return fmt.Errorf("mapping source binding: %w", err)
	}
	return nil
}

func bindRegularEntry(
	entries []projectsnapshot.Entry, path string, source ownershipEmbeddedSource,
) error {
	matches := 0
	for _, entry := range entries {
		if entry.Path != path {
			continue
		}
		matches++
		if entry.Kind != "regular" || entry.ContentSHA256 == nil ||
			entry.Bytes != source.ContentBytes || *entry.ContentSHA256 != source.ContentSHA256 {
			return fmt.Errorf("fixed path is not the exact regular embedded source")
		}
	}
	if matches != 1 {
		return fmt.Errorf("fixed path must occur exactly once")
	}
	return nil
}
