//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
)

const bindingFixturePath = "docs/contracts/fixtures/taskd-explicit-route-binding.json"

func TestContractImpactTracesOnlyExplicitGoWitnesses(t *testing.T) {
	_, _, index, request := contractImpactFixture(t, "New")
	raw, err := TraceContractImpact(index, request)
	if err != nil {
		t.Fatal(err)
	}
	report := readImpactTestWire(t, raw)
	if report.TraceStatus != "lexical_paths_observed" || len(report.Paths) != 5 ||
		len(report.TestReferences) != 1 || report.Binding == nil || report.Contract == nil {
		t.Fatalf("explicit association lost independently evidenced native impact witnesses: %+v", report)
	}
	for _, witness := range report.Paths {
		step := witness.Steps[0]
		if step.FromNodeID != report.Contract.NodeID || step.Relation != "declared_route_binding" ||
			len(step.SourceRanges) != 1 || step.SourceRanges[0].Path != request.BindingPath ||
			step.SourceRanges[0].ContentSHA256 != rawDigest(request.BindingSource) {
			t.Fatal("path lacked exact explicit source authorization-neutral association proof")
		}
	}
	checkImpactTargets(t, report)
	if ReplayContractImpact(raw, index, request) != nil {
		t.Fatal("same exact binding and identity did not replay")
	}
	report.ImpactStatus = "none"
	pretended, err := sealImpact(report)
	if err != nil || ReplayContractImpact(pretended, index, request) == nil {
		t.Fatal("a re-sealed but fabricated no-impact conclusion was trusted")
	}
}

func TestContractImpactNoNameOnlyBindingOrStaleCarryover(t *testing.T) {
	corpus, extended, index, request := contractImpactFixture(t, "New")
	unbound := request
	unbound.BindingPath, unbound.BindingSource = "", nil
	assertUnknownImpact(t, index, unbound, "explicit_route_binding_not_observed")
	renamed := bytes.Replace(extended.HTTP.Source, []byte(`"listTasks"`), []byte(`"scanTasks"`), 1)
	if bytes.Equal(renamed, extended.HTTP.Source) {
		t.Fatal("fixture operation rename did not change bytes")
	}
	writeAlignedSource(t, corpus.root, extended.HTTP.Path, renamed)
	extended.HTTP.Source = renamed
	extended.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	updated := request
	updated.ProjectProduction = extended.ProjectProduction
	assertUnknownImpact(t, index, updated, "index_not_bound_to_supplied_capture")
	newIndex, reuse, err := RefreshExtended(index, extended)
	if err != nil || reuse != (Reuse{Go: true, SQLite: true, Event: true}) {
		t.Fatalf("could not rebind latest source with changed contract: %+v %v", reuse, err)
	}
	assertUnknownImpact(t, newIndex, updated, "contract_operation_not_observed")
	updated.Selector.OperationID = "scanTasks"
	assertUnknownImpact(t, newIndex, updated, "explicit_binding_does_not_select_operation")
}

func TestContractImpactUnknownGoAndRejectsBindingPreimageTamper(t *testing.T) {
	_, _, index, request := contractImpactFixture(t, "UnobservedConstructor")
	assertUnknownImpact(t, index, request, "declared_go_route_not_observed")
	request.BindingSource = bytes.Clone(request.BindingSource)
	request.BindingSource[0] ^= 1
	if raw, err := TraceContractImpact(index, request); err == nil || raw != nil {
		t.Fatal("mutated binding bytes produced an apparently successful report")
	}
	request.Selector.OperationID = "missingContract"
	if raw, err := TraceContractImpact(index, request); err == nil || raw != nil {
		t.Fatal("unknown contract selector concealed an invalid supplied binding")
	}
}

func contractImpactFixture(t *testing.T, constructor string) (alignedFixture, ExtendedRequest, *ExtendedProjection, ContractImpactRequest) {
	t.Helper()
	corpus, request := extendedCorpus(t)
	selection := ContractOperation{Method: "GET", OperationID: "listTasks", Path: "/tasks"}
	canonical, err := json.Marshal(declaredBinding{
		APIVersion: bindingAPI, ContractPath: request.HTTP.Path, ContractSelector: selection,
		GoSelector: golexicalhttp.Query{
			ConstructorName: constructor, ConstructorPackage: "example/taskd/internal/httpapi",
			Method: "GET", MuxPattern: "/tasks",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeAlignedSource(t, corpus.root, bindingFixturePath, canonical)
	request.ProjectProduction = captureDriftSnapshot(t, corpus, alignedProject, alignedRun)
	index := buildExtendedFixture(t, request)
	return corpus, request, index, ContractImpactRequest{
		ProjectProduction: request.ProjectProduction, Selector: selection,
		BindingPath: bindingFixturePath, BindingSource: canonical,
	}
}

func readImpactTestWire(t *testing.T, raw []byte) impactWire {
	t.Helper()
	var report impactWire
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.APIVersion != impactAPI || report.ImpactStatus != "unknown" || report.FreshnessStatus != "unknown" ||
		!report.RequiresInvestigation || len(report.ReportSHA256) != 64 {
		t.Fatal("lexical report asserted a system impact verdict or inappropriate currentness")
	}
	return report
}

func checkImpactTargets(t *testing.T, report impactWire) {
	t.Helper()
	reached := make(map[string]bool)
	for _, path := range report.Paths {
		reached[path.TargetNodeID] = true
	}
	for _, symbol := range []string{"collection", "writeJSON", "List", "TestGetListAndItem200"} {
		if !slices.ContainsFunc(report.NativeNodes, func(node golexicalhttp.OverlayNode) bool {
			return reached[node.NodeID] && slices.Contains(node.Components, symbol)
		}) {
			t.Fatalf("missing exact path ending at native lexical declaration %q", symbol)
		}
	}
}

func assertUnknownImpact(t *testing.T, index *ExtendedProjection, request ContractImpactRequest, reason string) {
	t.Helper()
	raw, err := TraceContractImpact(index, request)
	if err != nil {
		t.Fatal(err)
	}
	report := readImpactTestWire(t, raw)
	if report.TraceStatus != "unknown" || len(report.Paths) != 0 ||
		len(report.NativeNodes) != 0 || len(report.TestReferences) != 0 || !slices.Contains(report.Unknown, reason) {
		t.Fatalf("unresolved evidence supplied a trace or hid investigation reason %q", reason)
	}
}
