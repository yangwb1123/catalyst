//go:build unix

package eventtopology

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestPathNativeRouteReusesFrozenDeclarationAndExactSeal(t *testing.T) {
	request, spine, docs := frozenPathRouteInputs(t)
	route := pathRouteInput(request)
	graph, err := projectPathRoutes(spine, docs, []DeclaredRouteInput{route})
	if err != nil {
		t.Fatal(err)
	}
	native := readFrozenPathNativeReport(t, request)
	if len(graph.Routes) != 1 || len(graph.Edges) != 2 || len(graph.Nodes) != 3 {
		t.Fatal("projection invented a node, route or edge for an unbound receiver")
	}
	report := graph.Routes[0]
	if report.NativeArtifactSHA256 != topologyGoldenReportSHA || report.NativeReportSHA256 != topologyGoldenSealSHA ||
		report.Sender != request.Sender || report.SenderNodeID != native.Sender.NodeID ||
		report.Registry == nil || *report.Registry != *native.Registry || len(report.ConsumerRoles) != len(native.Consumers) {
		t.Fatal("projection lost the exact native report, optional registry or sender proof")
	}
	assertPathNativeConsumers(t, graph, report, native)
}

func assertPathNativeConsumers(t *testing.T, graph pathRouteGraph, report pathRouteEvidence, native eventReport) {
	t.Helper()
	if *graph.Nodes[report.SenderNodeID] != *native.Sender {
		t.Fatal("sender source locator evidence drifted")
	}
	for i, consumer := range native.Consumers {
		row := report.ConsumerRoles[i]
		if row.Role != consumer.Role || row.Status != consumer.Status || row.ReasonCode != consumer.ReasonCode {
			t.Fatal("native declared and unknown role evidence was not preserved")
		}
		if consumer.Binding == nil {
			if row.EdgeID != "" || row.ReceiverNodeID != "" {
				t.Fatal("unbound role invented a native edge or receiver")
			}
			continue
		}
		if row.EdgeID != consumer.Binding.EdgeID || row.ReceiverNodeID != consumer.Receiver.NodeID ||
			*graph.Nodes[row.ReceiverNodeID] != *consumer.Receiver ||
			!slices.ContainsFunc(graph.Edges, func(edge pathEdge) bool {
				return edge.EdgeID == row.EdgeID && edge.FromNodeID == native.Sender.NodeID &&
					edge.ToNodeID == row.ReceiverNodeID && edge.Role == row.Role && edge.Relation == "declared_event_binding" &&
					edge.Association != nil && *edge.Association == *native.Registry
			}) {
			t.Fatal("route did not reuse the exact native binding, endpoint ranges and registry evidence")
		}
	}
}

func TestPathNativeRouteWithoutRegistryRemainsUnknown(t *testing.T) {
	request, spine, docs := frozenPathRouteInputs(t)
	route := pathRouteInput(request)
	route.RegistryPath, route.RegistrySource = "missing/native-route.json", nil
	graph, err := projectPathRoutes(spine, docs, []DeclaredRouteInput{route})
	if err != nil {
		t.Fatal(err)
	}
	if len(graph.Edges) != 0 || len(graph.Nodes) != 1 || graph.Routes[0].Registry != nil ||
		graph.Routes[0].SelectedRegistryPath != route.RegistryPath {
		t.Fatal("absent registry became an inferred positive relationship")
	}
	for _, row := range graph.Routes[0].ConsumerRoles {
		if row.Status != "unknown" || row.ReasonCode != "registry_not_observed" || row.EdgeID != "" {
			t.Fatal("missing registry did not preserve original investigation reason")
		}
	}
	changed := pathRouteInput(request)
	changed.RegistrySource = append(bytes.Clone(changed.RegistrySource), '\n')
	if _, err := projectPathRoutes(spine, docs, []DeclaredRouteInput{changed}); err == nil {
		t.Fatal("changed source matched captured registry identity")
	}
}

func TestPathNativeRouteSelectionsRejectAmbiguousAndExcessInput(t *testing.T) {
	request, _, _ := frozenPathRouteInputs(t)
	route := pathRouteInput(request)
	before := route
	before.Sender = fixtureOrderEndpoint("inventory")
	if validatePathRouteSelections([]DeclaredRouteInput{before, route}) == nil {
		t.Fatal("distinct senders selected the same registry path")
	}
	before.RegistryPath = "different/optional-registry.json"
	if err := validatePathRouteSelections([]DeclaredRouteInput{before, route}); err != nil {
		t.Fatal(err)
	}
	overflow := route
	overflow.ExpectedConsumerRoles = make([]string, maxExpectedRoles)
	for i := range overflow.ExpectedConsumerRoles {
		overflow.ExpectedConsumerRoles[i] = fmt.Sprintf("role-%02d", i)
	}
	missingPath := route
	missingPath.RegistryPath = ""
	for _, selected := range [][]DeclaredRouteInput{
		nil, make([]DeclaredRouteInput, maxPathRoutes+1), {route, route}, {route, before}, {before, overflow}, {missingPath},
	} {
		if validatePathRouteSelections(selected) == nil {
			t.Fatal("ambiguous or oversized route/role selections accepted")
		}
	}
}

func frozenPathRouteInputs(t *testing.T) (Request, projectsnapshot.Envelope, map[string]attachedDocument) {
	t.Helper()
	raw, err := os.ReadFile(topologyGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	request := decodeTopologyGolden(t, raw).request(t)
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	spine := capture.Envelope()
	docs, err := bindAsyncDocuments(request.Documents, request.ProjectProduction, spine.EnvelopeSHA256)
	if err != nil {
		t.Fatal(err)
	}
	return request, spine, docs
}

func pathRouteInput(request Request) DeclaredRouteInput {
	return DeclaredRouteInput{
		Sender: request.Sender, RegistryPath: request.RegistryPath,
		RegistrySource: request.RegistrySource, ExpectedConsumerRoles: request.ExpectedConsumerRoles,
	}
}

func readFrozenPathNativeReport(t *testing.T, request Request) eventReport {
	t.Helper()
	raw, err := Build(request)
	if err != nil || rawDigest(raw) != topologyGoldenReportSHA {
		t.Fatalf("current native v1 no longer equals frozen report: %v", err)
	}
	var report eventReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	return report
}
