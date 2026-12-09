package apicontractlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
)

const (
	asyncWireAPI    = "forgeos.governance.source-bound-asyncapi-declarations/v1"
	asyncWireDomain = "forgeos.governance.source-bound-asyncapi-declarations.v1\x00"
)

type asyncWire struct {
	APIVersion              string         `json:"api_version"`
	AsyncContract           AsyncDocument  `json:"async_contract"`
	Atomic                  bool           `json:"atomic"`
	Canonicalization        string         `json:"canonicalization"`
	ConsumerExecutionStatus string         `json:"consumer_execution_status"`
	DeclarationsSHA256      string         `json:"declarations_sha256"`
	DeliveryStatus          string         `json:"delivery_status"`
	EventSchemaCoverage     string         `json:"event_schema_coverage"`
	FreshnessStatus         string         `json:"freshness_status"`
	ProducerExecutionStatus string         `json:"producer_execution_status"`
	ProjectID               string         `json:"project_id"`
	RunID                   string         `json:"run_id"`
	SchemaEvaluationStatus  string         `json:"schema_evaluation_status"`
	Source                  sourceEvidence `json:"source"`
	SystemKnowledgeStatus   string         `json:"system_knowledge_status"`
}

// AsyncObservation returns only source-bound lexical declarations, not
// transport, producer or consumer execution evidence.
type AsyncObservation struct {
	Contract             AsyncDocument
	SourcePath           string
	SourceContentSHA256  string
	SourceEnvelopeSHA256 string
}

// AsyncProjection owns strictly bound lexical facts and their exact encoding.
// It cannot be constructed from a supplied assertion or artifact wire.
type AsyncProjection struct {
	wire  []byte
	value asyncWire
}

func (p *AsyncProjection) JSON() []byte {
	if p == nil {
		return nil
	}
	return bytes.Clone(p.wire)
}

func (p *AsyncProjection) Observation() AsyncObservation {
	if p == nil {
		return AsyncObservation{}
	}
	contract := p.value.AsyncContract
	contract.Operations = slices.Clone(contract.Operations)
	return AsyncObservation{
		Contract: contract, SourcePath: p.value.Source.Path,
		SourceContentSHA256: p.value.Source.ContentSHA256, SourceEnvelopeSHA256: p.value.Source.EnvelopeSHA256,
	}
}

// ProjectAsync binds one explicit JSON document to its regular entry in a
// strict ADR-0070 capture before independently extracting its declarations.
func ProjectAsync(projectProduction, raw []byte, path string) (*AsyncProjection, error) {
	source, err := bindDocument(Request{ProjectProduction: projectProduction, ContractSource: raw, Path: path})
	if err != nil {
		return nil, err
	}
	root, err := parseDocument(source.raw)
	if err != nil {
		return nil, err
	}
	native, err := extractAsync(root, source.raw)
	if err != nil {
		return nil, err
	}
	value := asyncWire{
		APIVersion: asyncWireAPI, AsyncContract: native, Canonicalization: "forgeos.canonical-json/v1",
		ConsumerExecutionStatus: "not_observed", DeliveryStatus: "not_observed", EventSchemaCoverage: "partial",
		FreshnessStatus: "unknown", ProducerExecutionStatus: "not_observed",
		ProjectID: source.projectID, RunID: source.runID, SchemaEvaluationStatus: "not_performed",
		Source: source.source, SystemKnowledgeStatus: "unknown",
	}
	return sealAsync(value)
}

// ReplayAsync compares only the exact independently reconstructed bytes.
func ReplayAsync(expected, projectProduction, raw []byte, path string) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected AsyncAPI projection is outside bounds")
	}
	projected, err := ProjectAsync(projectProduction, raw, path)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, projected.wire) {
		return fmt.Errorf("AsyncAPI declarations do not match exact replay")
	}
	return nil
}

func sealAsync(value asyncWire) (*AsyncProjection, error) {
	value.DeclarationsSHA256 = ""
	preimage, err := encodeContractWire(value)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, _ = h.Write([]byte(asyncWireDomain))
	_, _ = h.Write(preimage)
	value.DeclarationsSHA256 = hex.EncodeToString(h.Sum(nil))
	wire, err := encodeContractWire(value)
	if err != nil {
		return nil, err
	}
	return &AsyncProjection{wire: wire, value: value}, nil
}
