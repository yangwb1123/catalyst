package refactorassessment

import (
	"fmt"
	"strings"
)

func godFileFixtureChildTests(methods []godFileFixtureMethod) string {
	var source strings.Builder
	source.WriteString(godFileFixtureCharacterization)
	source.WriteString("\nfunc fixtureService(log *[]touch) *OrderService {\nreturn NewOrderService(\n")
	for _, dependency := range godFileFixtureDependencies(methods) {
		fmt.Fprintf(&source, "&fakePort{name: %q, log: log},\n", dependency)
	}
	source.WriteString(")\n}\n")
	source.WriteString("\nfunc fixtureWiring(service *OrderService) []wiring {\nreturn []wiring{\n")
	for idx, method := range methods {
		fmt.Fprintf(&source, "{%q, %q, %d, service.%s},\n", method.name, method.dependency, idx+1, method.name)
	}
	source.WriteString("}\n}\n")
	return source.String()
}

const godFileFixturePricingSeam = `package godfile

type pricingSeam struct{ pricing Port }

func (seam pricingSeam) quote(in Input) (Result, error) {
	request, err := fixtureQuoteRequest(in)
	if err != nil {
		return Result{}, err
	}
	observed, err := seam.pricing.Apply(request)
	if err != nil {
		return Result{}, err
	}
	return Result{Operation: request.Operation, Total: request.Amount, Output: observed}, nil
}

func fixtureQuoteRequest(in Input) (Request, error) {
	if in.Order == "" {
		return Request{}, errOrder
	}
	if in.Quantity < 1 || in.Quantity > 10 {
		return Request{}, errQuantity
	}
	return Request{Order: in.Order, Operation: "Quote", Units: in.Quantity, Weight: 8, Amount: in.Quantity * 8}, nil
}

// fixtureFacade retains one entry point; only the synthetic pricing route can switch.
type fixtureFacade struct {
	service *OrderService
	usePricingSeam bool
	selected string
}

func (facade *fixtureFacade) Quote(in Input) (Result, error) {
	if facade.usePricingSeam {
		facade.selected = "pricing-seam"
		return (pricingSeam{pricing: facade.service.pricing}).quote(in)
	}
	facade.selected = "legacy"
	return facade.service.Quote(in)
}
`

