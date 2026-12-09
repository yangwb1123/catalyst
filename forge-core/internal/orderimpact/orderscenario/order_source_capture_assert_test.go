package orderscenario

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strconv"
	"strings"
	"testing"

	"forgeos/forge-core/internal/apicontractlexical"
	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/ordertransitionlexical"
	"forgeos/forge-core/internal/sourceevidence"
)

type orderSourceRuleReport struct {
	APIVersion            string                          `json:"api_version"`
	Atomic                *bool                           `json:"atomic"`
	Authorization         string                          `json:"authorization"`
	Capture               sourceevidence.Anchor           `json:"capture"`
	FreshnessStatus       string                          `json:"freshness_status"`
	OrderExecutionStatus  string                          `json:"order_execution_status"`
	RequiresInvestigation bool                            `json:"requires_investigation"`
	Rule                  *orderSourceRule                `json:"rule"`
	Scope                 string                          `json:"scope"`
	Selected              ordertransitionlexical.Selector `json:"selected"`
	Source                struct {
		Bytes         int64  `json:"bytes"`
		ContentSHA256 string `json:"content_sha256"`
		Path          string `json:"path"`
	} `json:"source"`
	Status             string   `json:"status"`
	SystemImpactStatus string   `json:"system_impact_status"`
	UnknownReasonCodes []string `json:"unknown_reason_codes"`
}

type orderSourceRule struct {
	AggregateDefinition  apicontractlexical.AsyncRange `json:"aggregate_definition"`
	DefaultDeny          apicontractlexical.AsyncRange `json:"default_deny"`
	FunctionDefinition   apicontractlexical.AsyncRange `json:"function_definition"`
	StateFieldDefinition apicontractlexical.AsyncRange `json:"state_field_definition"`
	States               []struct {
		Constant   string                        `json:"constant"`
		Definition apicontractlexical.AsyncRange `json:"definition"`
		Literal    apicontractlexical.AsyncRange `json:"literal"`
		Value      string                        `json:"value"`
	} `json:"states"`
	Transitions []struct {
		From             string                        `json:"from"`
		FromUse          apicontractlexical.AsyncRange `json:"from_use"`
		ReturnExpression apicontractlexical.AsyncRange `json:"return_expression"`
		To               string                        `json:"to"`
		ToUse            apicontractlexical.AsyncRange `json:"to_use"`
	} `json:"transitions"`
}

type orderSourceTopologyReport struct {
	APIVersion            string                      `json:"api_version"`
	ActualConsumerStatus  string                      `json:"actual_consumer_status"`
	Atomic                *bool                       `json:"atomic"`
	ConsumerBindings      []orderSourceConsumer       `json:"consumer_bindings"`
	EventName             string                      `json:"event_name"`
	EventSupportStatus    string                      `json:"event_support_status"`
	FreshnessStatus       string                      `json:"freshness_status"`
	ProjectID             string                      `json:"project_id"`
	RequiresInvestigation bool                        `json:"requires_investigation"`
	RunID                 string                      `json:"run_id"`
	SelectedRegistryPath  string                      `json:"selected_registry_path"`
	Sender                *orderSourceBindingEndpoint `json:"sender"`
	SourceEnvelopeSHA256  string                      `json:"source_envelope_sha256"`
	SupportSurfaces       map[string]string           `json:"support_surfaces"`
	SystemKnowledgeStatus string                      `json:"system_knowledge_status"`
	SelectedDocuments     []struct {
		ApplicationID       string `json:"application_id"`
		Path                string `json:"path"`
		SourceContentSHA256 string `json:"source_content_sha256"`
	} `json:"selected_documents"`
}

type orderSourceConsumer struct {
	Binding *struct {
		FromNodeID string `json:"from_node_id"`
		Relation   string `json:"relation"`
		ToNodeID   string `json:"to_node_id"`
	} `json:"binding"`
	Receiver   *orderSourceBindingEndpoint `json:"receiver"`
	ReasonCode string                      `json:"reason_code"`
	Role       string                      `json:"role"`
	Status     string                      `json:"status"`
}

type orderSourceBindingEndpoint struct {
	Endpoint            eventtopology.Endpoint            `json:"endpoint"`
	NodeID              string                            `json:"node_id"`
	Operation           apicontractlexical.AsyncOperation `json:"operation"`
	SourceContentSHA256 string                            `json:"source_content_sha256"`
}

func orderSourceBuildRule(t *testing.T, request ordertransitionlexical.Request) ([]byte, orderSourceRuleReport) {
	t.Helper()
	wire, err := ordertransitionlexical.Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report orderSourceRuleReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	return wire, report
}

