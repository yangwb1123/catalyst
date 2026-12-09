package deletionimpact

import (
	"bytes"
	"fmt"
	"regexp"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	knowledgeAPI          = "forgeos.governance.source-bound-employee-knowledge-assessment/v1"
	knowledgeDomain       = "forgeos.governance.source-bound-employee-knowledge-assessment.v1\x00"
	maxKnowledgeWireBytes = 64 << 10
	maxAssumptionBytes    = 64 << 10
)

var knowledgeTableIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

// KnowledgeRequest explicitly selects the source assessment and one exact
// canonical Governance v1 open LDAP assumption. The assumption is caller
// supplied, not extracted from source or issued by BuildKnowledgeAssessment.
// ProposedTable, when present, is a proposed literal spelling, not a selector.
// Inputs must remain unchanged during Build or Replay.
type KnowledgeRequest struct {
	Source         Request
	AssumptionJSON []byte
	ProposedTable  *string
	TaskID         string
}

type knowledgeAssessment struct {
	APIVersion            string                    `json:"api_version"`
	Assumption            knowledgeAssumption       `json:"assumption"`
	Atomic                bool                      `json:"atomic"`
	Authorization         string                    `json:"authorization"`
	Canonicalization      string                    `json:"canonicalization"`
	Capture               sourceevidence.Anchor     `json:"capture"`
	CurrentSchemaStatus   string                    `json:"current_schema_status"`
	FreshnessStatus       string                    `json:"freshness_status"`
	ReportSHA256          string                    `json:"report_sha256"`
	RequiresInvestigation bool                      `json:"requires_investigation"`
	SelectedTable         *knowledgeTable           `json:"selected_table"`
	SystemKnowledgeStatus string                    `json:"system_knowledge_status"`
	TableComparison       *knowledgeTableComparison `json:"table_comparison"`
	TableStatus           string                    `json:"table_status"`
}

type knowledgeTable struct {
	AssetID     string      `json:"asset_id"`
	Constant    string      `json:"constant"`
	Name        string      `json:"name"`
	NameRange   byteRange   `json:"name_range"`
	Source      sourceProof `json:"source"`
	SourceRange byteRange   `json:"source_range"`
}

type knowledgeTableComparison struct {
	ProposedName string `json:"proposed_name"`
	Status       string `json:"status"`
}

// BuildKnowledgeAssessment distinguishes one observed SQLite declaration
// from one caller-supplied, unsupported LDAP assumption. It does not observe
// LDAP, confirm a fact, infer absence anywhere, evaluate a runtime hard gate,
// authenticate provenance, or execute or persist anything.
func BuildKnowledgeAssessment(req KnowledgeRequest) ([]byte, error) {
	if len(req.AssumptionJSON) == 0 || len(req.AssumptionJSON) > maxAssumptionBytes {
		return nil, fmt.Errorf("employee knowledge assumption is outside byte bounds")
	}
	if req.ProposedTable != nil && !knowledgeTableIdentifier.MatchString(*req.ProposedTable) {
		return nil, fmt.Errorf("employee knowledge proposed table must be one bounded literal identifier")
	}
	impact, data, err := reconstructDeletionImpact(req.Source)
	if err != nil {
		return nil, fmt.Errorf("employee knowledge source: %w", err)
	}
	assumption, err := projectKnowledgeAssumption(req, impact.Capture)
	if err != nil {
		return nil, err
	}
	table, tableStatus := selectedKnowledgeTable(data)
	value := knowledgeAssessment{
		APIVersion: knowledgeAPI, Assumption: assumption, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1",
		Capture: impact.Capture, CurrentSchemaStatus: "unknown", FreshnessStatus: "unknown", RequiresInvestigation: true,
		SelectedTable: table, SystemKnowledgeStatus: "unknown", TableComparison: compareKnowledgeTable(req.ProposedTable, table),
		TableStatus: tableStatus,
	}
	return sealKnowledge(value)
}

// ReplayKnowledgeAssessment reconstructs from the original inputs. The
// expectation is only a byte comparison target, never a source or selector.
func ReplayKnowledgeAssessment(expected []byte, req KnowledgeRequest) error {
	if len(expected) == 0 || len(expected) > maxKnowledgeWireBytes {
		return fmt.Errorf("expected employee knowledge assessment is outside byte bounds")
	}
	actual, err := BuildKnowledgeAssessment(req)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("employee knowledge assessment is not the exact input reconstruction")
	}
	return nil
}

func selectedKnowledgeTable(data dataEvidence) (*knowledgeTable, string) {
	m := data.migration
	if m.Status != "declared_table_observed" {
		return nil, m.Status
	}
	// The owning data reconstruction has already checked that the documented
	// asset, source witness and exact table name/ranges agree.
	return &knowledgeTable{
		AssetID: data.asset.AssetID, Constant: m.Constant, Name: m.Table.Name, NameRange: m.Table.NameRange,
		Source: m.Source, SourceRange: m.Table.SourceRange,
	}, m.Status
}

func compareKnowledgeTable(proposal *string, selected *knowledgeTable) *knowledgeTableComparison {
	if proposal == nil {
		return nil
	}
	result := &knowledgeTableComparison{ProposedName: *proposal, Status: "selected_declaration_not_observed"}
	if selected != nil {
		result.Status = "differs_from_selected_declaration_spelling"
		if *proposal == selected.Name {
			result.Status = "matches_selected_declaration_spelling"
		}
	}
	return result
}

func sealKnowledge(value knowledgeAssessment) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonicalWithin(value, maxKnowledgeWireBytes)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(knowledgeDomain, preimage)
	return encodeCanonicalWithin(value, maxKnowledgeWireBytes)
}
