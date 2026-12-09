package ordertransitionlexical

import (
	"slices"
	"strings"
	"testing"
)

const transitionASTFixture = `package fixture

// 状态源数据
type Status string
const Shipped Status = "shipped"
const Pending Status = "pending"
const Paid Status = "paid"

type Order struct {
	id string
	status Status
}

//line different.go:23
func AllowsOrderTransition(current, requested Status) bool {
	switch current {
	case Pending:
		return requested == Paid
	case Paid:
		return requested == Shipped
	default:
		return false
	}
}
`

func transitionASTSelector() Selector {
	return Selector{AggregateType: "Order", Function: "AllowsOrderTransition", StateField: "status", StatusType: "Status"}
}

func TestTransitionASTBindsPhysicalByteSpans(t *testing.T) {
	raw := []byte(transitionASTFixture)
	got, err := parseTransitionRule(raw, transitionASTSelector())
	if err != nil || got == nil {
		t.Fatalf("explicit rule was not observed: %v", err)
	}
	assertTransitionSpanBytes(t, raw, got.AggregateDefinition, "Order")
	assertTransitionSpanBytes(t, raw, got.FunctionDefinition, "AllowsOrderTransition")
	assertTransitionSpanBytes(t, raw, got.StateFieldDefinition, "status")
	assertTransitionSpanBytes(t, raw, got.DefaultDeny, "false")
	var values []string
	for _, state := range got.States {
		values = append(values, state.Value)
		assertTransitionSpanBytes(t, raw, state.Definition, state.Constant)
		assertTransitionSpanBytes(t, raw, state.Literal, `"`+state.Value+`"`)
	}
	if !slices.Equal(values, []string{"paid", "pending", "shipped"}) {
		t.Fatalf("unexpected canonical states %v", values)
	}
	assertTransitionASTCases(t, raw, got.Transitions)
}

func assertTransitionASTCases(t *testing.T, raw []byte, entries []transitionFact) {
	t.Helper()
	wantStates := [][2]string{{"paid", "shipped"}, {"pending", "paid"}}
	wantTokens := [][2]string{{"Paid", "Shipped"}, {"Pending", "Paid"}}
	if len(entries) != len(wantStates) {
		t.Fatalf("unexpected transition count %d", len(entries))
	}
	for i, fact := range entries {
		if [2]string{fact.From, fact.To} != wantStates[i] {
			t.Fatalf("unexpected canonical transition %q -> %q", fact.From, fact.To)
		}
		assertTransitionSpanBytes(t, raw, fact.FromUse, wantTokens[i][0])
		assertTransitionSpanBytes(t, raw, fact.ToUse, wantTokens[i][1])
		assertTransitionSpanBytes(t, raw, fact.ReturnExpression, "requested == "+wantTokens[i][1])
	}
}

func assertTransitionSpanBytes(t *testing.T, raw []byte, span sourceSpan, want string) {
	t.Helper()
	if span.StartByte < 0 || span.StartByte >= span.EndByte || span.EndByte > len(raw) || string(raw[span.StartByte:span.EndByte]) != want {
		t.Fatalf("%+v does not address the exact bytes for %q", span, want)
	}
}

func TestTransitionASTUnsupportedRulesProduceNoPartialFacts(t *testing.T) {
	for _, item := range []struct{ name, from, to string }{
		{"aliased-status", "type Status string", "type Status = string"},
		{"generic-status", "type Status string", "type Status[T any] string"},
		{"aliased-aggregate", "type Order struct", "type Order = struct"},
		{"grouped-state", `const Paid Status = "paid"`, `const (Paid Status = "paid")`},
		{"duplicate-state", `const Paid Status = "paid"`, `const Paid Status = "shipped"`},
		{"duplicate-binding", `const Paid Status = "paid"`, "const Paid Status = \"paid\"\nvar Paid Status"},
		{"blank-state", `const Paid Status = "paid"`, "const Paid Status = \"paid\"\nconst _ Status = \"blank\""},
		{"shadowed-state", `const Paid Status = "paid"`, "const Paid Status = \"paid\"\nconst requested Status = \"other\""},
		{"expression", `const Paid Status = "paid"`, `const Paid Status = "pa" + "id"`},
		{"escaped-literal", `const Paid Status = "paid"`, `const Paid Status = "pa\x69d"`},
		{"field-alias", "status Status", "status string"},
		{"extra-field", "status Status", "status, alternate Status"},
		{"imported-file", "package fixture", "package fixture\nimport \"strings\""},
		{"shadowed-false", "type Status string", "const false = true\ntype Status string"},
		{"shadowed-string", "type Status string", "type string int\ntype Status string"},
		{"shadowed-bool", "type Status string", "type bool string\ntype Status string"},
		{"dynamic-guard", "return requested == Paid", "return true && requested == Paid"},
		{"parameter-alias", "current, requested Status", "other, requested Status"},
		{"combined-case", "case Pending:", "case Pending, Paid:"},
		{"duplicate-case", "case Paid:", "case Pending:"},
		{"unknown-target", "requested == Paid", "requested == Missing"},
		{"wrong-default", "return false", "return true"},
		{"missing-default", "default:\n\t\treturn false", ""},
	} {
		t.Run(item.name, func(t *testing.T) {
			raw := strings.Replace(transitionASTFixture, item.from, item.to, 1)
			if raw == transitionASTFixture {
				t.Fatal("negative did not change the source")
			}
			got, err := parseTransitionRule([]byte(raw), transitionASTSelector())
			if err != nil || got != nil {
				t.Fatalf("unsupported syntax emitted a rule or failed syntax parse: %v %+v", err, got)
			}
		})
	}
}

func TestTransitionASTSyntaxErrorIsNotMissingRule(t *testing.T) {
	broken := strings.Replace(transitionASTFixture, "switch current {", "switch current !!! {", 1)
	if got, err := parseTransitionRule([]byte(broken), transitionASTSelector()); err == nil || got != nil {
		t.Fatalf("malformed Go should distinguish error from missing lexical rule: %v %+v", err, got)
	}
	if got, err := parseTransitionRule([]byte("package fixture\n"), transitionASTSelector()); err != nil || got != nil {
		t.Fatalf("valid file without selected transition should be unobserved: %v %+v", err, got)
	}
}
