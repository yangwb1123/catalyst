// Package adrdeclarationlexical projects authored Proposed ADR v2 declarations
// from exact captured source bytes. It does not resolve references or approve
// decisions, and the bounded capture does not establish currentness.
package adrdeclarationlexical

import (
	"bytes"
	"fmt"
)

// Request names one exact regular entry in a compact ADR-0070 production and
// supplies its complete original Markdown bytes. Path is a logical selector,
// not an instruction to read a file. Inputs must not be concurrently mutated.
type Request struct {
	ProjectProduction []byte
	ADRSource         []byte
	Path              string
}

// Project seals one bounded declaration from the exact inputs. It does not
// read a path, modify the input, or infer evidence from an absent reference.
func Project(request Request) ([]byte, error) {
	document, err := bindDocument(request)
	if err != nil {
		return nil, err
	}
	return seal(report{
		ADRCoverage: "partial", APIVersion: wireAPI,
		Canonicalization: "forgeos.canonical-json/v1", Declaration: authored(document.frontmatter),
		FreshnessStatus: "unknown", ProjectID: document.projectID,
		ReferenceResolutionStatus: "not_performed", RunID: document.runID,
		Source: document.source, SystemKnowledgeStatus: "unknown",
	})
}

// Replay reconstructs a declaration from its original inputs and compares
// exact canonical output bytes. Expected data does not steer reconstruction.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("expected ADR declaration is outside replay byte bounds")
	}
	actual, err := Project(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("ADR declaration does not match exact source reconstruction")
	}
	return nil
}
