package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	queryFilterAPI    = "forgeos.governance.source-bound-sqlite-query-filter/v1"
	queryFilterDomain = "forgeos.governance.source-bound-sqlite-query-filter.v1\x00"
)

type queryFilterReport struct {
	APIVersion               string                `json:"api_version"`
	Atomic                   bool                  `json:"atomic"`
	Authorization            string                `json:"authorization"`
	Canonicalization         string                `json:"canonicalization"`
	Constant                 string                `json:"constant"`
	CurrentSchemaStatus      string                `json:"current_schema_status"`
	DefaultQueryCoverage     string                `json:"default_query_coverage"`
	FreshnessStatus          string                `json:"freshness_status"`
	MigrationExecutionStatus string                `json:"migration_execution_status"`
	ProjectID                string                `json:"project_id"`
	Queries                  []queryFilterEvidence `json:"queries"`
	QueryExecutionStatus     string                `json:"query_execution_status"`
	ReportSHA256             string                `json:"report_sha256"`
	RequiresInvestigation    bool                  `json:"requires_investigation"`
	RunID                    string                `json:"run_id"`
	SelectedStrategy         *string               `json:"selected_strategy"`
	Source                   sourceProof           `json:"source"`
	SQLLiteralRange          declarationRange      `json:"sql_literal_range"`
	Status                   string                `json:"status"`
	Table                    string                `json:"table"`
	TableDeclaration         *queryFilterTable     `json:"table_declaration"`
	UnknownReasonCodes       []string              `json:"unknown_reason_codes"`
}

type queryFilterTable struct {
	NameRange   declarationRange `json:"name_range"`
	SourceRange declarationRange `json:"source_range"`
}

type queryFilterEvidence struct {
	Predicate       queryFilterPredicate `json:"predicate"`
	ProjectedColumn queryFilterColumn    `json:"projected_column"`
	SourceRange     declarationRange     `json:"source_range"`
	TableRange      declarationRange     `json:"table_range"`
}

type queryFilterPredicate struct {
	Column      queryFilterColumn `json:"column"`
	Operator    string            `json:"operator"`
	SourceRange declarationRange  `json:"source_range"`
}

type queryFilterColumn struct {
	DeclarationNameRange   declarationRange `json:"declaration_name_range"`
	DeclarationSourceRange declarationRange `json:"declaration_source_range"`
	Name                   string           `json:"name"`
	QueryNameRange         declarationRange `json:"query_name_range"`
}

func newQueryFilterReport(source boundFile, selected span, constant, table string) queryFilterReport {
	return queryFilterReport{
		APIVersion: queryFilterAPI, Authorization: "none", Canonicalization: canonicalization, Constant: constant,
		CurrentSchemaStatus: "unknown", DefaultQueryCoverage: "unknown", FreshnessStatus: "unknown",
		MigrationExecutionStatus: "not_observed", ProjectID: source.projectID, Queries: []queryFilterEvidence{},
		QueryExecutionStatus: "not_observed", RequiresInvestigation: true, RunID: source.runID, Source: source.proof,
		SQLLiteralRange: toDeclarationRange(selected), Status: "unknown", Table: table,
		UnknownReasonCodes: []string{"default_query_coverage_not_established", "query_execution_not_observed"},
	}
}

func sealQueryFilter(report queryFilterReport) ([]byte, error) {
	report.ReportSHA256 = ""
	preimage, err := encodeQueryFilter(report)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, _ = h.Write([]byte(queryFilterDomain))
	_, _ = h.Write(preimage)
	report.ReportSHA256 = hex.EncodeToString(h.Sum(nil))
	return encodeQueryFilter(report)
}

func encodeQueryFilter(report queryFilterReport) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(report); err != nil {
		return nil, err
	}
	if buffer.Len() > maxProjectionSize+1 {
		return nil, fmt.Errorf("query filter report exceeds its wire bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
