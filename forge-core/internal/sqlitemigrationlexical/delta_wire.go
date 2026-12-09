package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
)

const (
	sqliteDeltaAPI     = "forgeos.governance.source-bound-sqlite-declaration-delta/v1"
	sqliteDeltaDomain  = "forgeos.governance.source-bound-sqlite-declaration-delta.v1\x00"
	deltaCandidateOnly = "recognized_candidate_only"
	deltaBaselineOnly  = "recognized_baseline_only"
	deltaChanged       = "changed_in_recognized_selection"
)

type deltaByteWitness struct {
	ContentSHA256 string           `json:"content_sha256"`
	Range         declarationRange `json:"range"`
}

type deltaRow[T any] struct {
	Baseline      *T       `json:"baseline"`
	Candidate     *T       `json:"candidate"`
	ChangedFields []string `json:"changed_fields"`
	Name          string   `json:"name"`
	Parent        string   `json:"parent,omitempty"`
	Status        string   `json:"status"`
}

type sqliteDeltaWire struct {
	APIVersion               string                          `json:"api_version"`
	Atomic                   bool                            `json:"atomic"`
	Authority                string                          `json:"authority"`
	Baseline                 sqliteDeltaSideEvidence         `json:"baseline"`
	Candidate                sqliteDeltaSideEvidence         `json:"candidate"`
	Canonicalization         string                          `json:"canonicalization"`
	Columns                  []deltaRow[deltaColumnWitness]  `json:"columns"`
	ComparisonScope          string                          `json:"comparison_scope"`
	Constant                 string                          `json:"constant"`
	CurrentSchemaStatus      string                          `json:"current_schema_status"`
	DataLossStatus           string                          `json:"data_loss_status"`
	FreshnessStatus          string                          `json:"freshness_status"`
	G3Eligible               bool                            `json:"g3_eligible"`
	Indexes                  []deltaRow[deltaIndexWitness]   `json:"indexes"`
	LexicalDeltaStatus       string                          `json:"lexical_delta_status"`
	MigrationExecutionStatus string                          `json:"migration_execution_status"`
	ProjectID                string                          `json:"project_id"`
	ReportSHA256             string                          `json:"report_sha256"`
	RequiresInvestigation    bool                            `json:"requires_investigation"`
	ReversibilityStatus      string                          `json:"reversibility_status"`
	RollbackStatus           string                          `json:"rollback_status"`
	SelectedPath             string                          `json:"selected_path"`
	SourceAncestryStatus     string                          `json:"source_ancestry_status"`
	StatementOrderStatus     string                          `json:"statement_order_status"`
	SystemImpactStatus       string                          `json:"system_impact_status"`
	Tables                   []deltaRow[deltaTableWitness]   `json:"tables"`
	Unknown                  []string                        `json:"unknown_reason_codes"`
	UserVersions             []deltaRow[deltaVersionWitness] `json:"user_versions"`
}

func newSQLiteDeltaWire(path, constant string, before, after sqliteDeltaSideEvidence) sqliteDeltaWire {
	return sqliteDeltaWire{
		APIVersion: sqliteDeltaAPI, Authority: "none", Baseline: before, Candidate: after,
		Canonicalization: canonicalization, ComparisonScope: "selected_recognized_rust_sql_declarations_only",
		Columns: []deltaRow[deltaColumnWitness]{}, Constant: constant, CurrentSchemaStatus: "unknown",
		DataLossStatus: "unknown", FreshnessStatus: "unknown", Indexes: []deltaRow[deltaIndexWitness]{},
		LexicalDeltaStatus: "not_comparable", MigrationExecutionStatus: "not_observed", ProjectID: before.ProjectID,
		RequiresInvestigation: true, ReversibilityStatus: "unknown", RollbackStatus: "not_evaluated",
		SelectedPath: path, SourceAncestryStatus: "unknown", StatementOrderStatus: "not_comparable",
		SystemImpactStatus: "unknown", Tables: []deltaRow[deltaTableWitness]{},
		Unknown:      []string{"applied_schema_not_observed", "migration_reversibility_not_established"},
		UserVersions: []deltaRow[deltaVersionWitness]{},
	}
}

func makeDeltaByteWitness(raw []byte, selected declarationRange) (deltaByteWitness, error) {
	if selected.StartByte < 0 || selected.EndByte <= selected.StartByte || selected.EndByte > len(raw) {
		return deltaByteWitness{}, fmt.Errorf("SQLite declaration witness range outside exact Rust preimage")
	}
	return deltaByteWitness{ContentSHA256: sqliteDeltaRawSHA(raw[selected.StartByte:selected.EndByte]), Range: selected}, nil
}

func sqliteDeltaRawSHA(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func sealSQLiteDeltaWire(value sqliteDeltaWire) ([]byte, error) {
	slices.Sort(value.Unknown)
	value.Unknown = slices.Compact(value.Unknown)
	value.ReportSHA256 = ""
	preimage, err := encodeSQLiteDelta(value)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	_, _ = hash.Write([]byte(sqliteDeltaDomain))
	_, _ = hash.Write(preimage)
	value.ReportSHA256 = hex.EncodeToString(hash.Sum(nil))
	return encodeSQLiteDelta(value)
}

func encodeSQLiteDelta(value sqliteDeltaWire) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxProjectionSize+1 {
		return nil, fmt.Errorf("SQLite declaration delta wire exceeds bounds")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
