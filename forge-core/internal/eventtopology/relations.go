package eventtopology

type eventBinding struct {
	EdgeID     string `json:"edge_id"`
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	ToNodeID   string `json:"to_node_id"`
}

type consumerBinding struct {
	Binding    *eventBinding     `json:"binding"`
	ReasonCode string            `json:"reason_code"`
	Receiver   *endpointEvidence `json:"receiver"`
	Role       string            `json:"role"`
	Status     string            `json:"status"`
}

type eventConnector struct {
	report       *eventReport
	registry     *registryDocument
	documents    map[string]attachedDocument
	commonReason string
}

func (r *eventReport) connect(documents map[string]attachedDocument, roles []string,
	selected Endpoint, registry *registryDocument) error {
	sender, err := findEndpoint(documents, selected, r.ProjectID)
	if err != nil {
		return err
	}
	c := eventConnector{report: r, registry: registry, documents: documents}
	switch {
	case sender == nil:
		c.commonReason = "sender_operation_not_observed"
	case sender.Operation.Action != "send":
		c.commonReason = "sender_action_not_send"
	default:
		r.Sender, r.EventName = sender, sender.Operation.MessageName
		r.Support.Schema = "partial"
		c.checkRegistry(selected)
	}
	for _, role := range roles {
		row, err := c.resolve(role)
		if err != nil {
			return err
		}
		r.Consumers = append(r.Consumers, row)
	}
	return nil
}

func (c *eventConnector) checkRegistry(selected Endpoint) {
	switch {
	case c.registry == nil:
		c.commonReason = "registry_not_observed"
	case c.registry.Sender != selected || c.registry.EventName != c.report.EventName:
		c.commonReason = "registry_sender_or_event_does_not_match_selection"
	default:
		c.report.DeclaredTransportID = c.registry.TransportID
		c.report.Support.Registry = "partial"
	}
}

func (c *eventConnector) resolve(role string) (consumerBinding, error) {
	row := consumerBinding{Role: role, Status: "unknown", ReasonCode: c.commonReason}
	if row.ReasonCode != "" {
		return row, nil
	}
	target, found := declaredReceiver(c.registry.Receivers, role)
	if !found {
		row.ReasonCode = "receiver_binding_not_declared"
		return row, nil
	}
	receiver, err := findEndpoint(c.documents, target, c.report.ProjectID)
	if err != nil {
		return consumerBinding{}, err
	}
	row.Receiver = receiver
	sender := c.report.Sender
	switch {
	case receiver == nil:
		row.ReasonCode = "receiver_operation_not_observed"
	case receiver.Operation.Action != "receive":
		row.ReasonCode = "receiver_action_not_receive"
	case receiver.Endpoint.ApplicationID == sender.Endpoint.ApplicationID:
		row.ReasonCode = "receiver_same_application"
	case !sameDeclaredPayload(sender, receiver):
		row.ReasonCode = "receiver_channel_or_schema_mismatch"
	default:
		row.Binding, err = declaredBinding(sender, receiver, c.registry, role)
		row.ReasonCode, row.Status = "declared_event_binding", "declared_match"
	}
	return row, err
}

func declaredReceiver(receivers []registryReceiver, role string) (Endpoint, bool) {
	for _, candidate := range receivers {
		if candidate.Role == role {
			return candidate.Endpoint, true
		}
	}
	return Endpoint{}, false
}

func sameDeclaredPayload(sender, receiver *endpointEvidence) bool {
	left, right := sender.Operation, receiver.Operation
	return left.ChannelAddress == right.ChannelAddress && left.MessageName == right.MessageName &&
		left.PayloadSHA256 == right.PayloadSHA256
}

func declaredBinding(sender, consumer *endpointEvidence, registry *registryDocument, role string) (*eventBinding, error) {
	key, err := encodeCanonical(struct {
		EventName   string `json:"event_name"`
		FromNodeID  string `json:"from_node_id"`
		Role        string `json:"role"`
		ToNodeID    string `json:"to_node_id"`
		TransportID string `json:"transport_id"`
	}{registry.EventName, sender.NodeID, role, consumer.NodeID, registry.TransportID})
	if err != nil {
		return nil, err
	}
	return &eventBinding{
		EdgeID:     "declared-event-binding-" + domainDigest(bindingDomain, key),
		FromNodeID: sender.NodeID, ToNodeID: consumer.NodeID, Relation: "declared_event_binding",
	}, nil
}
