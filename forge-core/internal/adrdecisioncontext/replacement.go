package adrdecisioncontext

import (
	"fmt"
	"slices"

	"forgeos/forge-core/internal/adrv2"
)

type replacementEvidence struct {
	ADRID        string `json:"adr_id"`
	DocumentName string `json:"document_name"`
	SelfSHA256   string `json:"self_sha256"`
	Status       string `json:"status"`
	Supersedes   string `json:"supersedes"`
}

func validateReplacementBounds(candidate *ProposedReplacement) error {
	if len(candidate.DocumentName) > 255 || len(candidate.Document) == 0 || len(candidate.Document) > adrv2.MaxDocumentBytes {
		return fmt.Errorf("database decision replacement is outside Proposed ADR bounds")
	}
	return nil
}

func checkReplacement(proposed *ProposedReplacement, previousID, scope, selectedOption string, drivers driverResolution) (*replacementEvidence, error) {
	if proposed == nil {
		return nil, nil
	}
	if drivers.Recommendation != requireSuperseding {
		return nil, fmt.Errorf("superseding proposal requires complete declared driver reference changes")
	}
	document, err := adrv2.ValidateDocument(proposed.DocumentName, proposed.Document)
	if err != nil {
		return nil, fmt.Errorf("database decision replacement must be a strict Proposed ADR: %w", err)
	}
	meta := document.Frontmatter
	option, err := selectedDatabaseOption(meta.ScopeRefs, meta.Alternatives)
	if err != nil || option != selectedOption || !exclusiveDatabaseScope(meta.ScopeRefs, scope) ||
		meta.ADRID == previousID || !slices.Equal(meta.Supersedes, []string{previousID}) ||
		!slices.Equal(meta.DecisionDriverClaimIDs, drivers.CurrentIDs) {
		return nil, fmt.Errorf("Proposed ADR does not exactly name the accepted target, scope, proposed option and declared drivers")
	}
	return &replacementEvidence{ADRID: meta.ADRID, DocumentName: meta.DocumentName,
		SelfSHA256: meta.SelfSHA256, Status: "linked_proposed_only", Supersedes: previousID}, nil
}
