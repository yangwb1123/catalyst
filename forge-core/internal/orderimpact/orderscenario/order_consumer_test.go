package orderscenario

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"reflect"
	"slices"
	"testing"

	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

func TestSyntheticOrderDispatchUsesOnlyDeclaredConsumersAndReplays(t *testing.T) {
	roles := selectedOrderFixtureReceivers(t)
	publisherContext, publisher := openOrderFixture(t)
	ledger := writeAndReadOrderFixtureOutbox(t, publisherContext, publisher)
	ctx, consumer := openOrderConsumerFixture(t)
	replayContext, replay := openOrderConsumerFixture(t)
	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			assertOrderConsumerDenials(t, ctx, consumer, role, ledger)
			processOrderFixtureEvents(t, ctx, consumer, role, ledger)
			assertOrderFixtureConsumerReceipt(t, ctx, consumer, role, ledger)
			processOrderFixtureEvents(t, replayContext, replay, role, ledger)
			if !reflect.DeepEqual(readOrderFixtureConsumer(t, ctx, consumer, role, orderOne),
				readOrderFixtureConsumer(t, replayContext, replay, role, orderOne)) {
				t.Fatal("independent empty projection did not replay the exact persisted consumer observations")
			}
		})
	}
	assertFixtureAuditNotDispatched(t, ctx, consumer, ledger[0])
	assertFixtureOrderAndCounts(t, publisherContext, publisher, orderOne, fixture.Shipped, 2, 2)
	assertSeparatedOrderConsumerPositions(t, publisherContext, publisher, ctx, consumer)
}

func TestSyntheticOrderConsumerFailureDoesNotAdvancePosition(t *testing.T) {
	pubCtx, publisher := openOrderFixture(t)
	ledger := writeAndReadOrderFixtureOutbox(t, pubCtx, publisher)
	ctx, consumer := openOrderConsumerFixture(t)
	const failWrite = `CREATE TEMP TRIGGER fail_fixture_consumer BEFORE INSERT ON order_fixture_consumer_observations
        BEGIN SELECT RAISE(ABORT, 'synthetic observation write failure'); END;`
	if _, err := consumer.ExecContext(ctx, failWrite); err != nil {
		t.Fatal(err)
	}
	if result, err := fixture.DeliverOrderEvent(ctx, consumer, "payment", ledger[0]); result != "" || err == nil {
		t.Fatal("injected failure unexpectedly produced a consumer observation")
	}
	if len(readOrderFixtureConsumer(t, ctx, consumer, "payment", orderOne)) != 0 {
		t.Fatal("failed observation changed the fixture projection")
	}
	if _, err := consumer.ExecContext(ctx, `DROP TRIGGER temp.fail_fixture_consumer`); err != nil {
		t.Fatal(err)
	}
	if result, err := fixture.DeliverOrderEvent(ctx, consumer, "payment", ledger[1]); result != "" || !errors.Is(err, fixture.ErrConsumerGap) {
		t.Fatalf("an event after a failed observation was not treated as a gap: %v", err)
	}
	processOrderFixtureEvents(t, ctx, consumer, "payment", ledger)
	assertOrderFixtureConsumerReceipt(t, ctx, consumer, "payment", ledger)
}

func selectedOrderFixtureReceivers(t *testing.T) []string {
	t.Helper()
	capture := captureOrderRuleAndTopology(t)
	_, topology := orderSourceBuildTopology(t, capture.topology)
	assertOrderSourceTopology(t, capture, topology)
	var roles []string
	for _, role := range topology.ConsumerBindings {
		if role.Status == "declared_match" && role.Binding != nil && role.Receiver != nil {
			roles = append(roles, role.Role)
		}
	}
	if !slices.Equal(roles, []string{"inventory", "payment"}) {
		t.Fatalf("unexpected declared synthetic receivers: %v", roles)
	}
	return roles
}

func writeAndReadOrderFixtureOutbox(t *testing.T, ctx context.Context, publisher *sql.DB) []fixture.Envelope {
	t.Helper()
	first := executeOrderFixture(t, ctx, publisher, fixture.Command{
		CommandID: "publisher-pay", OrderID: orderOne, ExpectedVersion: 0, Target: fixture.Paid,
	})
	second := executeOrderFixture(t, ctx, publisher, fixture.Command{
		CommandID: "publisher-ship", OrderID: orderOne, ExpectedVersion: 1, Target: fixture.Shipped,
	})
	ledger, err := fixture.ReadOutbox(ctx, publisher, orderOne)
	if err != nil || !reflect.DeepEqual(ledger, []fixture.Envelope{first, second}) {
		t.Fatalf("consumer input did not come from the exact persistent publisher outbox: %v", err)
	}
	return ledger
}

func openOrderConsumerFixture(t *testing.T) (context.Context, *sql.DB) {
	t.Helper()
	ctx, db := openOrderTestDatabase(t, "synthetic-order-projections.db")
	if err := fixture.InitializeConsumers(ctx, db); err != nil {
		t.Fatal(err)
	}
	return ctx, db
}

func processOrderFixtureEvents(t *testing.T, ctx context.Context, db *sql.DB, role string, ledger []fixture.Envelope) {
	t.Helper()
	for _, event := range ledger {
		if result, err := fixture.DeliverOrderEvent(ctx, db, role, event); err != nil || result != "applied" {
			t.Fatalf("synthetic consumer %s did not apply event %s once: %v", role, event.EventID, err)
		}
	}
}

func readOrderFixtureConsumer(t *testing.T, ctx context.Context, db *sql.DB, role, id string) []fixture.ConsumerObservation {
	t.Helper()
	rows, err := fixture.ReadConsumerObservations(ctx, db, role, id)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func assertOrderConsumerDenials(t *testing.T, ctx context.Context, db *sql.DB, role string, ledger []fixture.Envelope) {
	t.Helper()
	result, err := fixture.DeliverOrderEvent(ctx, db, role, ledger[1])
	if result != "" || !errors.Is(err, fixture.ErrConsumerGap) {
		t.Fatalf("synthetic projection admitted a valid event before its predecessor: %v", err)
	}
	wrong := ledger[0]
	wrong.Payload = bytes.Replace(wrong.Payload, []byte(`"paid"`), []byte(`"void"`), 1)
	if len(wrong.Payload) != len(ledger[0].Payload) || bytes.Equal(wrong.Payload, ledger[0].Payload) {
		t.Fatal("counterexample must supply same-size tampered event data")
	}
	result, err = fixture.DeliverOrderEvent(ctx, db, role, wrong)
	if result != "" || !errors.Is(err, fixture.ErrConsumerEnvelope) || len(readOrderFixtureConsumer(t, ctx, db, role, orderOne)) != 0 {
		t.Fatalf("invalid fixture envelope changed the consumer: %v", err)
	}
}