func orderSourceBuildTopology(t *testing.T, request eventtopology.Request) ([]byte, orderSourceTopologyReport) {
	t.Helper()
	wire, err := eventtopology.Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report orderSourceTopologyReport
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	return wire, report
}

func assertOrderSourceRule(t *testing.T, fixture orderSourceFixture, report orderSourceRuleReport) {
	t.Helper()
	raw := fixture.rule.Source
	if report.APIVersion != "forgeos.governance.source-bound-go-order-transition/v1" || report.Capture != fixture.anchor ||
		report.Atomic == nil || *report.Atomic || report.Authorization != "none" || report.Selected != fixture.rule.Selector ||
		report.FreshnessStatus != "unknown" || report.OrderExecutionStatus != "not_observed" || !report.RequiresInvestigation ||
		report.Scope != "selected_go_predicate_only" || report.Status != "selected_lexical_transition_rule_observed" ||
		report.SystemImpactStatus != "unknown" || report.Rule == nil {
		t.Fatalf("order source report overclaimed or lost its exact scope: %+v", report)
	}
	if report.Source.Path != fixture.rule.SourcePath || report.Source.Bytes != int64(len(raw)) ||
		report.Source.ContentSHA256 != orderSourceDigest(raw) {
		t.Fatal("order rule report did not retain exact captured file identity")
	}
	assertOrderRuleSelectionSpans(t, raw, report.Rule)
	assertOrderRuleTransitionSpans(t, raw, report.Rule)
}

func assertOrderRuleSelectionSpans(t *testing.T, raw []byte, rule *orderSourceRule) {
	t.Helper()
	assertOrderSourceSpan(t, raw, rule.AggregateDefinition, "type Order struct", "Order")
	assertOrderSourceSpan(t, raw, rule.StateFieldDefinition, "status  Status", "status")
	assertOrderSourceSpan(t, raw, rule.FunctionDefinition, "func AllowsOrderTransition(", "AllowsOrderTransition")
	assertOrderSourceSpan(t, raw, rule.DefaultDeny, "return false", "false")
	want := []struct{ name, value string }{{"Paid", "paid"}, {"Pending", "pending"}, {"Shipped", "shipped"}}
	if len(rule.States) != len(want) {
		t.Fatalf("rule has unexpected number of state declarations: %d", len(rule.States))
	}
	for i, state := range rule.States {
		entry := want[i]
		if state.Constant != entry.name || state.Value != entry.value {
			t.Fatalf("state declaration %d is not exact or in canonical order: %+v", i, state)
		}
		literal := strconv.Quote(entry.value)
		line := "const " + entry.name + " Status = " + literal
		assertOrderSourceSpan(t, raw, state.Definition, line, entry.name)
		assertOrderSourceSpan(t, raw, state.Literal, line, literal)
	}
}

func assertOrderRuleTransitionSpans(t *testing.T, raw []byte, rule *orderSourceRule) {
	t.Helper()
	// The wire sorts by from-value, independently of lexical source order.
	want := []struct{ from, to, fromToken, toToken string }{
		{"paid", "shipped", "Paid", "Shipped"},
		{"pending", "paid", "Pending", "Paid"},
	}
	if len(rule.Transitions) != len(want) {
		t.Fatalf("rule has unexpected number of state transitions: %d", len(rule.Transitions))
	}
	for i, transition := range rule.Transitions {
		entry := want[i]
		if transition.From != entry.from || transition.To != entry.to {
			t.Fatalf("transition %d is not in the exact pending→paid→shipped chain: %+v", i, transition)
		}
		comparison := "requested == " + entry.toToken
		assertOrderSourceSpan(t, raw, transition.FromUse, "case "+entry.fromToken+":", entry.fromToken)
		assertOrderSourceSpan(t, raw, transition.ToUse, "return "+comparison, entry.toToken)
		assertOrderSourceSpan(t, raw, transition.ReturnExpression, "return "+comparison, comparison)
	}
}

func assertOrderSourceSpan(t *testing.T, raw []byte, span apicontractlexical.AsyncRange, context, token string) {
	t.Helper()
	contextStart, offset := bytes.Index(raw, []byte(context)), strings.Index(context, token)
	if contextStart < 0 || bytes.Count(raw, []byte(context)) != 1 || offset < 0 {
		t.Fatalf("test needs unique source context %q for %q", context, token)
	}
	start := contextStart + offset
	if span.StartByte != start || span.EndByte != start+len(token) || string(raw[span.StartByte:span.EndByte]) != token {
		t.Fatalf("exact byte range for %q in %q has drifted: %+v", token, context, span)
	}
}

