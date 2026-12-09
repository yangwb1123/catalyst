package apicontractlexical

import "fmt"

type asyncMessage struct {
	name    string
	span    AsyncRange
	payload AsyncRange
	digest  string
}

type asyncChannel struct {
	address  string
	span     AsyncRange
	messages map[string]asyncMessage
}

func asyncComponents(root *jsonNode, raw []byte) (map[string]asyncMessage, error) {
	messages := root.at("messages")
	if !root.only("messages") || !asyncObjectCount(messages, maxAsyncMessages) {
		return nil, fmt.Errorf("AsyncAPI components require only bounded component messages")
	}
	result := make(map[string]asyncMessage, len(messages.object))
	for _, id := range messages.keys() {
		message, err := readAsyncMessage(id, messages.at(id), raw)
		if err != nil {
			return nil, err
		}
		result[id] = message
	}
	return result, nil
}

func readAsyncMessage(id string, node *jsonNode, raw []byte) (asyncMessage, error) {
	name, media, payload := node.at("name"), node.at("contentType"), node.at("payload")
	if !validAsyncIdentifier(id) || !node.only("name", "contentType", "payload", "title", "summary", "description") ||
		!name.is(stringJSON) || !validAsyncIdentifier(name.text) || !media.is(stringJSON) ||
		media.text != "application/json" || !payload.is(objectJSON) ||
		!asyncAnnotations(node) || !asyncStandalonePayload(payload) {
		return asyncMessage{}, fmt.Errorf("AsyncAPI component message requires a literal name and standalone inline JSON payload")
	}
	if title := node.at("title"); title != nil && !asyncText(title, 256) {
		return asyncMessage{}, fmt.Errorf("unsupported AsyncAPI message title")
	}
	span := payload.rangeInSource
	if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) {
		return asyncMessage{}, fmt.Errorf("invalid AsyncAPI source payload range")
	}
	return asyncMessage{
		name: name.text, span: AsyncRange(node.rangeInSource), payload: AsyncRange(span),
		digest: rawDigest(raw[span.StartByte:span.EndByte]),
	}, nil
}

// Payload bodies are opaque. Reject resource/dialect/reference markers at
// every depth, even where a consumer might have interpreted them as literals.
func asyncStandalonePayload(node *jsonNode) bool {
	for key, child := range node.object {
		switch key {
		case "$ref", "$dynamicRef", "$recursiveRef", "$id", "$schema", "$vocabulary",
			"$anchor", "$dynamicAnchor", "$recursiveAnchor", "id", "schemaFormat":
			return false
		}
		if !asyncStandalonePayload(child) {
			return false
		}
	}
	for _, child := range node.array {
		if !asyncStandalonePayload(child) {
			return false
		}
	}
	return true
}

func asyncChannels(root *jsonNode, components map[string]asyncMessage) (map[string]asyncChannel, error) {
	if !asyncObjectCount(root, maxAsyncChannels) {
		return nil, fmt.Errorf("AsyncAPI channels must be nonempty and bounded")
	}
	result := make(map[string]asyncChannel, len(root.object))
	remaining := maxAsyncBindings
	for _, id := range root.keys() {
		channel, err := readAsyncChannel(id, root.at(id), components, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(channel.messages)
		result[id] = channel
	}
	return result, nil
}

func readAsyncChannel(
	id string, node *jsonNode, components map[string]asyncMessage, remaining int,
) (asyncChannel, error) {
	address, messages := node.at("address"), node.at("messages")
	if !validAsyncIdentifier(id) || !node.only("address", "messages", "title", "summary", "description") ||
		!address.is(stringJSON) || !validAsyncAddress(address.text) ||
		!asyncObjectCount(messages, remaining) || !asyncAnnotations(node) {
		return asyncChannel{}, fmt.Errorf("AsyncAPI channels require literal addresses and bounded explicit messages")
	}
	if title := node.at("title"); title != nil && !asyncText(title, 256) {
		return asyncChannel{}, fmt.Errorf("unsupported AsyncAPI channel title")
	}
	result := asyncChannel{address: address.text, span: AsyncRange(node.rangeInSource),
		messages: make(map[string]asyncMessage, len(messages.object))}
	for _, messageID := range messages.keys() {
		component, direct := asyncReference(messages.at(messageID), asyncComponentRoot)
		message, declared := components[component]
		if !validAsyncIdentifier(messageID) || !direct || !declared {
			return asyncChannel{}, fmt.Errorf("AsyncAPI channel message must name an exact local component")
		}
		result.messages[messageID] = message
	}
	return result, nil
}
