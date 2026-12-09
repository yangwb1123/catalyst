package refactorassessment

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

var metricTestSelector = Selector{Constructor: "NewOrderService", Receiver: "OrderService"}

const tinyMetricsSource = `package orders
import (
	z "strings"
	_ "bytes"
)
type Port int
type OrderService struct{ alpha, beta, spare Port }
type Other struct{ spare Port }
func NewOrderService(beta, spare, alpha Port) *OrderService {
	return &OrderService{beta: beta, spare: spare, alpha: alpha}
}

//line not-the-captured-path.go:777
func (r *OrderService) Zebra(in []int, c <-chan int) {
	if r.alpha > 0 && r.alpha < 10 { r.beta = r.alpha }
	for _, n := range in { _ = n }
	for i := 0; i < 2; i++ { _ = i }
	switch r.alpha { case 1, 2: default: }
	select { case <-c: default: }
	func() { if z.Contains("r.spare", "spare") { _ = r.alpha } }()
	func(r Other) { _ = r.spare }(Other{})
	{ r := Other{}; _ = r.spare }
	alias := r; _ = alias.spare
}
func (r OrderService) Alpha() Port { return r.alpha }
func (r *OrderService) Empty() {}
func (OrderService) Unnamed() {}
func (r Other) Unrelated() { _ = r.spare }
`

func TestProjectMetricsUsesExactReceiverAndSourceSpans(t *testing.T) {
	raw := []byte(strings.ReplaceAll(tinyMetricsSource, "\n", "\r\n"))
	got, err := projectMetrics(raw, metricTestSelector)
	if err != nil || got == nil {
		t.Fatalf("projectMetrics: %#v, %v", got, err)
	}
	if got.PhysicalLines != strings.Count(tinyMetricsSource, "\n") || !slices.Equal(got.ImportPaths, []string{"bytes", "strings"}) {
		t.Fatalf("file metrics: %#v", got)
	}
	if got.BranchCountProxy != 7 || got.MethodPairCount != 6 || got.SharedDependencyPairCount != 1 {
		t.Fatalf("wrong proxy counts: %#v", got)
	}
	if len(got.ConstructorSlots) != 3 || len(got.Methods) != 4 {
		t.Fatalf("wrong declaration counts: %#v", got)
	}
	checkMetricSpan(t, raw, got.ReceiverDefinition, "OrderService struct")
	checkMetricSpan(t, raw, got.ConstructorDefinition, "func NewOrderService(")
	for i, want := range []string{"alpha", "beta", "spare"} {
		slot := got.ConstructorSlots[i]
		if slot.Name != want || slot.Type != "Port" {
			t.Fatalf("slot %d: %#v", i, slot)
		}
		checkMetricSpan(t, raw, slot.Definition, want+": "+want)
	}
	for i, want := range []string{"Alpha", "Empty", "Unnamed", "Zebra"} {
		method := got.Methods[i]
		if method.Name != want || !slices.Equal(method.Dependencies, [][]string{{"alpha"}, {}, {}, {"alpha", "beta"}}[i]) {
			t.Fatalf("method %d: %#v", i, method)
		}
		body := checkMetricSpan(t, raw, method.Definition, "func (")
		if !bytes.Contains(body, []byte(" "+want+"(")) || body[len(body)-1] != '}' {
			t.Fatalf("span does not cover %s method definition", want)
		}
	}
}

func checkMetricSpan(t *testing.T, src []byte, span sourceSpan, prefix string) []byte {
	t.Helper()
	if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(src) {
		t.Fatalf("invalid span: %#v", span)
	}
	part := src[span.StartByte:span.EndByte]
	if !bytes.HasPrefix(part, []byte(prefix)) {
		t.Fatalf("span %#v should start with %q, got %q", span, prefix, part)
	}
	return part
}

func TestProjectMetricsRejectsUnsupportedShapesWithoutPartialEvidence(t *testing.T) {
	for _, test := range []struct{ from, to string }{
		{"beta: beta", "beta: alpha"},
		{"beta: beta", "beta"},
		{"beta: beta", "alpha: alpha"},
		{"return &OrderService{", "_ = alpha; return &OrderService{"},
		{"alpha, beta, spare Port }", "alpha, beta Port; spare int }"},
		{"alpha, beta, spare Port }", "alpha, beta Port; spare *Port }"},
		{"func (r *OrderService) Empty() {}", "func (r *OrderService) Alpha() {}"},
		{"func (r *OrderService) Empty() {}", "func (r *OrderService) Empty()"},
	} {
		t.Run(test.to, func(t *testing.T) {
			raw := []byte(strings.Replace(tinyMetricsSource, test.from, test.to, 1))
			got, err := projectMetrics(raw, metricTestSelector)
			if got != nil || err != nil {
				t.Fatalf("want unsupported shape without evidence; got %#v, %v", got, err)
			}
		})
	}
}

