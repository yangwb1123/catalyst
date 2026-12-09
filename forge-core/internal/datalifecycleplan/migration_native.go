package datalifecycleplan

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	sqliteNativeAPI         = "forgeos.governance.sqlite-migration-declarations/v1"
	sqliteNativeDomain      = "forgeos.governance.sqlite-migration-declarations.v1\x00"
	maxMigrationSourceBytes = 256 << 10
	maxMigrationPathBytes   = 16 << 10
)

// This mirror is used only on a fresh local native projection, never on
// caller-supplied report bytes. Re-encoding checks the exact native wire.
type sqliteNativeReport struct {
	APIVersion               string                   `json:"api_version"`
	Atomic                   bool                     `json:"atomic"`
	Canonicalization         string                   `json:"canonicalization"`
	Constant                 string                   `json:"constant"`
	CurrentSchemaStatus      string                   `json:"current_schema_status"`
	DataMigrationStatus      string                   `json:"data_schema_migration_status"`
	Declarations             sqliteNativeDeclarations `json:"declarations"`
	DeclarationsSHA256       string                   `json:"declarations_sha256"`
	FreshnessStatus          string                   `json:"freshness_status"`
	MigrationExecutionStatus string                   `json:"migration_execution_status"`
	OtherSurfacesStatus      string                   `json:"other_surfaces_status"`
	ProjectID                string                   `json:"project_id"`
	RunID                    string                   `json:"run_id"`
	Source                   sqliteNativeSource       `json:"source"`
	SQLLiteralRange          byteRange                `json:"sql_literal_range"`
	SystemCompleteness       string                   `json:"system_completeness"`
}

