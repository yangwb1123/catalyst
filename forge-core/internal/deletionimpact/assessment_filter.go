package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/sourceevidence"
	"forgeos/forge-core/internal/sqlitemigrationlexical"
)

const (
	assessmentFilterAPI    = "forgeos.governance.source-bound-sqlite-query-filter/v1"
	assessmentFilterDomain = "forgeos.governance.source-bound-sqlite-query-filter.v1\x00"
)

// A private mirror lets the assessment check the owning producer's closed
// canonical wire without accepting a prebuilt or caller-supplied report.
type assessmentNativeFilter struct {
	APIVersion               string                  `json:"api_version"`
	Atomic                   bool                    `json:"atomic"`
	Authorization            string                  `json:"authorization"`
	Canonicalization         string                  `json:"canonicalization"`
	Constant                 string                  `json:"constant"`
	CurrentSchemaStatus      string                  `json:"current_schema_status"`
	DefaultQueryCoverage     string                  `json:"default_query_coverage"`
	FreshnessStatus          string                  `json:"freshness_status"`
	MigrationExecutionStatus string                  `json:"migration_execution_status"`
	ProjectID                string                  `json:"project_id"`
	Queries                  []assessmentFilterQuery `json:"queries"`
	QueryExecutionStatus     string                  `json:"query_execution_status"`
	ReportSHA256             string                  `json:"report_sha256"`
	RequiresInvestigation    bool                    `json:"requires_investigation"`
	RunID                    string                  `json:"run_id"`
	SelectedStrategy         *string                 `json:"selected_strategy"`
	Source                   assessmentFilterSource  `json:"source"`
	SQLLiteralRange          byteRange               `json:"sql_literal_range"`
	Status                   string                  `json:"status"`
	Table                    string                  `json:"table"`
	TableDeclaration         *assessmentFilterTable  `json:"table_declaration"`
	UnknownReasonCodes       []string                `json:"unknown_reason_codes"`
}

