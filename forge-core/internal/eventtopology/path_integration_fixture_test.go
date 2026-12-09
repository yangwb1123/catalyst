//go:build unix

package eventtopology

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	pathFixtureCorpus          = "docs/contracts/fixtures/event-impact-synthetic/"
	pathFixtureOrdersRegistry  = pathFixtureCorpus + "route-orders.json"
	pathFixturePaymentRegistry = pathFixtureCorpus + "route-payments.json"
	pathFixtureHandoff         = pathFixtureCorpus + "handoff-payments.json"
)

var (
	pathFixtureOrders         = syntheticPathEndpoint("orders", "publishOrder")
	pathFixturePaymentReceive = syntheticPathEndpoint("payments", "receiveOrder")
	pathFixturePaymentSend    = syntheticPathEndpoint("payments", "publishPayment")
	pathFixtureAudit          = syntheticPathEndpoint("audit", "receivePayment")
	pathFixtureUnobserved     = syntheticPathEndpoint("unobserved", "missing")
)

type pathFixtureOperation struct {
	id, action, event, address string
	payload                    json.RawMessage
}

func syntheticPathEndpoint(app, operation string) Endpoint {
	return Endpoint{ApplicationID: "urn:forgeos:fixture:" + app, OperationID: operation, Path: pathFixtureCorpus + app + ".json"}
}

func capturedDeclaredPathFixture(t *testing.T) DeclaredPathRequest {
	t.Helper()
	order := pathFixtureOperation{
		id: pathFixtureOrders.OperationID, action: "send", event: "OrderChanged", address: "order.changed",
		payload: json.RawMessage(`{"properties":{"orderId":{"type":"string"}},"type":"object"}`),
	}
	payment := pathFixtureOperation{
		id: pathFixturePaymentSend.OperationID, action: "send", event: "PaymentChanged", address: "payment.changed",
		payload: json.RawMessage(`{"properties":{"paymentId":{"type":"string"}},"type":"object"}`),
	}
	request := DeclaredPathRequest{
		Documents: []DocumentSource{
			fixtureAsyncPathDocument(t, pathFixtureAudit, fixturePathReceive(payment, pathFixtureAudit.OperationID)),
			fixtureAsyncPathDocument(t, pathFixtureOrders, order),
			fixtureAsyncPathDocument(t, pathFixturePaymentReceive, fixturePathReceive(order, pathFixturePaymentReceive.OperationID), payment),
		},
		Routes: []DeclaredRouteInput{
			fixturePathRoute(t, pathFixtureOrdersRegistry, order.event, pathFixtureOrders, pathFixturePaymentReceive, "payments", "loyalty"),
			fixturePathRoute(t, pathFixturePaymentRegistry, payment.event, pathFixturePaymentSend, pathFixtureAudit, "audit"),
		},
		HandoffPath: pathFixtureHandoff,
		HandoffSource: jsonFixturePathBytes(t, map[string]any{
			"api_version": "forgeos.governance.declared-event-handoffs/v1",
			"handoffs":    []map[string]Endpoint{{"from": pathFixturePaymentReceive, "to": pathFixturePaymentSend}},
		}),
		Seeds: []Endpoint{pathFixtureOrders, pathFixtureUnobserved},
	}
	return capturePathIntegration(t, request)
}

func fixturePathReceive(source pathFixtureOperation, id string) pathFixtureOperation {
	source.id, source.action = id, "receive"
	return source
}

func fixturePathRoute(t *testing.T, path, event string, sender, receiver Endpoint, role string, extra ...string) DeclaredRouteInput {
	t.Helper()
	return DeclaredRouteInput{
		Sender: sender, RegistryPath: path, ExpectedConsumerRoles: append(extra, role),
		RegistrySource: jsonFixturePathBytes(t, fixtureRegistry{
			APIVersion: "forgeos.governance.explicit-event-topology/v1", EventName: event,
			Receivers: []fixtureRegistryReceiver{{Endpoint: receiver, Role: role}},
			Sender:    sender, TransportID: "fixture-chain-bus-v1",
		}),
	}
}

func fixtureAsyncPathDocument(t *testing.T, endpoint Endpoint, declarations ...pathFixtureOperation) DocumentSource {
	t.Helper()
	channels := make(map[string]any, len(declarations))
	messages := make(map[string]any, len(declarations))
	operations := make(map[string]any, len(declarations))
	for _, row := range declarations {
		local := "#/channels/" + row.event
		channels[row.event] = map[string]any{
			"address": row.address,
			"messages": map[string]any{row.event: map[string]string{
				"$ref": "#/components/messages/" + row.event,
			}},
		}
		messages[row.event] = map[string]any{"name": row.event, "contentType": "application/json", "payload": row.payload}
		operations[row.id] = map[string]any{
			"action": row.action, "channel": map[string]string{"$ref": local},
			"messages": []map[string]string{{"$ref": local + "/messages/" + row.event}},
		}
	}
	return DocumentSource{Path: endpoint.Path, Source: jsonFixturePathBytes(t, map[string]any{
		"asyncapi": "3.0.0", "id": endpoint.ApplicationID,
		"info":     map[string]string{"title": "Synthetic declaration for " + endpoint.ApplicationID, "version": "1"},
		"channels": channels, "components": map[string]any{"messages": messages}, "operations": operations,
	})}
}

func jsonFixturePathBytes(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func capturePathIntegration(t *testing.T, request DeclaredPathRequest) DeclaredPathRequest {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range request.Documents {
		writeTopologyFixtureFile(t, root, file.Path, file.Source)
	}
	for _, route := range request.Routes {
		if route.RegistryPath != "" {
			writeTopologyFixtureFile(t, root, route.RegistryPath, route.RegistrySource)
		}
	}
	if request.HandoffPath != "" {
		writeTopologyFixtureFile(t, root, request.HandoffPath, request.HandoffSource)
	}
	gitTopologyFixture(t, git, root, "init", "-q", "--object-format=sha1")
	gitTopologyFixture(t, git, root, "add", "--", ".")
	gitTopologyFixture(t, git, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic declared event impact fixture")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	capture, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)},
		"synthetic-declared-event-impact", "synthetic-event-path-fixture")
	if err != nil {
		t.Fatal(err)
	}
	request.ProjectProduction = capture.JSON()
	return request
}
