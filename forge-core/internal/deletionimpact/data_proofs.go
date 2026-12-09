package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	nativeDataAPI    = "forgeos.governance.source-bound-data-lifecycle-preview/v1"
	nativeDataDomain = "forgeos.governance.source-bound-data-lifecycle-preview.v1\x00"
)

type dataEvidence struct {
	Identity  artifactIdentity
	asset     *nativeDataAsset
	migration *nativeDataMigration
	raw       json.RawMessage
}

// Private wire mirrors deliberately do not expose a caller-provided preview input.
// Field order is part of verifying the owning producer's canonical seal.
type nativeDataPreview struct {
	Alternatives             []nativeDataAlternative `json:"alternatives"`
	APIVersion               string                  `json:"api_version"`
	Asset                    *nativeDataAsset        `json:"asset"`
	Atomic                   bool                    `json:"atomic"`
	Authorization            string                  `json:"authorization"`
	Canonicalization         string                  `json:"canonicalization"`
	Capture                  sourceevidence.Anchor   `json:"capture"`
	FreshnessStatus          string                  `json:"freshness_status"`
	ImpactStatus             string                  `json:"impact_status"`
	Migration                *nativeDataMigration    `json:"migration"`
	MigrationExecutionStatus string                  `json:"migration_execution_status"`
	PIIStatus                string                  `json:"pii_status"`
	ReportSHA256             string                  `json:"report_sha256"`
	RequiresInvestigation    bool                    `json:"requires_investigation"`
	ReviewRequests           []nativeDataReview      `json:"review_requests"`
	SelectedAlternative      *string                 `json:"selected_alternative"`
	SystemKnowledgeStatus    string                  `json:"system_knowledge_status"`
	UnobservedSurfaces       []string                `json:"unobserved_surfaces"`
}

type nativeDataAlternative struct {
	DecisionStatus      string   `json:"decision_status"`
	ID                  string   `json:"id"`
	Requirements        []string `json:"requirements"`
	ReversibilityStatus string   `json:"reversibility_status"`
	Tradeoffs           []string `json:"tradeoffs"`
}

type nativeDataReview struct {
	Lane       string   `json:"lane"`
	ProofKinds []string `json:"proof_kinds"`
	Status     string   `json:"status"`
}

type nativeDataAsset struct {
	AssetID              string              `json:"asset_id"`
	ClassificationStatus string              `json:"classification_status"`
	Migration            nativeDataSelection `json:"migration"`
	Source               sourceProof         `json:"source"`
}

type nativeDataSelection struct {
	Constant string `json:"constant"`
	Path     string `json:"path"`
	Table    string `json:"table"`
}

type nativeDataMigration struct {
	ArtifactSHA256           string             `json:"artifact_sha256"`
	Columns                  []nativeDataColumn `json:"columns"`
	Constant                 string             `json:"constant"`
	DeclarationsSHA256       string             `json:"declarations_sha256"`
	GapCount                 int                `json:"gap_count"`
	Indexes                  []nativeDataIndex  `json:"indexes"`
	Source                   sourceProof        `json:"source"`
	Status                   string             `json:"status"`
	Table                    *nativeDataTable   `json:"table"`
	UnmatchedClassifications []string           `json:"unmatched_classifications"`
}

type nativeDataColumn struct {
	Classification string               `json:"classification"`
	DeclaredType   string               `json:"declared_type"`
	Name           string               `json:"name"`
	NameRange      byteRange            `json:"name_range"`
	Reference      *nativeDataReference `json:"reference"`
	SourceRange    byteRange            `json:"source_range"`
}

type nativeDataReference struct {
	Column      string    `json:"column"`
	Resolution  string    `json:"resolution"`
	SourceRange byteRange `json:"source_range"`
	Table       string    `json:"table"`
}

type nativeDataTable struct {
	Name        string    `json:"name"`
	NameRange   byteRange `json:"name_range"`
	SourceRange byteRange `json:"source_range"`
}

type nativeDataIndex struct {
	Columns     []string  `json:"columns"`
	Name        string    `json:"name"`
	SourceRange byteRange `json:"source_range"`
	Unique      bool      `json:"unique"`
}

func projectData(req Request, capture *sourceevidence.Capture) (dataEvidence, error) {
	selected := datalifecycleplan.MigrationInput{
		Path: req.Index.SQLitePath, Constant: req.Index.SQLiteConstant, Source: req.Index.SQLiteSource,
	}
	raw, err := datalifecycleplan.Build(datalifecycleplan.Request{
		ProjectProduction: req.Index.ProjectProduction, Asset: req.Asset, Migration: &selected,
	})
	if err != nil {
		return dataEvidence{}, fmt.Errorf("build native data lifecycle preview: %w", err)
	}
	preview, err := decodeNativeData(raw, capture.Anchor())
	if err != nil {
		return dataEvidence{}, err
	}
	if err := checkNativeDataWitnesses(preview, capture, req.Asset, selected); err != nil {
		return dataEvidence{}, err
	}
	return dataEvidence{
		Identity: artifactIdentity{ArtifactSHA256: rawDigest(raw), ReportSHA256: preview.ReportSHA256},
		asset:    preview.Asset, migration: preview.Migration, raw: raw,
	}, nil
}

