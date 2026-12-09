package adrreferenceindex

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"forgeos/forge-core/internal/adrdeclarationlexical"
	"forgeos/forge-core/internal/adrv2"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	adrReferenceNativeAPI    = "forgeos.governance.source-bound-adr-declaration/v1"
	adrReferenceNativeDomain = "forgeos.governance.source-bound-adr-declaration.v1\x00"
	maxADRReferenceDocuments = 16
	maxADRReferenceBytes     = 2 << 20
	maxADRReferenceCount     = 4_096
	maxADRReferencePathBytes = 16 << 10
)

// This mirror only consumes output built locally by the native producer; no
// receipt or reference row can be supplied as a replacement for original bytes.
type adrReferenceNativeReport struct {
	ADRCoverage               string                    `json:"adr_coverage"`
	APIVersion                string                    `json:"api_version"`
	Atomic                    bool                      `json:"atomic"`
	AuthorityAttested         bool                      `json:"authority_attested"`
	Canonicalization          string                    `json:"canonicalization"`
	Declaration               adrReferenceNativeDetails `json:"declaration"`
	DeclarationSHA256         string                    `json:"declaration_sha256"`
	FreshnessStatus           string                    `json:"freshness_status"`
	ProjectID                 string                    `json:"project_id"`
	ReferenceResolutionStatus string                    `json:"reference_resolution_status"`
	RunID                     string                    `json:"run_id"`
	Source                    adrReferenceNativeSource  `json:"source"`
	SystemKnowledgeStatus     string                    `json:"system_knowledge_status"`
}

type adrReferenceNativeDetails struct {
	ADRID        string              `json:"adr_id"`
	BodySHA256   string              `json:"body_sha256"`
	DocumentName string              `json:"document_name"`
	References   map[string][]string `json:"references"`
	SelfSHA256   string              `json:"self_sha256"`
	Status       string              `json:"status"`
}

