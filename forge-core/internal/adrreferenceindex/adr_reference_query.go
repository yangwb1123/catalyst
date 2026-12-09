package adrreferenceindex

import (
	"cmp"
	"fmt"
	"slices"
)

const maxADRReferenceTokenBytes = 4096

// ADRReferenceMatch is a literal reverse lookup in one caller-supplied
// capture. Its receipts identify documents that authored a reference, not
// the reference's target, current ownership, or implementation state.
type ADRReferenceMatch struct {
	Declarations              []ADRReferenceDeclaration `json:"declarations"`
	Family                    string                    `json:"family"`
	FreshnessStatus           string                    `json:"freshness_status"`
	ProjectID                 string                    `json:"project_id"`
	ReferenceResolutionStatus string                    `json:"reference_resolution_status"`
	RunID                     string                    `json:"run_id"`
	SourceEnvelopeSHA256      string                    `json:"source_envelope_sha256"`
	Status                    string                    `json:"status"`
	SystemKnowledgeStatus     string                    `json:"system_knowledge_status"`
	Token                     string                    `json:"token"`
}

// Lookup matches an exact reference family and token without normalizing
// either. A miss is relative to the explicitly selected documents only.
func (p *ADRReferenceIndex) Lookup(family, token string) (ADRReferenceMatch, error) {
	if p == nil || len(p.wire) == 0 {
		return ADRReferenceMatch{}, fmt.Errorf("ADR reference lookup requires a built index")
	}
	if !isADRReferenceFamily(family) || !validADRLookupToken(token) {
		return ADRReferenceMatch{}, fmt.Errorf("ADR reference lookup requires a known family and bounded literal token")
	}
	matches, err := p.matchADRReferenceDocuments(family, token)
	if err != nil {
		return ADRReferenceMatch{}, err
	}
	status := "no_match_in_selected_documents"
	if len(matches) != 0 {
		status = "matched_declarations"
	}
	return ADRReferenceMatch{
		Declarations: matches, Family: family, FreshnessStatus: "unknown",
		ProjectID: p.view.ProjectID, ReferenceResolutionStatus: "not_performed",
		RunID: p.view.RunID, SourceEnvelopeSHA256: p.view.SourceEnvelopeSHA256,
		Status: status, SystemKnowledgeStatus: "unknown", Token: token,
	}, nil
}

func (p *ADRReferenceIndex) matchADRReferenceDocuments(family, token string) ([]ADRReferenceDeclaration, error) {
	index, found := slices.BinarySearchFunc(p.view.ReferenceRows, token, func(row adrReferenceRow, target string) int {
		return cmp.Or(cmp.Compare(row.Family, family), cmp.Compare(row.Token, target))
	})
	if !found {
		return []ADRReferenceDeclaration{}, nil
	}
	paths := p.view.ReferenceRows[index].Paths
	matches := make([]ADRReferenceDeclaration, 0, len(paths))
	for _, path := range paths {
		index, found := slices.BinarySearchFunc(p.view.Documents, path, func(doc ADRReferenceDeclaration, target string) int {
			return cmp.Compare(doc.Path, target)
		})
		if !found {
			return nil, fmt.Errorf("ADR reference index row has no corresponding document receipt")
		}
		matches = append(matches, p.view.Documents[index])
	}
	return matches, nil
}

func isADRReferenceFamily(family string) bool {
	switch family {
	case "affected_node_ids", "approver_refs", "assumption_claim_ids", "context_claim_ids",
		"decision_driver_claim_ids", "evidence_record_ids", "implementation_refs", "owner_refs",
		"scope_refs", "supersedes":
		return true
	default:
		return false
	}
}

func validADRLookupToken(token string) bool {
	if len(token) == 0 || len(token) > maxADRReferenceTokenBytes {
		return false
	}
	// The union of all ADR-0067 reference alphabets. Matching does not
	// validate target identity or perform family-specific resolution.
	for _, b := range []byte(token) {
		switch {
		case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		case b == '.', b == '_', b == ':', b == '/', b == '#', b == '-':
		default:
			return false
		}
	}
	return true
}
