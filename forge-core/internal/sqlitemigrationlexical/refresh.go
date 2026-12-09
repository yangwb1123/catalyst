package sqlitemigrationlexical

import (
	"bytes"
	"fmt"
)

// lexicalFacts owns the validated source bytes and parsed declarations. It is
// immutable after construction and is not recoverable from an artifact wire.
type lexicalFacts struct {
	raw          []byte
	path         string
	constant     string
	selected     declarationRange
	declarations declarationSet
}

// Refresh verifies a new exact ADR-0070 binding before deciding whether to
// reuse the previous lexical facts. Reuse skips parsing only when the path,
// Rust selector, and source bytes match exactly. The output always rebinds and
// reseals against the supplied capture, and reuse is not a freshness claim.
func Refresh(previous *Projection, production, raw []byte, path, constant string) (*Projection, bool, error) {
	if !validCarrierName(constant) {
		return nil, false, fmt.Errorf("selected Rust const is not a supported bounded identifier")
	}
	source, err := bindFile(production, raw, path)
	if err != nil {
		return nil, false, err
	}
	facts := previous.reusableFacts(source, constant)
	reused := facts != nil
	if !reused {
		facts, err = extractLexicalFacts(source, constant)
		if err != nil {
			return nil, false, err
		}
	}
	wire, err := sealProjection(facts.project(source))
	if err != nil {
		return nil, false, err
	}
	return &Projection{wire: wire, facts: facts}, reused, nil
}

func (p *Projection) reusableFacts(source boundFile, constant string) *lexicalFacts {
	if p == nil || p.facts == nil {
		return nil
	}
	facts := p.facts
	if facts.path == source.proof.Path && facts.constant == constant && bytes.Equal(facts.raw, source.raw) {
		return facts
	}
	return nil
}

func extractLexicalFacts(source boundFile, constant string) (*lexicalFacts, error) {
	selected, err := selectLiteral(source.raw, constant)
	if err != nil {
		return nil, err
	}
	tokens, err := tokenizeSQL(source.raw, selected)
	if err != nil {
		return nil, err
	}
	declarations, err := parseDeclarations(tokens)
	if err != nil {
		return nil, err
	}
	return &lexicalFacts{
		raw: source.raw, path: source.proof.Path, constant: constant,
		selected: toDeclarationRange(selected), declarations: declarations,
	}, nil
}

func (facts *lexicalFacts) project(source boundFile) projectionWire {
	return projectionWire{
		APIVersion: projectionAPI, Canonicalization: canonicalization, Constant: facts.constant,
		CurrentSchemaStatus: "unknown", DataMigrationStatus: "partial", FreshnessStatus: "unknown",
		MigrationExecutionStatus: "not_observed", OtherSurfacesStatus: "not_observed",
		SystemCompleteness: "unknown", ProjectID: source.projectID, RunID: source.runID,
		Source: source.proof, Declarations: facts.declarations, SQLLiteralRange: facts.selected,
	}
}
