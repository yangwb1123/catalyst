// Package apicontractlexical projects selected explicit API and event
// declarations from exact captured bytes. A projected declaration is not an
// installed route, schema evaluation, delivery observation, or consumer proof.
package apicontractlexical

import (
	"bytes"
	"fmt"
)

const (
	ClosedEventEnvelope202012    = "closed-fixed-event-envelope-json-schema-2020-12"
	OpenAPI31PayloadDeclarations = "openapi-3.1.0-json-local-payload-declarations"
)

// Request contains one strict ADR-0070 source capture and one exact source
// preimage at its explicit path. Inputs must not be concurrently mutated.
type Request struct {
	ProjectProduction []byte
	ContractSource    []byte
	Path              string
	Profile           string
}

// Project produces sealed, bounded declarations without reading a path,
// opening a network connection, evaluating a schema, or invoking software.
func Project(request Request) ([]byte, error) {
	projected, _, err := Refresh(nil, request)
	if err != nil {
		return nil, err
	}
	return projected.wire, nil
}

// Projection retains a sealed output and opaque reusable lexical facts. It
// cannot be populated from wire bytes and its zero value has no reusable facts.
type Projection struct {
	wire    []byte
	raw     []byte
	path    string
	profile string
	event   *eventContract
	http    *httpContract
}

// JSON returns a defensive copy of the sealed output, or nil for an empty
// projection.
func (p *Projection) JSON() []byte {
	if p == nil {
		return nil
	}
	return bytes.Clone(p.wire)
}

// Refresh binds the request against its exact capture before attempting any
// reuse. It can reuse only immutable lexical facts for equal selected bytes,
// path and profile, not previous capture evidence, sealed output or status.
// The bool reports lexical reuse only after successful binding and sealing.
func Refresh(previous *Projection, request Request) (*Projection, bool, error) {
	if request.Profile != ClosedEventEnvelope202012 && request.Profile != OpenAPI31PayloadDeclarations {
		return nil, false, fmt.Errorf("contract projection requires an explicit supported profile")
	}
	bound, err := bindDocument(request)
	if err != nil {
		return nil, false, err
	}
	value := contractWire{
		APIVersion: wireAPI, APIEventCoverage: "partial", Canonicalization: "forgeos.canonical-json/v1",
		ConsumerStatus: "not_observed", ContractProfile: request.Profile, FreshnessStatus: "unknown",
		ProjectID: bound.projectID, RunID: bound.runID, SchemaEvaluationStatus: "not_performed",
		Source: bound.source, SystemKnowledgeStatus: "unknown", TransportStatus: "not_observed",
	}
	reused := previous.reusable(bound, request.Profile)
	if reused {
		value.EventContract, value.HTTPContract = previous.event, previous.http
		bound.raw = previous.raw
	} else {
		root, err := parseDocument(bound.raw)
		if err != nil {
			return nil, false, err
		}
		if err := selectContract(root, &value); err != nil {
			return nil, false, err
		}
	}
	wire, err := sealContract(value)
	if err != nil {
		return nil, false, err
	}
	return &Projection{
		wire: wire, raw: bound.raw, path: bound.source.Path, profile: value.ContractProfile,
		event: value.EventContract, http: value.HTTPContract,
	}, reused, nil
}

func (p *Projection) reusable(bound boundDocument, profile string) bool {
	if p == nil || len(p.wire) == 0 || p.path != bound.source.Path || p.profile != profile {
		return false
	}
	return bytes.Equal(p.raw, bound.raw)
}

func selectContract(root *jsonNode, value *contractWire) error {
	switch value.ContractProfile {
	case ClosedEventEnvelope202012:
		result, err := extractEvent(root)
		if err == nil {
			value.EventContract = &result
		}
		return err
	case OpenAPI31PayloadDeclarations:
		result, err := extractHTTP(root)
		if err == nil {
			value.HTTPContract = &result
		}
		return err
	default:
		return fmt.Errorf("unsupported contract projection profile")
	}
}

// Replay reconstructs the complete output from the original source inputs and
// compares it byte for byte. Expected bytes never steer reconstruction.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected contract wire is outside replay bounds")
	}
	actual, err := Project(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("contract output does not match exact source reconstruction")
	}
	return nil
}
