package orderscenario

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/ordertransitionlexical"
	"forgeos/forge-core/internal/sourcealignedindex"
)

func TestCapturedOrderHTTPEventBridgeStaysDeclarationOnly(t *testing.T) {
	fixture := newOrderHTTPCapture(t)
	// Each observation below consumes the same captured bytes; none implies a
	// runtime call from the route into the order rule or an actual publication.
	bridge := traceOrderHTTPBridge(t, fixture.Index, fixture.Request)
	assertOrderHTTPBridge(t, bridge, fixture.Request, fixture.Anchor.EnvelopeSHA256, fixture.Direct)
	topologyWire, topology := orderSourceBuildTopology(t, fixture.Topology)
	ruleInput := ordertransitionlexical.Request{
		ProjectProduction: fixture.Extended.ProjectProduction, SourcePath: orderSourceRulePath, Source: fixture.RuleSource,
		Selector: ordertransitionlexical.Selector{
			AggregateType: "Order", Function: "AllowsOrderTransition", StateField: "status", StatusType: "Status",
		},
	}
	ruleWire, rule := orderSourceBuildRule(t, ruleInput)
	captured := orderSourceFixture{anchor: fixture.Anchor, topology: fixture.Topology, rule: ruleInput}
	assertOrderSourceTopology(t, captured, topology)
	assertOrderSourceRule(t, captured, rule)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if _, err := exec.LookPath("git"); err == nil {
		t.Fatal("cold replay unexpectedly has Git on PATH")
	}
	if err := sourcealignedindex.ReplayHTTPEventBridge(bridge, fixture.Extended, fixture.Request); err != nil {
		t.Fatalf("cold Order HTTP/event bridge replay: %v", err)
	}
	if err := eventtopology.Replay(topologyWire, fixture.Topology); err != nil {
		t.Fatalf("cold Order registry replay: %v", err)
	}
	if err := ordertransitionlexical.Replay(ruleWire, ruleInput); err != nil {
		t.Fatalf("cold Order transition rule replay: %v", err)
	}
}

func TestCapturedOrderHTTPEventBridgeDoesNotInferMissingBindings(t *testing.T) {
	fixture := newOrderHTTPCapture(t)
	baseline := traceOrderHTTPBridge(t, fixture.Index, fixture.Request)
	// A captured method/path and matching sender by themselves remain insufficient.
	withoutPublish := fixture.Request
	withoutPublish.AssociationPath, withoutPublish.AssociationSource = "", nil
	assertMissingOrderHTTPBridge(t, traceOrderHTTPBridge(t, fixture.Index, withoutPublish), "explicit_publish_association_not_observed")
	if err := sourcealignedindex.ReplayHTTPEventBridge(baseline, fixture.Extended, withoutPublish); err == nil {
		t.Fatal("positive proof replay accepted an unselected publish declaration")
	}
	withoutRoute := fixture.Request
	withoutRoute.RouteBindingPath, withoutRoute.RouteBindingSource = "", nil
	assertMissingOrderHTTPBridge(t, traceOrderHTTPBridge(t, fixture.Index, withoutRoute), "declared_native_http_call_not_observed")
	differentOperation := fixture.Request
	differentOperation.HTTPSelector.Method = "POST"
	assertMissingOrderHTTPBridge(t, traceOrderHTTPBridge(t, fixture.Index, differentOperation), "declared_native_http_call_not_observed")
}

func TestCapturedOrderHTTPEventBridgeRejectsWrongSource(t *testing.T) {
	fixture := newOrderHTTPCapture(t)
	staleAssociation := fixture.Request
	staleAssociation.AssociationSource = bytes.Clone(staleAssociation.AssociationSource)
	const edgePrefix = `"go_call_edge_id":"http-overlay-edge-`
	offset := bytes.Index(staleAssociation.AssociationSource, []byte(edgePrefix))
	if offset < 0 || offset+len(edgePrefix) >= len(staleAssociation.AssociationSource) {
		t.Fatal("exact compact fixture declaration does not expose its native edge ID")
	}
	value := &staleAssociation.AssociationSource[offset+len(edgePrefix)]
	if *value == 'a' {
		*value = 'b'
	} else {
		*value = 'a'
	}
	if !json.Valid(staleAssociation.AssociationSource) || bytes.Equal(staleAssociation.AssociationSource, fixture.Request.AssociationSource) {
		t.Fatal("counterexample must preserve valid JSON and shape while changing only one edge ID nibble")
	}
	raw, err := sourcealignedindex.TraceHTTPEventBridge(fixture.Index, staleAssociation)
	if raw != nil || err == nil || !strings.Contains(err.Error(), "not the exact regular spine entry") {
		t.Fatalf("same-size canonical publish change did not hit the exact source boundary: %v", err)
	}
	staleRouter := fixture.Extended
	staleRouter.GoFiles = slices.Clone(staleRouter.GoFiles)
	found := false
	for i, file := range staleRouter.GoFiles {
		if file.Path == orderHTTPRouter {
			changed := bytes.Replace(file.Content, []byte("http.MethodPatch"), []byte("http.MethodTrace"), 1)
			if len(changed) != len(file.Content) || bytes.Equal(changed, file.Content) {
				t.Fatal("router counterexample must change exact bytes while preserving size")
			}
			staleRouter.GoFiles[i].Content, found = changed, true
		}
	}
	if !found {
		t.Fatal("router was absent from the selected Go inputs")
	}
	if index, err := sourcealignedindex.BuildExtended(staleRouter); index != nil || err == nil {
		t.Fatal("accepted same-size stale fixture router")
	}
	assertMissingOrderHTTPBridge(t, traceOrderHTTPBridge(t, fixture.Previous, fixture.Request), "index_not_bound_to_supplied_capture")
}

func traceOrderHTTPBridge(t *testing.T, index *sourcealignedindex.ExtendedProjection,
	request sourcealignedindex.HTTPEventBridgeRequest) []byte {
	t.Helper()
	raw, err := sourcealignedindex.TraceHTTPEventBridge(index, request)
	if err != nil {
		t.Fatalf("trace exact Order HTTP/event bridge: %v", err)
	}
	return raw
}
