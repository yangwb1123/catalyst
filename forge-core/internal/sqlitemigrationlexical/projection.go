package sqlitemigrationlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	projectionAPI     = "forgeos.governance.sqlite-migration-declarations/v1"
	projectionDomain  = "forgeos.governance.sqlite-migration-declarations.v1\x00"
	canonicalization  = "forgeos.canonical-json/v1"
	maxProjectionSize = 2 << 20
)

type projectionWire struct {
	APIVersion               string           `json:"api_version"`
	Atomic                   bool             `json:"atomic"`
	Canonicalization         string           `json:"canonicalization"`
	Constant                 string           `json:"constant"`
	CurrentSchemaStatus      string           `json:"current_schema_status"`
	DataMigrationStatus      string           `json:"data_schema_migration_status"`
	Declarations             declarationSet   `json:"declarations"`
	DeclarationsSHA256       string           `json:"declarations_sha256"`
	FreshnessStatus          string           `json:"freshness_status"`
	MigrationExecutionStatus string           `json:"migration_execution_status"`
	OtherSurfacesStatus      string           `json:"other_surfaces_status"`
	ProjectID                string           `json:"project_id"`
	RunID                    string           `json:"run_id"`
	Source                   sourceProof      `json:"source"`
	SQLLiteralRange          declarationRange `json:"sql_literal_range"`
	SystemCompleteness       string           `json:"system_completeness"`
}

// Projection contains a narrow source-bound lexical declaration artifact.
// It does not assert schema validity, execution, or a real database version.
type Projection struct {
	wire  []byte
	facts *lexicalFacts
}

// Project uses only one exact ADR-0070 capture and its selected Rust preimage.
func Project(production, raw []byte, path, constant string) (*Projection, error) {
	value, _, err := Refresh(nil, production, raw, path, constant)
	return value, err
}

// Replay rebuilds from exact input bytes, never trusting or interpreting the
// expected wire. Equality is not authenticity or migration verification.
func Replay(expected, production, raw []byte, path, constant string) (*Projection, error) {
	if len(expected) == 0 || len(expected) > maxProjectionSize {
		return nil, fmt.Errorf("expected declaration bytes are outside replay bounds")
	}
	actual, err := Project(production, raw, path, constant)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(expected, actual.wire) {
		return nil, fmt.Errorf("expected declarations are not the exact rebuilt wire")
	}
	return actual, nil
}

// JSON returns a defensive copy of the exact canonical artifact bytes.
func (p *Projection) JSON() []byte {
	if p == nil {
		return nil
	}
	return bytes.Clone(p.wire)
}

func sealProjection(value projectionWire) ([]byte, error) {
	value.DeclarationsSHA256 = ""
	preimage, err := encodeProjection(value)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(projectionDomain))
	_, _ = digest.Write(preimage)
	value.DeclarationsSHA256 = hex.EncodeToString(digest.Sum(nil))
	return encodeProjection(value)
}

func encodeProjection(value projectionWire) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxProjectionSize+1 {
		return nil, fmt.Errorf("declaration wire is outside encoding bounds")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}
