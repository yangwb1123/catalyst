// Package deletionimpact joins a captured HTTP declaration path and a
// captured SQLite table declaration only through an exact authored association.
// It does not run an API, query a database, or establish a deletion effect.
package deletionimpact

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/datalifecycleplan"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

// FileInput selects a literal capture path and its complete original bytes.
type FileInput struct {
	Path   string
	Source []byte
}

// Request supplies one exact index generation and optional same-capture
// authored evidence. A nil Association never asserts that a path is absent.
// Inputs must remain unchanged during Build or Replay.
type Request struct {
	Index              sourcealignedindex.ExtendedRequest
	Asset              *datalifecycleplan.DocumentInput
	Selector           sourcealignedindex.ContractOperation
	RouteBindingPath   string
	RouteBindingSource []byte
	Association        *FileInput
}

// Build independently rebuilds both sides of an explicitly selected DELETE
// path. It uses authored evidence only when both native scopes agree exactly.
func Build(req Request) ([]byte, error) {
	value, _, err := reconstructDeletionImpact(req)
	if err != nil {
		return nil, err
	}
	return sealReport(value)
}

func reconstructDeletionImpact(req Request) (report, dataEvidence, error) {
	if !validDeleteSelector(req.Selector) {
		return report{}, dataEvidence{}, fmt.Errorf("deletion impact requires a literal DELETE selector")
	}
	capture, err := sourceevidence.Decode(req.Index.ProjectProduction)
	if err != nil {
		return report{}, dataEvidence{}, fmt.Errorf("deletion impact source capture: %w", err)
	}
	decl, witness, err := bindAssociation(req, capture)
	if err != nil {
		return report{}, dataEvidence{}, err
	}
	index, err := sourcealignedindex.BuildExtended(req.Index)
	if err != nil {
		return report{}, dataEvidence{}, fmt.Errorf("deletion impact source index: %w", err)
	}
	http, err := projectHTTP(index, req, capture)
	if err != nil {
		return report{}, dataEvidence{}, err
	}
	data, err := projectData(req, capture)
	if err != nil {
		return report{}, dataEvidence{}, err
	}
	value := newReport(capture.Anchor(), witness, http.Identity, data.Identity)
	if err := attachDeclaredLink(&value, decl, http, data, capture); err != nil {
		return report{}, dataEvidence{}, err
	}
	return value, data, nil
}

func attachDeclaredLink(value *report, decl *associationDeclaration, http httpEvidence, data dataEvidence, capture *sourceevidence.Capture) error {
	if decl == nil {
		value.UnknownReasonCodes = append(value.UnknownReasonCodes, "explicit_delete_data_association_not_selected")
		return nil
	}
	prefix, err := matchHTTP(http, *decl, capture)
	if err != nil {
		return err
	}
	table, err := matchData(data, *decl)
	if err != nil {
		return err
	}
	if prefix == nil {
		value.UnknownReasonCodes = append(value.UnknownReasonCodes, "declared_http_target_not_observed")
	}
	if table == nil {
		value.UnknownReasonCodes = append(value.UnknownReasonCodes, "declared_data_target_not_observed")
	}
	if prefix != nil && table != nil {
		value.Link = &deleteLink{
			GoTarget: prefix.GoTarget, HTTPPrefix: prefix.Path, Relation: "declared_delete_data_use",
			Table: *table, TestReferences: prefix.TestReferences,
		}
		value.Status = "declared_cross_surface_path_observed"
	}
	return nil
}

// Replay rebuilds the complete projection from exact original inputs.
// Expected bytes are neither a locator nor a proof source.
func Replay(expected []byte, req Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected deletion impact report is outside byte bounds")
	}
	actual, err := Build(req)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("deletion impact report is not the exact input reconstruction")
	}
	return nil
}
