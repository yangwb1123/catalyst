package decisiondrift

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const (
	requestDomain = "forgeos.governance.decision-drift-request.v1\x00"
	reportDomain  = "forgeos.governance.decision-drift-disposition.v1\x00"
)

// CanonicalRequestJSON validates and serializes the closed request preimage.
// The separate ADR-0060 request bytes are checked by Build, not by this encoder.
func CanonicalRequestJSON(value Request) ([]byte, error) {
	graph, err := frozenLifecycle()
	if err != nil {
		return nil, err
	}
	if err := validateRequest(value, graph); err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func decodeRequest(raw []byte, graph lifecycle) (Request, error) {
	var value Request
	if len(raw) == 0 || len(raw) > maxRequestBytes {
		return value, fmt.Errorf("decision drift request is outside its byte bound")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, fmt.Errorf("decision drift request does not match the closed wire shape")
	}
	encoded, err := json.Marshal(value)
	if err != nil || !bytes.Equal(encoded, raw) {
		return value, fmt.Errorf("decision drift request is not byte-exact canonical JSON")
	}
	return value, validateRequest(value, graph)
}

func sealReport(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	content, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = digest(reportDomain, content)
	return json.Marshal(value)
}

func digest(domain string, raw []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain))
	_, _ = hash.Write(raw)
	return hex.EncodeToString(hash.Sum(nil))
}
