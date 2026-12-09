package apicontractlexical

import "fmt"

const (
	asyncVersion       = "3.0.0"
	asyncChannelRoot   = "#/channels/"
	asyncComponentRoot = "#/components/messages/"
	maxAsyncChannels   = 128
	maxAsyncMessages   = 256
	maxAsyncOperations = 512
	maxAsyncBindings   = 512
)

// AsyncRange identifies exact original bytes, with an inclusive start and
// exclusive end. It is evidence of source text, not interpretation.
type AsyncRange struct {
	EndByte   int `json:"end_byte"`
	StartByte int `json:"start_byte"`
}

// AsyncDocument reports explicit application, send and receive declarations,
// not the existence, identity or runtime behavior of an application.
type AsyncDocument struct {
	ApplicationID   string           `json:"application_id"`
	AsyncAPIVersion string           `json:"asyncapi_version"`
	Operations      []AsyncOperation `json:"operations"`
	Title           string           `json:"title"`
	Version         string           `json:"version"`
}

// AsyncOperation reports one source operation, its local channel and the
// component message it directly selects. Its payload is hashed, not evaluated.
type AsyncOperation struct {
	Action         string     `json:"action"`
	ChannelAddress string     `json:"channel_address"`
	ChannelID      string     `json:"channel_id"`
	ChannelRange   AsyncRange `json:"channel_range"`
	MessageID      string     `json:"message_id"`
	MessageName    string     `json:"message_name"`
	MessageRange   AsyncRange `json:"message_range"`
	OperationID    string     `json:"operation_id"`
	OperationRange AsyncRange `json:"operation_range"`
	PayloadRange   AsyncRange `json:"payload_range"`
	PayloadSHA256  string     `json:"payload_sha256"`
}

func extractAsync(root *jsonNode, raw []byte) (AsyncDocument, error) {
	version, app := root.at("asyncapi"), root.at("id")
	if !root.only("asyncapi", "id", "info", "channels", "operations", "components") ||
		!version.is(stringJSON) || version.text != asyncVersion ||
		!app.is(stringJSON) || !validAsyncURN(app.text) {
		return AsyncDocument{}, fmt.Errorf("unsupported AsyncAPI root, version or application identifier")
	}
	info := root.at("info")
	title, revision := info.at("title"), info.at("version")
	if !info.only("title", "version", "description") ||
		!asyncText(title, 256) || !asyncText(revision, 128) || !asyncAnnotations(info) {
		return AsyncDocument{}, fmt.Errorf("unsupported AsyncAPI info declaration")
	}
	messages, err := asyncComponents(root.at("components"), raw)
	if err != nil {
		return AsyncDocument{}, err
	}
	channels, err := asyncChannels(root.at("channels"), messages)
	if err != nil {
		return AsyncDocument{}, err
	}
	operations, err := asyncOperations(root.at("operations"), channels)
	if err != nil {
		return AsyncDocument{}, err
	}
	return AsyncDocument{
		ApplicationID: app.text, AsyncAPIVersion: asyncVersion, Operations: operations,
		Title: title.text, Version: revision.text,
	}, nil
}

func asyncOperations(root *jsonNode, channels map[string]asyncChannel) ([]AsyncOperation, error) {
	if !asyncObjectCount(root, maxAsyncOperations) {
		return nil, fmt.Errorf("AsyncAPI operations must be nonempty and bounded")
	}
	result := make([]AsyncOperation, 0, len(root.object))
	for _, id := range root.keys() {
		operation, err := readAsyncOperation(id, root.at(id), channels)
		if err != nil {
			return nil, err
		}
		result = append(result, operation)
	}
	return result, nil
}

func readAsyncOperation(id string, node *jsonNode, channels map[string]asyncChannel) (AsyncOperation, error) {
	action := node.at("action")
	if !validAsyncIdentifier(id) || !node.only("action", "channel", "messages", "summary", "description") ||
		!action.is(stringJSON) || (action.text != "send" && action.text != "receive") || !asyncAnnotations(node) {
		return AsyncOperation{}, fmt.Errorf("unsupported AsyncAPI operation, action or fields")
	}
	channelID, direct := asyncReference(node.at("channel"), asyncChannelRoot)
	channel, declared := channels[channelID]
	if !direct || !declared {
		return AsyncOperation{}, fmt.Errorf("AsyncAPI operation does not name an exact declared root channel")
	}
	messages := node.at("messages")
	if !messages.is(arrayJSON) || len(messages.array) != 1 {
		return AsyncOperation{}, fmt.Errorf("AsyncAPI operation must explicitly select exactly one channel message")
	}
	messageID, direct := asyncReference(messages.array[0], asyncChannelRoot+channelID+"/messages/")
	message, declared := channel.messages[messageID]
	if !direct || !declared {
		return AsyncOperation{}, fmt.Errorf("AsyncAPI operation does not select a message of its exact channel")
	}
	return AsyncOperation{
		Action: action.text, ChannelAddress: channel.address, ChannelID: channelID, ChannelRange: channel.span,
		MessageID: messageID, MessageName: message.name, MessageRange: message.span,
		OperationID: id, OperationRange: AsyncRange(node.rangeInSource),
		PayloadRange: message.payload, PayloadSHA256: message.digest,
	}, nil
}
