package orderscenario

import (
	"testing"

	fixture "forgeos/forge-core/internal/orderimpact/testdata/ordersynthetic"
)

func TestSyntheticOrderAggregateRejectsInvalidOrStaleTransitions(t *testing.T) {
	for _, case_ := range []struct {
		name    string
		current fixture.Status
		version int64
		expect  int64
		target  fixture.Status
	}{
		{"skip", fixture.Pending, 0, 0, fixture.Shipped},
		{"reverse", fixture.Paid, 1, 1, fixture.Pending},
		{"repeat", fixture.Paid, 1, 1, fixture.Paid},
		{"terminal", fixture.Shipped, 2, 2, fixture.Paid},
		{"stale", fixture.Paid, 1, 0, fixture.Shipped},
		{"unknown", fixture.Pending, 0, 0, "unrecognized"},
	} {
		t.Run(case_.name, func(t *testing.T) {
			order, err := fixture.RestoreOrder("order-101", case_.current, case_.version)
			if err != nil {
				t.Fatal(err)
			}
			before := order.Snapshot()
			if change, err := order.Apply(case_.expect, case_.target); err == nil || change != (fixture.Change{}) || order.Snapshot() != before {
				t.Fatalf("rejected change produced an event or mutated the fixture: %+v, %v", change, err)
			}
		})
	}
}

func TestSyntheticOrderAggregateRejectsInvalidRestoration(t *testing.T) {
	for _, candidate := range []fixture.OrderState{
		{ID: "", Status: fixture.Pending, Version: 0},
		{ID: "order/other", Status: fixture.Pending, Version: 0},
		{ID: "order-101", Status: fixture.Paid, Version: 0},
		{ID: "order-101", Status: fixture.Shipped, Version: 3},
		{ID: "order-101", Status: "not-a-status", Version: 1},
	} {
		if _, err := fixture.RestoreOrder(candidate.ID, candidate.Status, candidate.Version); err == nil {
			t.Fatalf("restored incoherent synthetic order %+v", candidate)
		}
	}
}