func TestProjectMetricsIncludesParenthesizedAndLocalAliasReceivers(t *testing.T) {
	raw := []byte(tinyMetricsSource + `
type OrderAlias = (OrderService)
type OrderPointer = (*OrderAlias)
type OtherGeneric[T any] struct{}
func (r (*OrderService)) Paren() Port { return (*r).alpha }
func (r *OrderAlias) Alias() Port { return (r).beta }
func (r OrderPointer) AliasPointer() Port { return r.spare }
func (r *OtherGeneric[T]) GenericOther() {}
`)
	got, err := projectMetrics(raw, metricTestSelector)
	if err != nil || got == nil || len(got.Methods) != 7 {
		t.Fatalf("want all seven selected method declarations, got %#v, %v", got, err)
	}
	want := map[string]string{"Alias": "beta", "AliasPointer": "spare", "Paren": "alpha"}
	for _, method := range got.Methods {
		if dependency, ok := want[method.Name]; ok {
			if !slices.Equal(method.Dependencies, []string{dependency}) {
				t.Fatalf("method %q did not retain its direct slot reference", method.Name)
			}
			checkMetricSpan(t, raw, method.Definition, "func (r ")
			delete(want, method.Name)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing legal aliases or parenthesized receivers: %v", want)
	}
}

func TestProjectMetricsRefusesUnresolvedReceiverInsteadOfCountingPartialInventory(t *testing.T) {
	for _, suffix := range []string{
		"func (r *OtherFileAlias) MaybeSelected() {}",
		"type CrossFile = OtherFileAlias\nfunc (r CrossFile) MaybeSelected() {}",
		"type Alias = OtherAlias\ntype OtherAlias = Alias\nfunc (r Alias) Invalid() {}",
		"type Alias[T any] = OrderService\nfunc (r Alias[int]) Invalid() {}",
		"func (r *OrderService[T]) InvalidConcreteInstantiation() {}",
		"type Generic[T any] struct{}\nfunc (r Generic) InvalidMissingTypeParameters() {}",
	} {
		got, err := projectMetrics([]byte(tinyMetricsSource+suffix+"\n"), metricTestSelector)
		if err != nil || got != nil {
			t.Fatalf("unproved receiver %q should not yield partial metrics: %#v, %v", suffix, got, err)
		}
	}
}

func TestProjectMetricsChecksLexicalBoundsAndSyntax(t *testing.T) {
	for _, test := range []struct {
		name, raw string
		want      error
	}{
		{"oversize", strings.Repeat(" ", maxMetricSourceBytes+1), errMetricBounds},
		{"tokens", "package p\n" + strings.Repeat("var _ = 1\n", maxMetricTokens/4), errMetricBounds},
		{"nesting", "package p\nvar _ = " + strings.Repeat("(", maxMetricNesting+1), errMetricBounds},
		{"unknown token", "package p\nvar _ = @\n", errMetricSyntax},
		{"invalid syntax", "package p\nvar = 1\n", errMetricSyntax},
		{"invalid UTF-8", "package p\n//\xff\n", errMetricSyntax},
		{"escaped bidi control in import", strings.Replace(tinyMetricsSource, "bytes", `example.test/\u202e`, 1), errMetricSyntax},
		{"escaped line separator in import", strings.Replace(tinyMetricsSource, "bytes", `example.test/\u2028`, 1), errMetricSyntax},
		{"long import", strings.Replace(tinyMetricsSource, "bytes", strings.Repeat("p", maxMetricImportBytes+1), 1), errMetricBounds},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := projectMetrics([]byte(test.raw), metricTestSelector)
			if got != nil || !errors.Is(err, test.want) {
				t.Fatalf("want %v, got %#v, %v", test.want, got, err)
			}
		})
	}
}

func TestProjectMetricsChecksDeclarationBounds(t *testing.T) {
	var methods, names, imports strings.Builder
	for i := 0; i <= maxMetricMethods; i++ {
		fmt.Fprintf(&methods, "func (*OrderService) Method%d() {}\n", i)
	}
	for i := 0; i <= maxMetricSlots; i++ {
		fmt.Fprintf(&names, "p%d,", i)
	}
	for i := 0; i <= maxMetricImports; i++ {
		fmt.Fprintf(&imports, "import _ \"pkg%d\"\n", i)
	}
	for _, source := range []string{
		tinyMetricsSource + methods.String(),
		strings.Replace(tinyMetricsSource, "beta, spare, alpha", strings.TrimSuffix(names.String(), ","), 1),
		strings.Replace(tinyMetricsSource, "package orders\n", "package orders\n"+imports.String(), 1),
	} {
		if got, err := projectMetrics([]byte(source), metricTestSelector); got != nil || !errors.Is(err, errMetricBounds) {
			t.Fatalf("want declaration bounds error, got %#v, %v", got, err)
		}
	}
}

func TestPhysicalMetricLinesCountsLFWithoutTrailingEmptySegment(t *testing.T) {
	for _, test := range []struct {
		source string
		lines  int
	}{{"", 0}, {"a", 1}, {"a\n", 1}, {"a\n\n", 2}, {"a\r\nb", 2}, {"a\rb", 1}} {
		if got := physicalMetricLines([]byte(test.source)); got != test.lines {
			t.Errorf("physical lines for %q: got %d, want %d", test.source, got, test.lines)
		}
	}
}
