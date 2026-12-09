package planningconstraints

import "forgeos/forge-core/internal/eventtopology"

type eventConsumerProof struct {
	ActualConsumerStatus string               `json:"actual_consumer_status"`
	Bridge               *eventBridgeIdentity `json:"bridge"`
	DeclaredConsumers    []consumerTarget     `json:"declared_consumers"`
	DeliveryStatus       string               `json:"delivery_status"`
	EventSupportStatus   string               `json:"event_support_status"`
	RequiredEvidence     []string             `json:"required_evidence"`
	Scope                string               `json:"scope"`
	Status               string               `json:"status"`
	UnknownReasonCodes   []string             `json:"unknown_reason_codes"`
}

type eventBridgeIdentity struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ReportSHA256   string `json:"report_sha256"`
}

type consumerTarget struct {
	DeclaredRole string                 `json:"declared_role"`
	Distance     int                    `json:"distance"`
	EdgeIDs      []string               `json:"edge_ids"`
	Endpoint     eventtopology.Endpoint `json:"endpoint"`
	NodeID       string                 `json:"node_id"`
	Status       string                 `json:"status"`
}

func newEventConsumerProof(selected bool) eventConsumerProof {
	value := eventConsumerProof{
		ActualConsumerStatus: "not_observed", DeclaredConsumers: []consumerTarget{},
		DeliveryStatus: "not_observed", EventSupportStatus: "unknown",
		RequiredEvidence: []string{}, Scope: "selected_declared_receive_paths_only",
		Status: "not_selected", UnknownReasonCodes: []string{"event_consumer_evidence_not_selected"},
	}
	if selected {
		value.Status = "unknown"
		value.UnknownReasonCodes = []string{}
		value.RequiredEvidence = []string{
			"actual_consumer_identity", "delivery_observation", "idempotency", "observability",
			"ordering", "outbox", "registry_binding", "replay", "schema_compatibility",
		}
	}
	return value
}
