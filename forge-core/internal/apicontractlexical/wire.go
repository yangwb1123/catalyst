package apicontractlexical

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	wireAPI      = "forgeos.governance.source-bound-api-event-declarations/v1"
	wireDomain   = "forgeos.governance.source-bound-api-event-declarations.v1\x00"
	maxWireBytes = 2 << 20
)

type contractWire struct {
	APIEventCoverage       string         `json:"api_event_coverage"`
	APIVersion             string         `json:"api_version"`
	Atomic                 bool           `json:"atomic"`
	Canonicalization       string         `json:"canonicalization"`
	ConsumerStatus         string         `json:"consumer_status"`
	ContractProfile        string         `json:"contract_profile"`
	DeclarationsSHA256     string         `json:"declarations_sha256"`
	EventContract          *eventContract `json:"event_contract"`
	FreshnessStatus        string         `json:"freshness_status"`
	HTTPContract           *httpContract  `json:"http_contract"`
	ProjectID              string         `json:"project_id"`
	RunID                  string         `json:"run_id"`
	SchemaEvaluationStatus string         `json:"schema_evaluation_status"`
	Source                 sourceEvidence `json:"source"`
	SystemKnowledgeStatus  string         `json:"system_knowledge_status"`
	TransportStatus        string         `json:"transport_status"`
}

func sealContract(value contractWire) ([]byte, error) {
	value.DeclarationsSHA256 = ""
	preimage, err := encodeContract(value)
	if err != nil {
		return nil, err
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(wireDomain))
	_, _ = digest.Write(preimage)
	value.DeclarationsSHA256 = hex.EncodeToString(digest.Sum(nil))
	return encodeContract(value)
}

func encodeContract(value contractWire) ([]byte, error) {
	return encodeContractWire(value)
}

func encodeContractWire(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("contract output exceeds encoded byte bound")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
