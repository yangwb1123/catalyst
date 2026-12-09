package apicontractlexical

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const asyncTestPayload = `{"type":"object", "properties":{"orderId":{"type":"string"}}}`

const asyncTestSource = `{
  "asyncapi":"3.0.0",
  "id":"urn:forgeos:fixture:orders",
  "info":{"title":"Orders declaration","version":"1.0.0"},
  "channels":{
    "status":{"address":"order.status.changed.v1","messages":{"notice":{"$ref":"#/components/messages/OrderStatusChanged"}}},
    "alias":{"address":"order.status.changed.v1","messages":{"receipt":{"$ref":"#/components/messages/OrderStatusChanged"}}}
  },
  "operations":{
    "zEmit":{"action":"send","channel":{"$ref":"#/channels/status"},"messages":[{"$ref":"#/channels/status/messages/notice"}]},
    "aReceive":{"action":"receive","channel":{"$ref":"#/channels/alias"},"messages":[{"$ref":"#/channels/alias/messages/receipt"}]}
  },
  "components":{"messages":{
    "OrderStatusChanged":{"name":"OrderStatusChanged","contentType":"application/json","payload":` + asyncTestPayload + `}
  }}
}`

func TestAsyncExtractExactDeclarationsAndSourceRanges(t *testing.T) {
	document, err := parseAsyncTest(asyncTestSource)
	if err != nil {
		t.Fatal(err)
	}
	if document.ApplicationID != "urn:forgeos:fixture:orders" || document.AsyncAPIVersion != "3.0.0" ||
		document.Title != "Orders declaration" || document.Version != "1.0.0" || len(document.Operations) != 2 ||
		document.Operations[0].OperationID != "aReceive" || document.Operations[0].Action != "receive" ||
		document.Operations[1].OperationID != "zEmit" || document.Operations[1].Action != "send" {
		t.Fatalf("unexpected or nondeterministically ordered AsyncAPI declarations: %+v", document)
	}
	for _, operation := range document.Operations {
		requireAsyncSourceRanges(t, asyncTestSource, operation)
	}
}

func requireAsyncSourceRanges(t *testing.T, raw string, op AsyncOperation) {
	t.Helper()
	snippet := func(span AsyncRange) string {
		if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) {
			t.Fatalf("out-of-range original span: %+v", span)
		}
		return raw[span.StartByte:span.EndByte]
	}
	payload := snippet(op.PayloadRange)
	sum := sha256.Sum256([]byte(payload))
	if payload != asyncTestPayload || op.PayloadSHA256 != hex.EncodeToString(sum[:]) ||
		op.ChannelAddress != "order.status.changed.v1" || op.MessageName != "OrderStatusChanged" {
		t.Fatalf("wrong payload bytes or literal selectors: %+v", op)
	}
	if !strings.Contains(snippet(op.ChannelRange), `"`+op.MessageID+`":`) ||
		!strings.Contains(snippet(op.OperationRange), `"action":"`+op.Action+`"`) ||
		!strings.Contains(snippet(op.OperationRange), asyncChannelRoot+op.ChannelID+"/messages/"+op.MessageID) ||
		!strings.Contains(snippet(op.MessageRange), `"payload":`+payload) {
		t.Fatalf("spans do not point to their exact declarations: %+v", op)
	}
}

