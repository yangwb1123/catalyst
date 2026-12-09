package adrdeclarationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/adrv2"
)

const (
	wireAPI        = "forgeos.governance.source-bound-adr-declaration/v1"
	wireDomain     = "forgeos.governance.source-bound-adr-declaration.v1\x00"
	maxReportBytes = 512 << 10
)

type report struct {
	ADRCoverage               string         `json:"adr_coverage"`
	APIVersion                string         `json:"api_version"`
	Atomic                    bool           `json:"atomic"`
	AuthorityAttested         bool           `json:"authority_attested"`
	Canonicalization          string         `json:"canonicalization"`
	Declaration               declaration    `json:"declaration"`
	DeclarationSHA256         string         `json:"declaration_sha256"`
	FreshnessStatus           string         `json:"freshness_status"`
	ProjectID                 string         `json:"project_id"`
	ReferenceResolutionStatus string         `json:"reference_resolution_status"`
	RunID                     string         `json:"run_id"`
	Source                    sourceEvidence `json:"source"`
	SystemKnowledgeStatus     string         `json:"system_knowledge_status"`
}

type declaration struct {
	ADRID        string     `json:"adr_id"`
	BodySHA256   string     `json:"body_sha256"`
	DocumentName string     `json:"document_name"`
	References   references `json:"references"`
	SelfSHA256   string     `json:"self_sha256"`
	Status       string     `json:"status"`
}

type references struct {
	AffectedNodeIDs        []string `json:"affected_node_ids"`
	ApproverRefs           []string `json:"approver_refs"`
	AssumptionClaimIDs     []string `json:"assumption_claim_ids"`
	ContextClaimIDs        []string `json:"context_claim_ids"`
	DecisionDriverClaimIDs []string `json:"decision_driver_claim_ids"`
	EvidenceRecordIDs      []string `json:"evidence_record_ids"`
	ImplementationRefs     []string `json:"implementation_refs"`
	OwnerRefs              []string `json:"owner_refs"`
	ScopeRefs              []string `json:"scope_refs"`
	Supersedes             []string `json:"supersedes"`
}

func authored(value adrv2.Frontmatter) declaration {
	return declaration{
		ADRID: value.ADRID, BodySHA256: value.BodySHA256, DocumentName: value.DocumentName,
		SelfSHA256: value.SelfSHA256, Status: value.Status,
		References: references{
			AffectedNodeIDs: value.AffectedNodeIDs, ApproverRefs: value.ApproverRefs,
			AssumptionClaimIDs: value.AssumptionClaimIDs, ContextClaimIDs: value.ContextClaimIDs,
			DecisionDriverClaimIDs: value.DecisionDriverClaimIDs, EvidenceRecordIDs: value.EvidenceRecordIDs,
			ImplementationRefs: value.ImplementationRefs, OwnerRefs: value.OwnerRefs,
			ScopeRefs: value.ScopeRefs, Supersedes: value.Supersedes,
		},
	}
}

func seal(value report) ([]byte, error) {
	value.DeclarationSHA256 = ""
	preimage, err := encode(value)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(wireDomain))
	_, _ = digest.Write(preimage)
	value.DeclarationSHA256 = hex.EncodeToString(digest.Sum(nil))
	return encode(value)
}

func encode(value report) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode ADR declaration: %w", err)
	}
	if buffer.Len() > maxReportBytes+1 {
		return nil, fmt.Errorf("encoded ADR declaration exceeds byte bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
