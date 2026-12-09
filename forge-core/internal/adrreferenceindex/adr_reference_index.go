// Package adrreferenceindex binds authored references to a validated source
// generation over the v2 source-aligned index without resolving their targets.
package adrreferenceindex

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/sourcealignedindex"
)

// ContractSource is one explicitly selected path and its exact source bytes.
type ContractSource = sourcealignedindex.ContractSource

// ADRReferenceIndexRequest carries one complete v2 base request and the exact
// bytes at zero or more explicitly selected paths in that same capture. It does
// not discover ADR files. No caller input may change during derivation.
type ADRReferenceIndexRequest struct {
	Base sourcealignedindex.ExtendedRequest
	ADRs []ContractSource
}

// ADRReferenceIndex is an opaque read-only index of authored ADR reference
// tokens. Its lookups identify declarations, not resolved entities or effects.
type ADRReferenceIndex struct {
	base *sourcealignedindex.ExtendedProjection
	view adrReferenceWire
	wire []byte
}

// JSON returns detached canonical bytes for this exact input generation.
func (p *ADRReferenceIndex) JSON() []byte {
	if p == nil {
		return nil
	}
	return bytes.Clone(p.wire)
}

// BuildADRReferenceIndex independently derives both the v2 base and the ADR
// reference index from original caller-supplied bytes.
func BuildADRReferenceIndex(request ADRReferenceIndexRequest) (*ADRReferenceIndex, error) {
	return RefreshADRReferenceIndex(nil, request)
}

// RefreshADRReferenceIndex may reuse exact v2 native facts from an opaque
// same-project index. Every selected ADR is re-bound to the new capture; no
// old ADR receipt is copied forward. A failed refresh publishes no result.
func RefreshADRReferenceIndex(previous *ADRReferenceIndex, request ADRReferenceIndexRequest) (*ADRReferenceIndex, error) {
	var previousBase *sourcealignedindex.ExtendedProjection
	if previous != nil {
		if len(previous.wire) == 0 || previous.base == nil {
			return nil, fmt.Errorf("ADR reference refresh requires an opaque built baseline")
		}
		previousBase = previous.base
	}
	base, _, err := sourcealignedindex.RefreshExtended(previousBase, request.Base)
	if err != nil {
		return nil, err
	}
	anchor, err := readBaseAnchor(base)
	if err != nil {
		return nil, err
	}
	documents, rows, err := deriveADRReferences(anchor, request.Base.ProjectProduction, request.ADRs)
	if err != nil {
		return nil, err
	}
	result := &ADRReferenceIndex{base: base, view: newADRReferenceWire(anchor, documents, rows)}
	result.wire, err = sealADRReferenceWire(&result.view)
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ReplayADRReferenceIndex never treats expected bytes as a reuse seed. It cold
// reassembles both layers from original inputs and compares exact bytes.
func ReplayADRReferenceIndex(expected []byte, request ADRReferenceIndexRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected ADR reference index is outside wire bounds")
	}
	actual, err := BuildADRReferenceIndex(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual.wire) {
		return fmt.Errorf("ADR reference index is not the exact input reassembly")
	}
	return nil
}
