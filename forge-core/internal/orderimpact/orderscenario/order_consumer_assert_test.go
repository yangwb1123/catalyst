package orderscenario

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

func assertOrderFixtureConsumerReceipt(t *testing.T, ctx context.Context, db *sql.DB, role string, ledger []fixture.Envelope) {
	t.Helper()
	observed := readOrderFixtureConsumer(t, ctx, db, role, orderOne)
	if len(observed) != 2 {
		t.Fatalf("expected two bounded consumer observations for %s", role)
	}
	for index, status := range []fixture.Status{fixture.Paid, fixture.Shipped} {
		row, event := observed[index], ledger[index]
		if row.Role != role || row.OrderID != orderOne || row.Sequence != event.Sequence || row.EventID != event.EventID ||
			row.Status != status || row.PayloadSHA256 != orderSourceDigest(event.Payload) || row.Effect != role+"_noted_"+string(status) {
			t.Fatalf("synthetic observability differs from the exact persisted %s event", role)
		}
	}
	if result, err := fixture.DeliverOrderEvent(ctx, db, role, ledger[0]); err != nil || result != "duplicate" {
		t.Fatalf("older exact delivery after projection advance was not idempotent: %v", err)
	}
	if !reflect.DeepEqual(observed, readOrderFixtureConsumer(t, ctx, db, role, orderOne)) {
		t.Fatal("duplicate delivery mutated consumer observation rows")
	}
}

func assertFixtureAuditNotDispatched(t *testing.T, ctx context.Context, db *sql.DB, event fixture.Envelope) {
	t.Helper()
	result, err := fixture.DeliverOrderEvent(ctx, db, "audit", event)
	if result != "" || !errors.Is(err, fixture.ErrConsumerUnregistered) {
		t.Fatalf("unregistered synthetic Audit unexpectedly consumed the event: %v", err)
	}
	var count int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM order_fixture_consumer_observations WHERE role = 'audit'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("unregistered role has consumer rows: %d, %v", count, err)
	}
}

func assertSeparatedOrderConsumerPositions(t *testing.T, publisherCtx context.Context, publisher *sql.DB, consumerCtx context.Context, consumer *sql.DB) {
	t.Helper()
	executeOrderFixture(t, publisherCtx, publisher, fixture.Command{
		CommandID: "another-order-pay", OrderID: orderTwo, ExpectedVersion: 0, Target: fixture.Paid,
	})
	ledger, err := fixture.ReadOutbox(publisherCtx, publisher, orderTwo)
	if err != nil || len(ledger) != 1 || ledger[0].Sequence != 1 {
		t.Fatalf("second synthetic order has the wrong independent sequence: %v", err)
	}
	processOrderFixtureEvents(t, consumerCtx, consumer, "inventory", ledger)
	if len(readOrderFixtureConsumer(t, consumerCtx, consumer, "inventory", orderTwo)) != 1 ||
		len(readOrderFixtureConsumer(t, consumerCtx, consumer, "inventory", orderOne)) != 2 ||
		len(readOrderFixtureConsumer(t, consumerCtx, consumer, "payment", orderTwo)) != 0 {
		t.Fatal("synthetic sequencing was not isolated by both consumer role and order ID")
	}
}