func TestAsyncExtractRejectsMispointedReferencesAndProfiles(t *testing.T) {
	for _, item := range []struct{ name, old, replacement string }{
		{"wrong-spec-version", `"3.0.0"`, `"3.0.1"`},
		{"ambiguous-app-scope", `"urn:forgeos:fixture:orders"`, `"urn:forgeos:fixture::orders"`},
		{"unsupported-server-side-mapping", `"channels":`, `"servers":{"host":{"host":"broker.invalid"}},"channels":`},
		{"template-address", `"order.status.changed.v1"`, `"order/{namespace}"`},
		{"actual-role-alias", `"action":"send"`, `"action":"publish"`},
		{"direct-to-components", `#/channels/status/messages/notice`, `#/components/messages/OrderStatusChanged`},
		{"equal-address-wrong-channel", `#/channels/status/messages/notice`, `#/channels/alias/messages/receipt`},
		{"missing-named-message", `#/channels/status/messages/notice`, `#/channels/status/messages/receipt`},
		{"encoded-pointer", `#/channels/status/messages/notice`, `#/channels/status/messages/%6eotice`},
		{"remote-pointer", `#/channels/status`, `https://contracts.invalid/current.json#/channels/status`},
		{"ref-with-sibling", `{"$ref":"#/channels/status"}`, `{"$ref":"#/channels/status","address":"elsewhere"}`},
		{"message-not-selected", `[{"$ref":"#/channels/status/messages/notice"}]`, `[]`},
		{"ambiguous-message-selection", `[{"$ref":"#/channels/status/messages/notice"}]`, `[{"$ref":"#/channels/status/messages/notice"},{"$ref":"#/channels/status/messages/notice"}]`},
		{"dangling-component", `#/components/messages/OrderStatusChanged`, `#/components/messages/NotDeclared`},
		{"undeclared-media", `"application/json"`, `"text/plain"`},
		{"inline-dialect-change", asyncTestPayload, `{"schemaFormat":"application/avro+json","schema":{}}`},
		{"scope-alias-in-array", asyncTestPayload, `{"allOf":[{"$id":"https://contracts.invalid/scope"}]}`},
		{"hidden-dynamic-ref", asyncTestPayload, `{"properties":{"status":{"$dynamicRef":"#remote"}}}`},
		{"decoded-duplicate-key", `"action":"send"`, `"action":"send","\u0061ction":"receive"`},
	} {
		t.Run(item.name, func(t *testing.T) {
			if !strings.Contains(asyncTestSource, item.old) {
				t.Fatal("negative case does not modify the source")
			}
			if _, err := parseAsyncTest(strings.Replace(asyncTestSource, item.old, item.replacement, 1)); err == nil {
				t.Fatal("unsupported or ambiguous input produced a declaration")
			}
		})
	}
}

func TestAsyncExtractDoesNotNormalizeIdenticalShape(t *testing.T) {
	first, err := parseAsyncTest(asyncTestSource)
	if err != nil {
		t.Fatal(err)
	}
	spaced := strings.Replace(asyncTestPayload, `"type":"object"`, `"type": "object"`, 1)
	changed, err := parseAsyncTest(strings.Replace(asyncTestSource, asyncTestPayload, spaced, 1))
	if err != nil {
		t.Fatal(err)
	}
	if first.Operations[0].PayloadSHA256 == changed.Operations[0].PayloadSHA256 {
		t.Fatal("lexical hash must attest exact spelling, not equivalent JSON shape")
	}
}

func TestAsyncExtractOperationBounds(t *testing.T) {
	var source map[string]json.RawMessage
	if err := json.Unmarshal([]byte(asyncTestSource), &source); err != nil {
		t.Fatal(err)
	}
	operations := make(map[string]json.RawMessage)
	for i := range maxAsyncOperations {
		operations[fmt.Sprintf("operation%03d", i)] = json.RawMessage(`{"action":"send","channel":{"$ref":"#/channels/status"},"messages":[{"$ref":"#/channels/status/messages/notice"}]}`)
	}
	marshal := func(value any) []byte {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	source["operations"] = marshal(operations)
	if document, err := parseAsyncTest(string(marshal(source))); err != nil || len(document.Operations) != maxAsyncOperations {
		t.Fatalf("exact supported bound rejected: %v", err)
	}
	operations["overLimit"] = operations["operation000"]
	source["operations"] = marshal(operations)
	if _, err := parseAsyncTest(string(marshal(source))); err == nil {
		t.Fatal("one operation beyond the bound must not yield partial facts")
	}
}

func parseAsyncTest(source string) (AsyncDocument, error) {
	raw := []byte(source)
	root, err := parseDocument(raw)
	if err != nil {
		return AsyncDocument{}, err
	}
	return extractAsync(root, raw)
}
