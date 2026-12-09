package eventtopology

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	reportAPI      = "forgeos.governance.source-bound-event-topology-prescan/v1"
	reportDomain   = "forgeos.governance.source-bound-event-topology-prescan.v1\x00"
	endpointDomain = "forgeos.governance.event-declaration.identity.v1\x00"
	bindingDomain  = "forgeos.governance.declared-event-binding.identity.v1\x00"
	maxWireBytes   = 2 << 20
)

type supportSurfaces struct {
	Idempotency   string `json:"idempotency"`
	Observability string `json:"observability"`
	Ordering      string `json:"ordering"`
	Outbox        string `json:"outbox"`
	Registry      string `json:"registry"`
	Replay        string `json:"replay"`
	Schema        string `json:"schema"`
}

type eventReport struct {
	ActualConsumerStatus  string             `json:"actual_consumer_status"`
	APIVersion            string             `json:"api_version"`
	Atomic                bool               `json:"atomic"`
	Canonicalization      string             `json:"canonicalization"`
	Consumers             []consumerBinding  `json:"consumer_bindings"`
	DeclaredTransportID   string             `json:"declared_transport_id"`
	EventName             string             `json:"event_name"`
	EventSupportStatus    string             `json:"event_support_status"`
	FreshnessStatus       string             `json:"freshness_status"`
	ProjectID             string             `json:"project_id"`
	Registry              *registryEvidence  `json:"registry_binding"`
	ReportSHA256          string             `json:"report_sha256"`
	RequiresInvestigation bool               `json:"requires_investigation"`
	RunID                 string             `json:"run_id"`
	SelectedDocuments     []documentEvidence `json:"selected_documents"`
	SelectedRegistryPath  string             `json:"selected_registry_path"`
	SelectedSender        Endpoint           `json:"selected_sender"`
	Sender                *endpointEvidence  `json:"sender"`
	SourceEnvelopeSHA256  string             `json:"source_envelope_sha256"`
	Support               supportSurfaces    `json:"support_surfaces"`
	SystemKnowledgeStatus string             `json:"system_knowledge_status"`
}

func newEventReport(envelope projectsnapshot.Envelope, selected Endpoint, proof *registryEvidence) eventReport {
	return eventReport{
		ActualConsumerStatus: "not_observed", APIVersion: reportAPI, Canonicalization: "forgeos.canonical-json/v1",
		Consumers: []consumerBinding{}, EventSupportStatus: "unknown", FreshnessStatus: "unknown",
		ProjectID: envelope.Snapshot.ProjectID, Registry: proof, RequiresInvestigation: true,
		RunID: envelope.Snapshot.RunID, SelectedSender: selected, SourceEnvelopeSHA256: envelope.EnvelopeSHA256,
		Support: supportSurfaces{
			Idempotency: "not_observed", Observability: "not_observed", Ordering: "not_observed",
			Outbox: "not_observed", Registry: "not_observed", Replay: "not_observed", Schema: "not_observed",
		},
		SystemKnowledgeStatus: "unknown",
	}
}

func sealReport(value eventReport) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonical(value)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = domainDigest(reportDomain, preimage)
	return encodeCanonical(value)
}

func encodeCanonical(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if buffer.Len() > maxWireBytes+1 {
		return nil, fmt.Errorf("event topology exceeds encoded wire limit")
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'}), nil
}

func domainDigest(domain string, preimage []byte) string {
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain))
	_, _ = digest.Write(preimage)
	return hex.EncodeToString(digest.Sum(nil))
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
