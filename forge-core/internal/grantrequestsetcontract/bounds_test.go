package grantrequestsetcontract

import (
	"bytes"
	"math"
	"reflect"
	"testing"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

func TestAggregateBudgetRequiresExactComponentSum(t *testing.T) {
	value, _ := golden(t)
	if err := validateAggregate(value); err != nil {
		t.Fatalf("baseline: %v", err)
	}
	typeOf := reflect.TypeOf(value.AggregateBudget)
	for index := 0; index < typeOf.NumField(); index++ {
		name := typeOf.Field(index).Name
		t.Run(name, func(t *testing.T) {
			changed := cloneSet(t, value)
			field := reflect.ValueOf(&changed.AggregateBudget).Elem().Field(index)
			field.SetInt(field.Int() + 1)
			if err := validateAggregate(changed); err == nil {
				t.Fatal("aggregate budget drift was accepted")
			}
		})
	}
}

func TestEveryBudgetComponentRejectsInt64Overflow(t *testing.T) {
	typeOf := reflect.TypeOf(kd.Budget{})
	for index := 0; index < typeOf.NumField(); index++ {
		t.Run(typeOf.Field(index).Name, func(t *testing.T) {
			var left, right kd.Budget
			reflect.ValueOf(&left).Elem().Field(index).SetInt(math.MaxInt64)
			reflect.ValueOf(&right).Elem().Field(index).SetInt(1)
			if _, err := addBudget(left, right); err == nil {
				t.Fatal("signed overflow was accepted")
			}
		})
	}
}

func TestEveryAggregateComponentHasFrozenGlobalCeiling(t *testing.T) {
	typeOf := reflect.TypeOf(budgetLimits)
	limits := reflect.ValueOf(budgetLimits)
	for index := 0; index < typeOf.NumField(); index++ {
		t.Run(typeOf.Field(index).Name, func(t *testing.T) {
			entries := make([]Entry, 1)
			budget := &entries[0].ProposalBoundGrantRequest.Budget
			budget.MaxCalls, budget.TimeoutMS = 1, 1
			reflect.ValueOf(budget).Elem().Field(index).SetInt(limits.Field(index).Int() + 1)
			if _, err := checkedBudgetSum(entries); err == nil {
				t.Fatal("global aggregate ceiling was exceeded")
			}
		})
	}
}

func TestRequestSetWindowKeyAndIdentityBounds(t *testing.T) {
	value, _ := golden(t)
	mutations := []struct {
		name   string
		mutate func(*GrantRequestSet)
	}{
		{"negative start", func(v *GrantRequestSet) { v.RequestedAtUnixMS = -1 }},
		{"unordered", func(v *GrantRequestSet) { v.ExpiresAtUnixMS = v.RequestedAtUnixMS }},
		{"too long", func(v *GrantRequestSet) { v.ExpiresAtUnixMS = v.RequestedAtUnixMS + maxValidityMS + 1 }},
		{"short key", func(v *GrantRequestSet) { v.IdempotencyKey = "short" }},
		{"open key", func(v *GrantRequestSet) { v.IdempotencyKey = "grant request set invalid" }},
		{"bad digest", func(v *GrantRequestSet) { v.RequestSetSHA256 = "A" + v.RequestSetSHA256[1:] }},
		{"bad id", func(v *GrantRequestSet) { v.RequestSetID = "request-set-" + v.RequestSetSHA256 }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := cloneSet(t, value)
			mutation.mutate(changed)
			if err := validateSetLocal(changed, false); err == nil {
				t.Fatal("request-set bound mutation was accepted")
			}
		})
	}
}

func TestEntryCardinalityBounds(t *testing.T) {
	value, _ := golden(t)
	empty := cloneSet(t, value)
	empty.Entries = nil
	if _, err := validateEntries(empty); err == nil {
		t.Fatal("empty entry set was accepted")
	}
	over := cloneSet(t, value)
	over.Entries = make([]Entry, maxEntries+1)
	for index := range over.Entries {
		over.Entries[index] = value.Entries[0]
	}
	if _, err := validateEntries(over); err == nil {
		t.Fatal("oversized entry set was accepted")
	}
}

func TestRequestedActionMustRemainExactCanonicalObject(t *testing.T) {
	value, _ := golden(t)
	action := append([]byte(nil), value.Entries[0].RequestedAction...)
	action = append(action, ' ')
	if _, err := validateAction(action); err == nil {
		t.Fatal("non-canonical action was accepted")
	}
	if _, err := validateAction([]byte(`[]`)); err == nil {
		t.Fatal("non-object action was accepted")
	}
}

func TestSealAndDecodeIsolateCallerMutation(t *testing.T) {
	value, raw := golden(t)
	blank := cloneSet(t, value)
	blank.RequestSetID, blank.RequestSetSHA256 = "", ""
	sealed, err := SealRequestSet(blank)
	if err != nil {
		t.Fatal(err)
	}
	want, err := CanonicalJSON(sealed)
	if err != nil {
		t.Fatal(err)
	}
	blank.Entries[0].RequestedAction[0] = '['
	blank.GrantRelationMatrix[0].RequestRole = "drift"
	got, err := CanonicalJSON(sealed)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("sealed value aliases caller input: %v", err)
	}
	decoded, err := DecodeRequestSet(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw[0] = '['
	got, err = CanonicalJSON(decoded)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("decoded value aliases caller bytes: %v", err)
	}
}
