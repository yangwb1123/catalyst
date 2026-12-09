package refactorassessment

import (
	"bytes"
	"fmt"
	"go/format"
	"slices"
	"strings"
)

type godFileFixtureMethod struct {
	name, dependency, responsibility string
}

const godFileFixtureLines = 1200

func godFileFixtureInventory() []godFileFixtureMethod {
	return []godFileFixtureMethod{
		{"Create", "orders", "lifecycle"}, {"Confirm", "versions", "lifecycle"},
		{"Cancel", "customers", "lifecycle"}, {"Complete", "orders", "lifecycle"},
		{"Reopen", "versions", "lifecycle"}, {"Load", "orders", "lifecycle"},
		{"Summarize", "customers", "lifecycle"},
		{"Quote", "pricing", "pricing"}, {"Reprice", "pricing", "pricing"},
		{"CalculateTax", "taxes", "pricing"}, {"Discount", "discounts", "pricing"},
		{"Fee", "fees", "pricing"}, {"Forecast", "pricing", "pricing"},
		{"Cap", "taxes", "pricing"},
		{"Reserve", "inventory", "fulfillment"}, {"Pack", "packing", "fulfillment"},
		{"Dispatch", "transport", "fulfillment"}, {"Track", "tracking", "fulfillment"},
		{"Deliver", "transport", "fulfillment"}, {"Return", "returns", "fulfillment"},
		{"Release", "inventory", "fulfillment"},
		{"Review", "risk", "risk"}, {"Screen", "fraud", "risk"},
		{"Verify", "limits", "risk"}, {"CheckLimit", "limits", "risk"},
		{"Inspect", "risk", "risk"}, {"Flag", "fraud", "risk"}, {"Clear", "risk", "risk"},
		{"Record", "audit", "audit"}, {"Notify", "notifications", "audit"},
		{"Archive", "archive", "audit"}, {"Export", "archive", "audit"},
		{"Trace", "audit", "audit"}, {"Reconcile", "audit", "audit"},
		{"Report", "notifications", "audit"},
	}
}

func godFileFixtureDependencies(methods []godFileFixtureMethod) []string {
	var dependencies []string
	for _, method := range methods {
		if !slices.Contains(dependencies, method.dependency) {
			dependencies = append(dependencies, method.dependency)
		}
	}
	slices.Sort(dependencies)
	return dependencies
}

func godFileFixtureSource() ([]byte, []godFileFixtureMethod) {
	methods := godFileFixtureInventory()
	var source strings.Builder
	source.WriteString(godFileFixtureTypes)
	writeGodFileFixtureService(&source, godFileFixtureDependencies(methods))
	for idx, method := range methods {
		fmt.Fprintf(&source, godFileFixtureOperation, method.name, idx+1, method.dependency)
	}
	formatted, err := format.Source([]byte(source.String()))
	if err != nil {
		panic(fmt.Errorf("format synthetic OrderService: %w", err))
	}
	padding := godFileFixtureLines - bytes.Count(formatted, []byte("\n"))
	if padding < 0 {
		panic("synthetic OrderService outgrew its physical-line target")
	}
	// The case study measures physical lines. Padding carries no semantic evidence.
	return append(formatted, bytes.Repeat([]byte("\n"), padding)...), methods
}

func writeGodFileFixtureService(source *strings.Builder, dependencies []string) {
	source.WriteString("type OrderService struct {\n")
	var params []string
	for _, dependency := range dependencies {
		fmt.Fprintf(source, "%s Port\n", dependency)
		params = append(params, dependency+" Port")
	}
	fmt.Fprintf(source, "}\n\nfunc NewOrderService(%s) *OrderService {\n", strings.Join(params, ", "))
	source.WriteString("return &OrderService{\n")
	for _, dependency := range dependencies {
		fmt.Fprintf(source, "%s: %s,\n", dependency, dependency)
	}
	source.WriteString("}\n}\n")
}

const godFileFixtureTypes = `package godfile

import "errors"

var errOrder = errors.New("missing fixture order")
var errQuantity = errors.New("invalid fixture quantity")

type Input struct {
	Order string
	Quantity int
}

type Request struct {
	Order string
	Operation string
	Units int
	Weight int
	Amount int
}

type Result struct {
	Operation string
	Total int
	Output string
}

type Port interface {
	Apply(Request) (string, error)
}

`

const godFileFixtureOperation = `
func (service *OrderService) %[1]s(in Input) (Result, error) {
	const operation = "%[1]s"
	const weight = %[2]d

	if in.Order == "" {
		return Result{}, errOrder
	}
	if in.Quantity < 1 || in.Quantity > 10 {
		return Result{}, errQuantity
	}

	request := Request{
		Order: in.Order,
		Operation: operation,
		Units: in.Quantity,
		Weight: weight,
		Amount: in.Quantity * weight,
	}
	observed, err := service.%[3]s.Apply(request)
	if err != nil {
		return Result{}, err
	}

	return Result{
		Operation: operation,
		Total: request.Amount,
		Output: observed,
	}, nil
}
`