func decodeNativeData(raw []byte, anchor sourceevidence.Anchor) (nativeDataPreview, error) {
	var preview nativeDataPreview
	if len(raw) == 0 || len(raw) > maxWireBytes || json.Unmarshal(raw, &preview) != nil {
		return nativeDataPreview{}, fmt.Errorf("native data lifecycle preview is outside its wire profile")
	}
	canonical, err := encodeCanonical(preview)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nativeDataPreview{}, fmt.Errorf("native data lifecycle preview is not canonical")
	}
	seal := preview.ReportSHA256
	preview.ReportSHA256 = ""
	preimage, err := encodeCanonical(preview)
	if err != nil || !validDigest(seal) || domainDigest(nativeDataDomain, preimage) != seal {
		return nativeDataPreview{}, fmt.Errorf("native data lifecycle preview seal does not match")
	}
	preview.ReportSHA256 = seal
	if preview.APIVersion != nativeDataAPI || preview.Canonicalization != "forgeos.canonical-json/v1" ||
		preview.Capture != anchor || !preview.isAdvisory() {
		return nativeDataPreview{}, fmt.Errorf("native data lifecycle preview differs in capture or nonauthority scope")
	}
	return preview, nil
}

func (p nativeDataPreview) isAdvisory() bool {
	if p.Atomic || p.Authorization != "none" || p.FreshnessStatus != "unknown" || p.ImpactStatus != "unknown" ||
		p.MigrationExecutionStatus != "not_observed" || p.PIIStatus != "not_verified" || !p.RequiresInvestigation ||
		p.SelectedAlternative != nil || p.SystemKnowledgeStatus != "unknown" {
		return false
	}
	strategies := [...]string{"anonymize_and_retain", "hard_delete", "soft_delete"}
	lanes := [...]string{"data", "qa", "release", "security"}
	if len(p.Alternatives) != len(strategies) || len(p.ReviewRequests) != len(lanes) {
		return false
	}
	for i, choice := range p.Alternatives {
		if choice.ID != strategies[i] || choice.DecisionStatus != "not_evaluated" || choice.ReversibilityStatus != "unknown" {
			return false
		}
	}
	for i, review := range p.ReviewRequests {
		if review.Lane != lanes[i] || review.Status != "requires_investigation" {
			return false
		}
	}
	return true
}

func checkNativeDataWitnesses(p nativeDataPreview, capture *sourceevidence.Capture,
	asset *datalifecycleplan.DocumentInput, migration datalifecycleplan.MigrationInput) error {
	m := p.Migration
	if m == nil || m.Constant != migration.Constant || !validDigest(m.ArtifactSHA256) || !validDigest(m.DeclarationsSHA256) ||
		!matchesDataSource(capture, m.Source, migration.Path, migration.Source) {
		return fmt.Errorf("native data lifecycle preview lacks the exact selected migration witness")
	}
	if asset == nil {
		if p.Asset != nil || m.Status != "asset_not_selected" || m.Table != nil {
			return fmt.Errorf("native data lifecycle preview promotes an unselected asset")
		}
		return nil
	}
	a := p.Asset
	if a == nil || a.AssetID == "" || a.Migration.Path != migration.Path || a.Migration.Constant != migration.Constant ||
		a.Migration.Table == "" || !matchesDataSource(capture, a.Source, asset.Path, asset.Source) ||
		a.ClassificationStatus != "declared_only" && a.ClassificationStatus != "not_declared" {
		return fmt.Errorf("native data lifecycle preview lacks the exact selected asset witness")
	}
	if m.Status == "selected_table_not_observed" && m.Table == nil {
		return nil
	}
	if m.Status != "declared_table_observed" || m.Table == nil || m.Table.Name != a.Migration.Table ||
		!matchesDataTable(*m.Table, migration.Source) {
		return fmt.Errorf("native data lifecycle preview lacks exact selected SQLite table ranges")
	}
	return nil
}

func matchesDataSource(capture *sourceevidence.Capture, proof sourceProof, path string, raw []byte) bool {
	witness, ok := capture.Witness(path)
	return ok && proof == (sourceProof{
		Bytes: witness.Bytes, ContentSHA256: witness.ContentSHA256, EntrySHA256: witness.EntrySHA256,
		Path: witness.Path, PathSHA256: witness.PathSHA256,
	}) && witness.Bytes == int64(len(raw)) && witness.ContentSHA256 == rawDigest(raw)
}

func matchesDataTable(table nativeDataTable, raw []byte) bool {
	span, name := table.SourceRange, table.NameRange
	return span.StartByte >= 0 && span.StartByte <= name.StartByte && name.StartByte < name.EndByte &&
		name.EndByte <= span.EndByte && span.EndByte <= len(raw) && string(raw[name.StartByte:name.EndByte]) == table.Name
}

func matchData(report dataEvidence, declaration associationDeclaration) (*tableLinkEvidence, error) {
	a, m := report.asset, report.migration
	if m == nil || m.Status == "declared_table_observed" && (a == nil || m.Table == nil) {
		return nil, fmt.Errorf("native data lifecycle preview lacks a verified table proof")
	}
	if m.Status != "declared_table_observed" {
		return nil, nil
	}
	asset := dataAssetLocator{AssetID: a.AssetID, ContentSHA256: a.Source.ContentSHA256, Path: a.Source.Path}
	sqlite := sqliteLocator{Constant: m.Constant, ContentSHA256: m.Source.ContentSHA256, Path: m.Source.Path, Table: m.Table.Name}
	if declaration.DataAsset != asset || declaration.SQLite != sqlite {
		return nil, nil
	}
	return &tableLinkEvidence{AssetID: asset.AssetID, NameRange: m.Table.NameRange, SourceRange: m.Table.SourceRange, SQLite: sqlite}, nil
}
