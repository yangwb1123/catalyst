package orderscenario

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

const fixtureOrderStatusPath = "/orders/status"

type orderHTTPChange struct {
	CommandID       string         `json:"commandId"`
	ExpectedVersion int64          `json:"expectedVersion"`
	OrderID         string         `json:"orderId"`
	Status          fixture.Status `json:"status"`
}

func TestSyntheticOrderHTTPCommitsThenProjectsDeclaredEvents(t *testing.T) {
	roles := selectedOrderFixtureReceivers(t)
	ctx, db := openOrderFixture(t)
	server := httptest.NewServer(fixture.NewOrderFixture(db))
	t.Cleanup(server.Close)
	paid := orderHTTPPayload(t, orderHTTPChange{"http-pay", 0, orderOne, fixture.Paid})
	shipped := orderHTTPPayload(t, orderHTTPChange{"http-ship", 1, orderOne, fixture.Shipped})
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", paid, http.StatusNoContent)
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Paid, 1, 1)
	stale := orderHTTPPayload(t, orderHTTPChange{"http-ship", 0, orderOne, fixture.Shipped})
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", stale, http.StatusConflict)
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Paid, 1, 1)
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", shipped, http.StatusNoContent)
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", paid, http.StatusNoContent)
	conflict := orderHTTPPayload(t, orderHTTPChange{"http-pay", 0, orderTwo, fixture.Paid})
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", conflict, http.StatusConflict)
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Shipped, 2, 2)
	assertFixtureOrderAndCounts(t, ctx, db, orderTwo, fixture.Pending, 0, 0)
	ledger, err := fixture.ReadOutbox(ctx, db, orderOne)
	if err != nil || len(ledger) != 2 {
		t.Fatalf("successful HTTP changes must persist precisely two ordered fixture events: %v", err)
	}
	assertOrderEnvelope(t, ledger[0], "order-101:1", 1, `{"orderId":"order-101","status":"paid"}`)
	assertOrderEnvelope(t, ledger[1], "order-101:2", 2, `{"orderId":"order-101","status":"shipped"}`)
	consumerContext, consumer := openOrderConsumerFixture(t)
	for _, role := range roles {
		processOrderFixtureEvents(t, consumerContext, consumer, role, ledger)
		assertOrderFixtureConsumerReceipt(t, consumerContext, consumer, role, ledger)
	}
	assertFixtureAuditNotDispatched(t, consumerContext, consumer, ledger[0])
}

func TestSyntheticOrderHTTPRejectsBadInputsBeforeAnyWrites(t *testing.T) {
	ctx, db := openOrderFixture(t)
	server := httptest.NewServer(fixture.NewOrderFixture(db))
	t.Cleanup(server.Close)
	valid := orderHTTPPayload(t, orderHTTPChange{"http-fixture", 0, orderOne, fixture.Paid})
	for _, row := range []struct {
		name, method, path, media string
		body                      []byte
		code                      int
	}{
		{"wrong_method", http.MethodPost, fixtureOrderStatusPath, "application/json", valid, http.StatusMethodNotAllowed},
		{"query_selector", http.MethodPatch, fixtureOrderStatusPath + "?orderId=order-202", "application/json", valid, http.StatusBadRequest},
		{"wrong_media", http.MethodPatch, fixtureOrderStatusPath, "text/plain", valid, http.StatusUnsupportedMediaType},
		{"trailing_data", http.MethodPatch, fixtureOrderStatusPath, "application/json", append(bytes.Clone(valid), ' '), http.StatusBadRequest},
		{"duplicate", http.MethodPatch, fixtureOrderStatusPath, "application/json", []byte(`{"commandId":"x","expectedVersion":0,"orderId":"order-101","status":"paid","status":"paid"}`), http.StatusBadRequest},
		{"missing_version", http.MethodPatch, fixtureOrderStatusPath, "application/json", []byte(`{"commandId":"x","orderId":"order-101","status":"paid"}`), http.StatusBadRequest},
		{"too_large", http.MethodPatch, fixtureOrderStatusPath, "application/json", bytes.Repeat([]byte{'x'}, 4097), http.StatusBadRequest},
		{"no_order", http.MethodPatch, fixtureOrderStatusPath, "application/json", orderHTTPPayload(t, orderHTTPChange{"absent", 0, "order-missing", fixture.Paid}), http.StatusNotFound},
		{"skip_transition", http.MethodPatch, fixtureOrderStatusPath, "application/json", orderHTTPPayload(t, orderHTTPChange{"skip", 0, orderOne, fixture.Shipped}), http.StatusConflict},
	} {
		t.Run(row.name, func(t *testing.T) {
			orderFixtureHTTPStatus(t, ctx, server, row.method, row.path, row.media, row.body, row.code)
			assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Pending, 0, 0)
			assertFixtureOrderAndCounts(t, ctx, db, orderTwo, fixture.Pending, 0, 0)
		})
	}
}

func TestSyntheticOrderHTTPDoesNotAcknowledgeFailedCommit(t *testing.T) {
	ctx, db := openOrderFixture(t)
	server := httptest.NewServer(fixture.NewOrderFixture(db))
	t.Cleanup(server.Close)
	const inject = `CREATE TEMP TRIGGER fail_fixture_http_receipt BEFORE INSERT ON order_fixture_receipts
        BEGIN SELECT RAISE(ABORT, 'injected HTTP fixture failure'); END;`
	if _, err := db.ExecContext(ctx, inject); err != nil {
		t.Fatal(err)
	}
	raw := orderHTTPPayload(t, orderHTTPChange{"http-safe-retry", 0, orderOne, fixture.Paid})
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", raw, http.StatusConflict)
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Pending, 0, 0)
	if _, err := db.ExecContext(ctx, `DROP TRIGGER temp.fail_fixture_http_receipt`); err != nil {
		t.Fatal(err)
	}
	orderFixtureHTTPStatus(t, ctx, server, http.MethodPatch, fixtureOrderStatusPath, "application/json", raw, http.StatusNoContent)
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Paid, 1, 1)
}

func orderHTTPPayload(t *testing.T, value orderHTTPChange) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func orderFixtureHTTPStatus(t *testing.T, ctx context.Context, server *httptest.Server, method, path, media string, body []byte, code int) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", media)
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != code {
		t.Fatalf("fixture %s returned HTTP %d, want %d", method, res.StatusCode, code)
	}
	if code == http.StatusNoContent {
		data, err := io.ReadAll(io.LimitReader(res.Body, 1))
		if err != nil || len(data) != 0 {
			t.Fatal("synthetic HTTP acknowledgment must not include an event payload")
		}
	}
}