func assertOrderSourceTopology(t *testing.T, fixture orderSourceFixture, report orderSourceTopologyReport) {
	t.Helper()
	if report.APIVersion != "forgeos.governance.source-bound-event-topology-prescan/v1" || report.Atomic == nil || *report.Atomic ||
		report.ProjectID != fixture.anchor.ProjectID || report.RunID != fixture.anchor.RunID ||
		report.SourceEnvelopeSHA256 != fixture.anchor.EnvelopeSHA256 || report.EventName != orderSourceEventName ||
		report.SelectedRegistryPath != fixture.topology.RegistryPath || report.Sender == nil ||
		report.ActualConsumerStatus != "not_observed" || report.EventSupportStatus != "unknown" ||
		report.FreshnessStatus != "unknown" || report.SystemKnowledgeStatus != "unknown" || !report.RequiresInvestigation {
		t.Fatalf("event topology overclaimed or lost its bounded declaration scope: %+v", report)
	}
	if !maps.Equal(report.SupportSurfaces, map[string]string{
		"idempotency": "not_observed", "observability": "not_observed", "ordering": "not_observed", "outbox": "not_observed",
		"registry": "partial", "replay": "not_observed", "schema": "partial",
	}) {
		t.Fatalf("lexical declarations overclaimed event support: %+v", report.SupportSurfaces)
	}
	assertOrderSourceTopologyBindings(t, fixture, report)
	assertOrderSourceSelectedEventDocuments(t, fixture, report)
}

func assertOrderSourceTopologyBindings(t *testing.T, fixture orderSourceFixture, report orderSourceTopologyReport) {
	t.Helper()
	if len(report.ConsumerBindings) != 3 || report.Sender.Endpoint != fixture.topology.Sender ||
		report.Sender.Operation.Action != "send" || report.Sender.Operation.MessageName != orderSourceEventName ||
		report.Sender.Operation.ChannelAddress != orderSourceChannel || report.Sender.NodeID == "" {
		t.Fatalf("selected sender or ordered roles lost evidence: %+v", report)
	}
	for i, role := range []string{"audit", "inventory", "payment"} {
		row := report.ConsumerBindings[i]
		if row.Role != role {
			t.Fatalf("expected canonical role %q: %+v", role, row)
		}
		if role == "audit" {
			if row.Status != "unknown" || row.ReasonCode != "receiver_binding_not_declared" || row.Binding != nil || row.Receiver != nil {
				t.Fatalf("Audit declaration was mistaken for a selected registry binding: %+v", row)
			}
			continue
		}
		if row.Status != "declared_match" || row.ReasonCode != "declared_event_binding" || row.Binding == nil || row.Receiver == nil ||
			row.Receiver.Endpoint != orderSourceEndpoint(role) || row.Receiver.Operation.Action != "receive" ||
			row.Receiver.Operation.PayloadSHA256 != report.Sender.Operation.PayloadSHA256 || row.Binding.Relation != "declared_event_binding" ||
			row.Binding.FromNodeID != report.Sender.NodeID || row.Binding.ToNodeID != row.Receiver.NodeID ||
			row.Binding.FromNodeID == row.Binding.ToNodeID {
			t.Fatalf("selected role %q did not retain its exact declaration-only binding: %+v", role, row)
		}
	}
}

func assertOrderSourceSelectedEventDocuments(t *testing.T, fixture orderSourceFixture, report orderSourceTopologyReport) {
	t.Helper()
	if len(report.SelectedDocuments) != 4 {
		t.Fatalf("expected four separately selected AsyncAPI sources: %+v", report.SelectedDocuments)
	}
	for i, role := range []string{"audit", "inventory", "orders", "payment"} {
		want, observed := orderSourceEndpoint(role), report.SelectedDocuments[i]
		input := fixture.topology.Documents[i]
		if observed.Path != want.Path || observed.Path != input.Path || observed.ApplicationID != want.ApplicationID ||
			observed.SourceContentSHA256 != orderSourceDigest(input.Source) {
			t.Fatalf("%q selected document lost its independent source identity: %+v", role, observed)
		}
	}
	audit := fixture.topology.Documents[0]
	view, err := apicontractlexical.ProjectAsync(fixture.topology.ProjectProduction, audit.Source, audit.Path)
	if err != nil {
		t.Fatal(err)
	}
	ops := view.Observation().Contract.Operations
	if len(ops) != 1 || ops[0].Action != "receive" || ops[0].OperationID != orderSourceEndpoint("audit").OperationID ||
		ops[0].MessageName != orderSourceEventName || ops[0].ChannelAddress != orderSourceChannel ||
		ops[0].PayloadSHA256 != report.Sender.Operation.PayloadSHA256 {
		t.Fatal("missing Audit binding counterexample must still have an independently captured matching receive declaration")
	}
}

func orderSourceDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