const godFileFixtureCharacterization = `package godfile

import (
	"errors"
	"reflect"
	"testing"
)

var errFixturePort = errors.New("synthetic port failure")

type touch struct {
	port string
	request Request
}

type fakePort struct {
	name string
	log *[]touch
}

func (port *fakePort) Apply(request Request) (string, error) {
	*port.log = append(*port.log, touch{port.name, request})
	if request.Order == "fault" {
		return "", errFixturePort
	}
	return port.name + ":" + request.Order, nil
}

type outcome struct {
	result Result
	err error
}

func TestLegacyCharacterization(t *testing.T) {
	var log []touch
	service := fixtureService(&log)
	type operation struct {
		name, port string
		weight int
		run func(Input) (Result, error)
	}
	operations := []operation{
		{"Create", "orders", 1, service.Create},
		{"Quote", "pricing", 8, service.Quote},
		{"Reserve", "inventory", 15, service.Reserve},
		{"Review", "risk", 22, service.Review},
		{"Record", "audit", 29, service.Record},
	}
	var expected []touch
	for _, op := range operations {
		got, err := op.run(Input{"order", 2})
		want := Result{op.name, 2 * op.weight, op.port + ":order"}
		if err != nil || got != want {
			t.Fatalf("%s got %#v/%v, want %#v", op.name, got, err, want)
		}
		expected = append(expected, touch{op.port, Request{"order", op.name, 2, op.weight, 2 * op.weight}})
	}
	if !reflect.DeepEqual(log, expected) {
		t.Fatalf("ordered role effects got %#v, want %#v", log, expected)
	}
	for _, op := range operations {
		checkFixtureOperationRejection(t, op.name, op.port, op.weight, op.run, &log)
	}
	checkAllFixtureWiring(t, service, &log)
	checkQuoteBehavior(t, &fixtureFacade{service: service}, &log, "legacy")
}

func checkFixtureOperationRejection(t *testing.T, name, port string, weight int, run func(Input) (Result, error), log *[]touch) {
	t.Helper()
	*log = nil
	for _, rejected := range []struct { input Input; want error }{
		{Input{"", 1}, errOrder},
		{Input{"order", 0}, errQuantity},
		{Input{"order", 11}, errQuantity},
	} {
		got, err := run(rejected.input)
		if got != (Result{}) || err != rejected.want || len(*log) != 0 {
			t.Fatalf("%s rejection got %#v/%v and effects %#v, want %v and none", name, got, err, *log, rejected.want)
		}
	}
	got, err := run(Input{"fault", 3})
	want := []touch{{port, Request{"fault", name, 3, weight, 3 * weight}}}
	if got != (Result{}) || err != errFixturePort || !reflect.DeepEqual(*log, want) {
		t.Fatalf("%s port failure got %#v/%v and effects %#v, want exactly %#v", name, got, err, *log, want)
	}
}

type wiring struct {
	name, port string
	weight int
	invoke func(Input) (Result, error)
}

// The wiring smoke exercises the generated inventory; the representative
// examples above are the independently authored characterization expectations.
func checkAllFixtureWiring(t *testing.T, service *OrderService, log *[]touch) {
	t.Helper()
	*log = nil
	ports := map[string]bool{}
	all := fixtureWiring(service)
	for _, operation := range all {
		prior := len(*log)
		got, err := operation.invoke(Input{"probe", 1})
		want := Result{operation.name, operation.weight, operation.port + ":probe"}
		expected := touch{operation.port, Request{"probe", operation.name, 1, operation.weight, operation.weight}}
		if err != nil || got != want || len(*log) != prior + 1 || (*log)[prior] != expected {
			t.Fatalf("unexpected synthetic wiring for %s: %#v/%v; observed effects %#v", operation.name, got, err, *log)
		}
		ports[operation.port] = true
	}
	if len(all) != 35 || len(ports) != 18 {
		t.Fatalf("exercised %d operations across %d ports; want 35 across 18", len(all), len(ports))
	}
}

func TestPricingSeamPreservesFacade(t *testing.T) {
	var log []touch
	facade := &fixtureFacade{service: fixtureService(&log)}
	checkQuoteBehavior(t, facade, &log, "legacy")
	facade.usePricingSeam = true
	checkQuoteBehavior(t, facade, &log, "pricing-seam")
}

func TestPricingSeamRollback(t *testing.T) {
	var log []touch
	facade := &fixtureFacade{service: fixtureService(&log)}
	checkQuoteBehavior(t, facade, &log, "legacy")
	facade.usePricingSeam = true
	checkQuoteBehavior(t, facade, &log, "pricing-seam")
	facade.usePricingSeam = false
	checkQuoteBehavior(t, facade, &log, "legacy")
}

func checkQuoteBehavior(t *testing.T, facade *fixtureFacade, log *[]touch, selected string) {
	t.Helper()
	*log = nil
	inputs := []Input{{"order", 2}, {"", 1}, {"order", 0}, {"order", 11}, {"fault", 3}, {"last", 10}}
	expected := []outcome{
		{result: Result{"Quote", 16, "pricing:order"}},
		{err: errOrder}, {err: errQuantity}, {err: errQuantity}, {err: errFixturePort},
		{result: Result{"Quote", 80, "pricing:last"}},
	}
	for idx, in := range inputs {
		got, err := facade.Quote(in)
		if got != expected[idx].result || err != expected[idx].err || facade.selected != selected {
			t.Fatalf("case %d got %#v/%v via %q, want %#v via %q", idx, got, err, facade.selected, expected[idx], selected)
		}
	}
	effects := []touch{
		{"pricing", Request{"order", "Quote", 2, 8, 16}},
		{"pricing", Request{"fault", "Quote", 3, 8, 24}},
		{"pricing", Request{"last", "Quote", 10, 8, 80}},
	}
	if !reflect.DeepEqual(*log, effects) {
		t.Fatalf("%s ordered effects got %#v, want %#v", selected, *log, effects)
	}
}
`