type assessmentFilterSource struct {
	Bytes          int64  `json:"bytes"`
	ContentSHA256  string `json:"content_sha256"`
	EntrySHA256    string `json:"entry_sha256"`
	EnvelopeSHA256 string `json:"envelope_sha256"`
	ManifestSHA256 string `json:"manifest_sha256"`
	Path           string `json:"path"`
	PathSHA256     string `json:"path_sha256"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
}

type assessmentFilterTable struct {
	NameRange   byteRange `json:"name_range"`
	SourceRange byteRange `json:"source_range"`
}

type assessmentFilterQuery struct {
	Predicate       assessmentFilterPredicate `json:"predicate"`
	ProjectedColumn assessmentFilterColumn    `json:"projected_column"`
	SourceRange     byteRange                 `json:"source_range"`
	TableRange      byteRange                 `json:"table_range"`
}

type assessmentFilterPredicate struct {
	Column      assessmentFilterColumn `json:"column"`
	Operator    string                 `json:"operator"`
	SourceRange byteRange              `json:"source_range"`
}

type assessmentFilterColumn struct {
	DeclarationNameRange   byteRange `json:"declaration_name_range"`
	DeclarationSourceRange byteRange `json:"declaration_source_range"`
	Name                   string    `json:"name"`
	QueryNameRange         byteRange `json:"query_name_range"`
}

// The sidecar corroborates source-local declarations independently of any
// HTTP association. It does not establish default coverage or any read usage.
func assessmentFilter(req Request, anchor sourceevidence.Anchor, data dataEvidence) (json.RawMessage, error) {
	migration := data.migration
	if migration == nil || migration.Status != "declared_table_observed" {
		return nil, nil
	}
	if !assessmentFilterSelectionMatches(req, data.asset, migration) {
		return nil, fmt.Errorf("query-filter assessment lacks the exact observed asset and migration selection")
	}
	input := sqlitemigrationlexical.SQLiteDeltaInput{
		ProjectProduction: req.Index.ProjectProduction, RustSource: req.Index.SQLiteSource,
	}
	raw, err := sqlitemigrationlexical.BuildQueryFilter(input, req.Index.SQLitePath, req.Index.SQLiteConstant, migration.Table.Name)
	if err != nil {
		return nil, fmt.Errorf("build native SQLite query filter: %w", err)
	}
	filter, err := decodeAssessmentFilter(raw)
	if err != nil {
		return nil, err
	}
	if err := filter.checkEvidence(anchor, *migration, input.RustSource); err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func assessmentFilterSelectionMatches(req Request, asset *nativeDataAsset, migration *nativeDataMigration) bool {
	index, document, table := req.Index, req.Asset, migration.Table
	return asset != nil && asset.AssetID != "" && document != nil && table != nil &&
		asset.Migration == (nativeDataSelection{Constant: index.SQLiteConstant, Path: index.SQLitePath, Table: table.Name}) &&
		asset.Source.Path == document.Path && asset.Source.Bytes == int64(len(document.Source)) &&
		asset.Source.ContentSHA256 == rawDigest(document.Source) && migration.Constant == index.SQLiteConstant &&
		migration.Source.Path == index.SQLitePath && migration.Source.Bytes == int64(len(index.SQLiteSource)) &&
		migration.Source.ContentSHA256 == rawDigest(index.SQLiteSource) && matchesDataTable(*table, index.SQLiteSource)
}

func decodeAssessmentFilter(raw []byte) (assessmentNativeFilter, error) {
	var filter assessmentNativeFilter
	if len(raw) == 0 || len(raw) > maxWireBytes || json.Unmarshal(raw, &filter) != nil {
		return assessmentNativeFilter{}, fmt.Errorf("native SQLite query filter is outside its wire profile")
	}
	canonical, err := encodeCanonical(filter)
	if err != nil || !bytes.Equal(canonical, raw) {
		return assessmentNativeFilter{}, fmt.Errorf("native SQLite query filter is not closed canonical JSON")
	}
	seal := filter.ReportSHA256
	filter.ReportSHA256 = ""
	preimage, err := encodeCanonical(filter)
	if err != nil || !validDigest(seal) || seal != domainDigest(assessmentFilterDomain, preimage) {
		return assessmentNativeFilter{}, fmt.Errorf("native SQLite query filter seal does not match")
	}
	filter.ReportSHA256 = seal
	if filter.APIVersion != assessmentFilterAPI || filter.Canonicalization != "forgeos.canonical-json/v1" ||
		filter.Atomic || filter.Authorization != "none" || filter.CurrentSchemaStatus != "unknown" ||
		filter.DefaultQueryCoverage != "unknown" || filter.FreshnessStatus != "unknown" ||
		filter.MigrationExecutionStatus != "not_observed" || filter.QueryExecutionStatus != "not_observed" ||
		!filter.RequiresInvestigation || filter.SelectedStrategy != nil || !filter.validDiscriminants() {
		return assessmentNativeFilter{}, fmt.Errorf("native SQLite query filter differs in nonauthority scope or observed-table status")
	}
	return filter, nil
}

func (f assessmentNativeFilter) validDiscriminants() bool {
	if f.TableDeclaration == nil || f.Queries == nil || len(f.Queries) > 256 {
		return false
	}
	reasons := []string{"default_query_coverage_not_established", "query_execution_not_observed"}
	if len(f.Queries) == 0 {
		return f.Status == "unknown" && slices.Equal(f.UnknownReasonCodes, append(reasons, "selected_query_filter_not_observed"))
	}
	return f.Status == "selected_sql_null_filter_declared" && slices.Equal(f.UnknownReasonCodes, reasons)
}

func (f assessmentNativeFilter) checkEvidence(anchor sourceevidence.Anchor, migration nativeDataMigration, raw []byte) error {
	source, table := migration.Source, migration.Table
	expectedSource := assessmentFilterSource{
		Bytes: source.Bytes, ContentSHA256: source.ContentSHA256, EntrySHA256: source.EntrySHA256,
		EnvelopeSHA256: anchor.EnvelopeSHA256, ManifestSHA256: anchor.ManifestSHA256,
		Path: source.Path, PathSHA256: source.PathSHA256, SnapshotSHA256: anchor.SnapshotSHA256,
	}
	if f.ProjectID != anchor.ProjectID || f.RunID != anchor.RunID || f.Source != expectedSource ||
		f.Constant != migration.Constant || table == nil || f.Table != table.Name || f.TableDeclaration == nil ||
		*f.TableDeclaration != (assessmentFilterTable{NameRange: table.NameRange, SourceRange: table.SourceRange}) ||
		!filterContainsRange(byteRange{EndByte: len(raw)}, f.SQLLiteralRange) || !filterContainsRange(f.SQLLiteralRange, table.SourceRange) {
		return fmt.Errorf("native SQLite query filter does not match the exact captured migration and table declaration")
	}
	columns := make(map[string]nativeDataColumn, len(migration.Columns))
	for _, column := range migration.Columns {
		columns[column.Name] = column
	}
	previousEnd := f.SQLLiteralRange.StartByte
	for _, query := range f.Queries {
		if query.SourceRange.StartByte < previousEnd || !filterContainsRange(f.SQLLiteralRange, query.SourceRange) ||
			!query.matches(f.Table, raw, columns) {
			return fmt.Errorf("native SQLite query filter lacks exact in-literal query and column ranges")
		}
		previousEnd = query.SourceRange.EndByte
	}
	return nil
}

func (q assessmentFilterQuery) matches(table string, raw []byte, columns map[string]nativeDataColumn) bool {
	p := q.Predicate
	return p.Operator == "is_null" && filterContainsRange(q.SourceRange, q.TableRange) &&
		string(raw[q.TableRange.StartByte:q.TableRange.EndByte]) == table &&
		filterContainsRange(q.SourceRange, p.SourceRange) && p.SourceRange.EndByte == q.SourceRange.EndByte &&
		q.ProjectedColumn.QueryNameRange.EndByte <= q.TableRange.StartByte && q.TableRange.EndByte <= p.SourceRange.StartByte &&
		q.ProjectedColumn.matches(raw, q.SourceRange, columns) && p.Column.matches(raw, p.SourceRange, columns)
}

func (c assessmentFilterColumn) matches(raw []byte, in byteRange, columns map[string]nativeDataColumn) bool {
	declared, ok := columns[c.Name]
	return ok && c.DeclarationNameRange == declared.NameRange && c.DeclarationSourceRange == declared.SourceRange &&
		filterContainsRange(in, c.QueryNameRange) && string(raw[c.QueryNameRange.StartByte:c.QueryNameRange.EndByte]) == c.Name
}

func filterContainsRange(outer, inner byteRange) bool {
	return outer.StartByte <= inner.StartByte && inner.StartByte < inner.EndByte && inner.EndByte <= outer.EndByte
}