type sqliteNativeSource struct {
	Bytes          int64  `json:"bytes"`
	ContentSHA256  string `json:"content_sha256"`
	EntrySHA256    string `json:"entry_sha256"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Path           string `json:"path"`
	PathSHA256     string `json:"path_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

func (source sqliteNativeSource) proof() sourceProof {
	return sourceProof{Bytes: source.Bytes, ContentSHA256: source.ContentSHA256, EntrySHA256: source.EntrySHA256,
		Path: source.Path, PathSHA256: source.PathSHA256}
}

type sqliteNativeDeclarations struct {
	Gaps           []sqliteNativeGap    `json:"gaps"`
	Indexes        []sqliteNativeIndex  `json:"indexes"`
	Pragmas        []sqliteNativePragma `json:"pragmas"`
	StatementCount int                  `json:"statement_count"`
	Tables         []sqliteNativeTable  `json:"tables"`
}

type sqliteNativeGap struct {
	ReasonCode  string    `json:"reason_code"`
	SourceRange byteRange `json:"source_range"`
}

type sqliteNativeTable struct {
	Columns     []sqliteNativeColumn `json:"columns"`
	Name        string               `json:"name"`
	NameRange   byteRange            `json:"name_range"`
	SourceRange byteRange            `json:"source_range"`
}

type sqliteNativeColumn struct {
	DeclaredType string                 `json:"declared_type"`
	Name         string                 `json:"name"`
	NameRange    byteRange              `json:"name_range"`
	Reference    *sqliteNativeReference `json:"reference"`
	SourceRange  byteRange              `json:"source_range"`
}

type sqliteNativeReference struct {
	Column      string    `json:"column"`
	ColumnRange byteRange `json:"column_range"`
	Resolution  string    `json:"resolution"`
	SourceRange byteRange `json:"source_range"`
	Table       string    `json:"table"`
	TableRange  byteRange `json:"table_range"`
}

type sqliteNativeIndex struct {
	Columns     []sqliteNativeIndexColumn `json:"columns"`
	Name        string                    `json:"name"`
	NameRange   byteRange                 `json:"name_range"`
	Resolution  string                    `json:"resolution"`
	SourceRange byteRange                 `json:"source_range"`
	Table       string                    `json:"table"`
	TableRange  byteRange                 `json:"table_range"`
	Unique      bool                      `json:"unique"`
}

type sqliteNativeIndexColumn struct {
	Direction string    `json:"direction"`
	Name      string    `json:"name"`
	NameRange byteRange `json:"name_range"`
}

type sqliteNativePragma struct {
	NameRange   byteRange `json:"name_range"`
	SourceRange byteRange `json:"source_range"`
	Value       int64     `json:"value"`
	ValueRange  byteRange `json:"value_range"`
}

func rebuildMigration(production []byte, input MigrationInput, capture *sourceevidence.Capture) (sqliteNativeReport, string, error) {
	if len(input.Source) == 0 || len(input.Source) > maxMigrationSourceBytes ||
		len(input.Path) == 0 || len(input.Path) > maxMigrationPathBytes {
		return sqliteNativeReport{}, "", fmt.Errorf("selected migration exceeds its lexical source or path bounds")
	}
	witness, ok := capture.Witness(input.Path)
	if !ok || witness.Bytes != int64(len(input.Source)) || witness.ContentSHA256 != rawDigest(input.Source) {
		return sqliteNativeReport{}, "", fmt.Errorf("selected migration lacks its exact regular capture witness")
	}
	projection, err := sqlitemigrationlexical.Project(production, input.Source, input.Path, input.Constant)
	if err != nil {
		return sqliteNativeReport{}, "", fmt.Errorf("selected SQLite lexical declaration: %w", err)
	}
	raw := projection.JSON()
	var native sqliteNativeReport
	if len(raw) == 0 || len(raw) > maxWireBytes || json.Unmarshal(raw, &native) != nil ||
		!exactMigrationBinding(native, input, witness, capture.Anchor()) {
		return sqliteNativeReport{}, "", fmt.Errorf("native SQLite declaration differs from the bound migration or capture")
	}
	if err := verifyMigrationWire(native, raw); err != nil {
		return sqliteNativeReport{}, "", err
	}
	return native, rawDigest(raw), nil
}

func exactMigrationBinding(native sqliteNativeReport, input MigrationInput, witness sourceevidence.RegularWitness, anchor sourceevidence.Anchor) bool {
	return native.APIVersion == sqliteNativeAPI && native.Canonicalization == "forgeos.canonical-json/v1" && !native.Atomic &&
		native.CurrentSchemaStatus == "unknown" && native.DataMigrationStatus == "partial" && native.FreshnessStatus == "unknown" &&
		native.MigrationExecutionStatus == "not_observed" && native.OtherSurfacesStatus == "not_observed" && native.SystemCompleteness == "unknown" &&
		native.ProjectID == anchor.ProjectID && native.RunID == anchor.RunID && native.Source.EnvelopeSHA256 == anchor.EnvelopeSHA256 &&
		native.Source.ManifestSHA256 == anchor.ManifestSHA256 && native.Source.SnapshotSHA256 == anchor.SnapshotSHA256 &&
		native.Source.proof() == proofForWitness(witness) && native.Source.Path == input.Path && native.Constant == input.Constant &&
		migrationContains(byteRange{EndByte: len(input.Source)}, native.SQLLiteralRange) && native.Declarations.StatementCount > 0 &&
		native.Declarations.Tables != nil && native.Declarations.Indexes != nil && native.Declarations.Gaps != nil && native.Declarations.Pragmas != nil
}

func verifyMigrationWire(native sqliteNativeReport, raw []byte) error {
	canonical, err := encodeCanonical(native)
	if err != nil || !bytes.Equal(canonical, raw) {
		return fmt.Errorf("native SQLite declaration is not its exact canonical wire")
	}
	want := native.DeclarationsSHA256
	native.DeclarationsSHA256 = ""
	preimage, err := encodeCanonical(native)
	if err != nil || !validDigest(want) || domainDigest(sqliteNativeDomain, preimage) != want {
		return fmt.Errorf("native SQLite declaration lacks its exact domain seal")
	}
	return nil
}