type adrReferenceNativeSource struct {
	Bytes          int64  `json:"bytes"`
	ContentSHA256  string `json:"content_sha256"`
	EntrySHA256    string `json:"entry_sha256"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Path           string `json:"path"`
	PathSHA256     string `json:"path_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type adrNativeReferenceKey struct{ family, token string }

func deriveADRReferences(base baseAnchor, capture []byte, selected []ContractSource) ([]ADRReferenceDeclaration, []adrReferenceRow, error) {
	sorted, want, err := prepareADRReferenceSelections(selected)
	if err != nil {
		return nil, nil, err
	}
	matches, err := matchADRReferenceEntries(base, capture, want)
	if err != nil {
		return nil, nil, err
	}
	documents := make([]ADRReferenceDeclaration, 0, len(sorted))
	ids := make(map[string]struct{}, len(sorted))
	rows := make(map[adrNativeReferenceKey][]string)
	remaining := maxADRReferenceCount
	for i, selected := range sorted {
		doc, families, err := projectADRReferenceNative(base, matches[i], capture, selected)
		if err != nil {
			return nil, nil, err
		}
		if _, duplicate := ids[doc.ADRID]; duplicate {
			return nil, nil, fmt.Errorf("ADR reference selection includes duplicate ADR ID %q", doc.ADRID)
		}
		ids[doc.ADRID] = struct{}{}
		if err := appendADRReferenceRows(rows, families, doc.Path, &remaining); err != nil {
			return nil, nil, err
		}
		documents = append(documents, doc)
	}
	return documents, sortedADRReferenceRows(rows), nil
}

func prepareADRReferenceSelections(selected []ContractSource) ([]ContractSource, map[string][]byte, error) {
	if len(selected) > maxADRReferenceDocuments {
		return nil, nil, fmt.Errorf("ADR reference document selection exceeds its bound")
	}
	want := make(map[string][]byte, len(selected))
	remaining := maxADRReferenceBytes
	for _, selection := range selected {
		if len(selection.Path) == 0 || len(selection.Path) > maxADRReferencePathBytes || !strings.HasSuffix(selection.Path, ".md") ||
			len(selection.Source) == 0 || len(selection.Source) > adrv2.MaxDocumentBytes || len(selection.Source) > remaining {
			return nil, nil, fmt.Errorf("ADR reference document selection is outside profile bounds")
		}
		if _, duplicate := want[selection.Path]; duplicate {
			return nil, nil, fmt.Errorf("ADR reference selection includes duplicate path %q", selection.Path)
		}
		want[selection.Path] = selection.Source
		remaining -= len(selection.Source)
	}
	sorted := slices.Clone(selected)
	slices.SortFunc(sorted, func(a, b ContractSource) int { return cmp.Compare(a.Path, b.Path) })
	return sorted, want, nil
}

func matchADRReferenceEntries(base baseAnchor, capture []byte, want map[string][]byte) ([]sourceevidence.RegularWitness, error) {
	if base.APIVersion != extendedAPI || !isADRReferenceDigest(base.ArtifactSHA256) || !isADRReferenceDigest(base.IndexSHA256) {
		return nil, fmt.Errorf("ADR reference index requires an opaque extended source index")
	}
	decoded, err := sourceevidence.Decode(capture)
	if err != nil {
		return nil, fmt.Errorf("ADR reference index capture: %w", err)
	}
	spine := decoded.Anchor()
	if spine.EnvelopeSHA256 != base.SourceEnvelopeSHA256 || spine.SnapshotSHA256 != base.SourceSnapshotSHA256 ||
		spine.ManifestSHA256 != base.SourceManifestSHA256 || spine.ProjectID != base.ProjectID || spine.RunID != base.RunID {
		return nil, fmt.Errorf("ADR reference capture does not match its extended source index")
	}
	return matchSelectedADRPreimages(decoded, want)
}

func matchSelectedADRPreimages(capture *sourceevidence.Capture, want map[string][]byte) ([]sourceevidence.RegularWitness, error) {
	paths := make([]string, 0, len(want))
	for logicalPath := range want {
		paths = append(paths, logicalPath)
	}
	slices.Sort(paths)
	matches := make([]sourceevidence.RegularWitness, 0, len(paths))
	for _, logicalPath := range paths {
		entry, visible := capture.Witness(logicalPath)
		if !visible {
			return nil, fmt.Errorf("source index has selected preimages not admitted by the source spine")
		}
		content := want[logicalPath]
		if entry.Bytes != int64(len(content)) || entry.ContentSHA256 != rawDigest(content) {
			return nil, fmt.Errorf("source index preimage is not the exact regular spine entry (%s)", adrReferenceNativeAPI)
		}
		matches = append(matches, entry)
	}
	return matches, nil
}

func projectADRReferenceNative(base baseAnchor, match sourceevidence.RegularWitness, capture []byte, selection ContractSource) (ADRReferenceDeclaration, map[string][]string, error) {
	raw, err := adrdeclarationlexical.Project(adrdeclarationlexical.Request{
		ProjectProduction: capture, ADRSource: selection.Source, Path: selection.Path,
	})
	if err != nil {
		return ADRReferenceDeclaration{}, nil, fmt.Errorf("ADR reference declaration %q: %w", selection.Path, err)
	}
	var native adrReferenceNativeReport
	if err := json.Unmarshal(raw, &native); err != nil {
		return ADRReferenceDeclaration{}, nil, fmt.Errorf("decode native ADR reference declaration: %w", err)
	}
	if err := validateADRReferenceNative(&native, raw, base, match); err != nil {
		return ADRReferenceDeclaration{}, nil, err
	}
	return ADRReferenceDeclaration{
		ADRID: native.Declaration.ADRID, ArtifactSHA256: rawDigest(raw), BodySHA256: native.Declaration.BodySHA256,
		Bytes: native.Source.Bytes, ContentSHA256: native.Source.ContentSHA256, DeclarationSHA256: native.DeclarationSHA256,
		DocumentName: native.Declaration.DocumentName, EntrySHA256: native.Source.EntrySHA256, Path: native.Source.Path,
		PathSHA256: native.Source.PathSHA256, SelfSHA256: native.Declaration.SelfSHA256, Status: native.Declaration.Status,
	}, native.Declaration.References, nil
}

func validateADRReferenceNative(native *adrReferenceNativeReport, raw []byte, base baseAnchor, match sourceevidence.RegularWitness) error {
	if native.APIVersion != adrReferenceNativeAPI || native.Canonicalization != "forgeos.canonical-json/v1" ||
		native.Atomic || native.AuthorityAttested || native.ADRCoverage != "partial" ||
		native.FreshnessStatus != "unknown" || native.ReferenceResolutionStatus != "not_performed" ||
		native.SystemKnowledgeStatus != "unknown" || native.Declaration.Status != adrv2.Status {
		return fmt.Errorf("native ADR reference declaration is outside its authority-neutral profile")
	}
	if native.ProjectID != base.ProjectID || native.RunID != base.RunID ||
		native.Source.EnvelopeSHA256 != base.SourceEnvelopeSHA256 || native.Source.SnapshotSHA256 != base.SourceSnapshotSHA256 ||
		native.Source.ManifestSHA256 != base.SourceManifestSHA256 || native.Source.Path != match.Path ||
		native.Source.Bytes != match.Bytes || native.Source.ContentSHA256 != match.ContentSHA256 ||
		native.Source.EntrySHA256 != match.EntrySHA256 || native.Source.PathSHA256 != match.PathSHA256 ||
		native.Declaration.DocumentName != path.Base(match.Path) || native.Declaration.ADRID == "" ||
		!isADRReferenceDigest(native.Declaration.BodySHA256) || !isADRReferenceDigest(native.Declaration.SelfSHA256) {
		return fmt.Errorf("native ADR reference declaration is not bound to the exact selected source")
	}
	return verifyADRNativeSeal(*native, raw)
}

func verifyADRNativeSeal(native adrReferenceNativeReport, raw []byte) error {
	canonical, err := encodeCanonicalWire(native)
	if err != nil || !bytes.Equal(canonical, raw) {
		return fmt.Errorf("native ADR reference declaration is not exact canonical JSON")
	}
	want := native.DeclarationSHA256
	native.DeclarationSHA256 = ""
	preimage, err := encodeCanonicalWire(native)
	if err != nil || domainDigest(adrReferenceNativeDomain, preimage) != want {
		return fmt.Errorf("native ADR reference declaration has an invalid seal")
	}
	return nil
}

func isADRReferenceDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func appendADRReferenceRows(rows map[adrNativeReferenceKey][]string, families map[string][]string, path string, remaining *int) error {
	if len(families) != 10 {
		return fmt.Errorf("native ADR reference declaration has an incomplete reference family set")
	}
	for family, tokens := range families {
		if !isADRReferenceFamily(family) || tokens == nil {
			return fmt.Errorf("native ADR reference declaration has an invalid reference family")
		}
		if len(tokens) > *remaining {
			return fmt.Errorf("ADR reference occurrences exceed their bound")
		}
		*remaining -= len(tokens)
		for i, token := range tokens {
			if token == "" || i > 0 && tokens[i-1] >= token {
				return fmt.Errorf("native ADR reference tokens are not strictly sorted literals")
			}
			key := adrNativeReferenceKey{family, token}
			rows[key] = append(rows[key], path)
		}
	}
	return nil
}

func sortedADRReferenceRows(rows map[adrNativeReferenceKey][]string) []adrReferenceRow {
	result := make([]adrReferenceRow, 0, len(rows))
	for key, paths := range rows {
		// Documents were processed in strict path order, with unique tokens in each family.
		result = append(result, adrReferenceRow{Family: key.family, Token: key.token, Paths: paths})
	}
	slices.SortFunc(result, func(a, b adrReferenceRow) int {
		if order := cmp.Compare(a.Family, b.Family); order != 0 {
			return order
		}
		return cmp.Compare(a.Token, b.Token)
	})
	return result
}
