package orderscenario

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	// The only approved SQLite driver registers here; no control database is opened.
	_ "forgeos/forge-core/internal/controlstore"
	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

const (
	orderOne = "order-101"
	orderTwo = "order-202"
)

func TestSyntheticOrderAtomicOutboxAndIdempotentCommands(t *testing.T) {
	ctx, db := openOrderFixture(t)
	first := fixture.Command{CommandID: "command-pay", OrderID: orderOne, ExpectedVersion: 0, Target: fixture.Paid}
	second := fixture.Command{CommandID: "command-ship", OrderID: orderOne, ExpectedVersion: 1, Target: fixture.Shipped}
	paid := executeOrderFixture(t, ctx, db, first)
	assertOrderEnvelope(t, paid, "order-101:1", 1, `{"orderId":"order-101","status":"paid"}`)
	stale := second
	stale.ExpectedVersion = 0
	if event, err := fixture.ExecuteOrderCommand(ctx, db, stale); err == nil || event.EventID != "" {
		t.Fatal("stale synthetic order command produced an event")
	}
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Paid, 1, 1)
	shipped := executeOrderFixture(t, ctx, db, second)
	assertOrderEnvelope(t, shipped, "order-101:2", 2, `{"orderId":"order-101","status":"shipped"}`)
	if repeat := executeOrderFixture(t, ctx, db, first); !reflect.DeepEqual(repeat, paid) {
		t.Fatal("exact earlier retry did not return the original event bytes after advancing")
	}
	for _, conflict := range []fixture.Command{
		{CommandID: first.CommandID, OrderID: orderTwo, ExpectedVersion: 0, Target: fixture.Paid},
		{CommandID: first.CommandID, OrderID: orderOne, ExpectedVersion: 1, Target: fixture.Shipped},
	} {
		if event, err := fixture.ExecuteOrderCommand(ctx, db, conflict); !errors.Is(err, fixture.ErrCommandConflict) || event.EventID != "" {
			t.Fatalf("command ID reuse was not rejected: %v", err)
		}
	}
	ledger, err := fixture.ReadOutbox(ctx, db, orderOne)
	if err != nil || !reflect.DeepEqual(ledger, []fixture.Envelope{paid, shipped}) {
		t.Fatalf("persisted outbox is not the exact ordered per-order projection: %v", err)
	}
	assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Shipped, 2, 2)
	assertFixtureOrderAndCounts(t, ctx, db, orderTwo, fixture.Pending, 0, 0)
}

func TestSyntheticOrderOutboxOrReceiptFailureRollsBackAllWrites(t *testing.T) {
	for _, target := range []string{"order_fixture_outbox", "order_fixture_receipts"} {
		t.Run(target, func(t *testing.T) {
			ctx, db := openOrderFixture(t)
			// This trigger is scoped to this one temporary test connection.
			sql := `CREATE TEMP TRIGGER fail_fixture_write BEFORE INSERT ON ` + target +
				` BEGIN SELECT RAISE(ABORT, 'injected fixture-only failure'); END;`
			if _, err := db.ExecContext(ctx, sql); err != nil {
				t.Fatal(err)
			}
			cmd := fixture.Command{CommandID: "failed-only-once", OrderID: orderOne, ExpectedVersion: 0, Target: fixture.Paid}
			if event, err := fixture.ExecuteOrderCommand(ctx, db, cmd); err == nil || event.EventID != "" || len(event.Payload) != 0 {
				t.Fatal("failed synthetic transaction exposed an event")
			}
			assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Pending, 0, 0)
			if _, err := db.ExecContext(ctx, `DROP TRIGGER temp.fail_fixture_write`); err != nil {
				t.Fatal(err)
			}
			paid := executeOrderFixture(t, ctx, db, cmd)
			assertOrderEnvelope(t, paid, "order-101:1", 1, `{"orderId":"order-101","status":"paid"}`)
			assertFixtureOrderAndCounts(t, ctx, db, orderOne, fixture.Paid, 1, 1)
		})
	}
}

func openOrderFixture(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	ctx, db := openOrderTestDatabase(t, "synthetic-orders.db")
	if err := fixture.Initialize(ctx, db, orderOne, orderTwo); err != nil {
		t.Fatal(err)
	}
	return ctx, db
}

func openOrderTestDatabase(t *testing.T, filename string) (context.Context, *sql.DB) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the approved SQLite driver registration requires non-Android Linux")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	query := url.Values{"mode": {"rwc"}, "_pragma": {"foreign_keys(1)"}}
	dsn := url.URL{Scheme: "file", Path: filepath.Join(t.TempDir(), filename), RawQuery: query.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	return ctx, db
}

func executeOrderFixture(t *testing.T, ctx context.Context, db *sql.DB, cmd fixture.Command) fixture.Envelope {
	t.Helper()
	value, err := fixture.ExecuteOrderCommand(ctx, db, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func assertFixtureOrderAndCounts(t *testing.T, ctx context.Context, db *sql.DB, id string, status fixture.Status, version, records int64) {
	t.Helper()
	state, err := fixture.ReadOrder(ctx, db, id)
	if err != nil || state != (fixture.OrderState{ID: id, Status: status, Version: version}) {
		t.Fatalf("unexpected synthetic order head %+v: %v", state, err)
	}
	var outbox, receipts int64
	query := `SELECT (SELECT count(*) FROM order_fixture_outbox WHERE order_id = ?1),
       (SELECT count(*) FROM order_fixture_receipts WHERE order_id = ?1)`
	if err := db.QueryRowContext(ctx, query, id).Scan(&outbox, &receipts); err != nil || outbox != records || receipts != records {
		t.Fatalf("unexpected persisted synthetic counts outbox=%d receipts=%d, want %d, err=%v", outbox, receipts, records, err)
	}
}

func assertOrderEnvelope(t *testing.T, got fixture.Envelope, id string, sequence int64, payload string) {
	t.Helper()
	if got.OrderID != orderOne || got.EventID != id || got.Sequence != sequence || string(got.Payload) != payload {
		t.Fatal("synthetic metadata or exact closed orderId/status payload differs")
	}
}
