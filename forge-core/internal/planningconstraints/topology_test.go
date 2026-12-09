package planningconstraints

import (
	"reflect"
	"slices"
	"testing"
)

func TestStructuralTopologyEnforcesPreGrantOrder(t *testing.T) {
	got, err := projectTopology(sampleTopologyDesignStatuses())
	if err != nil {
		t.Fatal(err)
	}
	expected := [][]string{
		{"step:00:intake_routing"}, {"join:planning_authorization"}, {"gate:G0"},
		{"step:01:requirement_baseline"}, {"gate:G1"}, {"slot:02"}, {"slot:03", "slot:04"},
		{"gate:G2"}, {"slot:05"}, {"slot:06"}, {"slot:07"}, {"join:assessment"},
		{"gate:G3"}, {"step:08:plan_finalization"}, {"join:authorization"}, {"gate:G4"},
		{"step:09:implementation_entry"},
	}
	if got.Scope != "intake_to_implementation_entry" || got.Status != "not_evaluated" ||
		len(got.Nodes) != 18 || !reflect.DeepEqual(got.Waves, expected) {
		t.Fatalf("incorrect structural topology: %+v", got)
	}
	assessment := requireTopologyNode(t, got, "join:assessment")
	if assessment.Kind != "control_plane_join" || !slices.Equal(assessment.DependsOn,
		[]string{"slot:02", "slot:03", "slot:04", "slot:05", "slot:06", "slot:07"}) {
		t.Fatal("Assessment Join must consume all applicability slots")
	}
	gates := 0
	for _, node := range got.Nodes {
		if node.Status != "not_evaluated" || node.DependsOn == nil {
			t.Fatalf("node pretended evaluated or lost its dependency list: %+v", node)
		}
		if node.Kind == "lifecycle_gate" {
			gates++
		}
	}
	if gates != 5 || requireTopologyNode(t, got, "gate:G3").Kind != "lifecycle_gate" {
		t.Fatal("engineering check names or non-lifecycle gates appeared")
	}
}

func TestStructuralTopologyDoesNotPruneUnknownOrDeclaredNA(t *testing.T) {
	first := sampleTopologyDesignStatuses()
	got, err := projectTopology(first)
	if err != nil {
		t.Fatal(err)
	}
	for i := range first {
		first[i].Status = "present"
	}
	allPresent, err := projectTopology(first)
	if err != nil || !reflect.DeepEqual(got.Waves, allPresent.Waves) || len(got.Nodes) != len(allPresent.Nodes) {
		t.Fatalf("declaration statuses changed required edges: %v", err)
	}
	unknown := requireTopologyNode(t, got, "slot:07")
	na := requireTopologyNode(t, got, "slot:03")
	if unknown.DeclaredDesignStatus != "unknown" || na.DeclaredDesignStatus != "declared_not_applicable" ||
		unknown.Status != "not_evaluated" || na.Status != "not_evaluated" {
		t.Fatal("declarations were promoted to evaluated state")
	}
	for i := range got.Nodes {
		observed := got.Nodes[i]
		observed.DeclaredDesignStatus = allPresent.Nodes[i].DeclaredDesignStatus
		if !reflect.DeepEqual(observed, allPresent.Nodes[i]) {
			t.Fatalf("declaration changed structural row at %d", i)
		}
	}
}

func TestStructuralTopologyRejectsSubstitutedSlotsAndStates(t *testing.T) {
	duplicate := sampleTopologyDesignStatuses()
	duplicate[5].NodeID = "06"
	reordered := sampleTopologyDesignStatuses()
	reordered[0], reordered[1] = reordered[1], reordered[0]
	alien := sampleTopologyDesignStatuses()
	alien[0].NodeID = "08"
	grant := sampleTopologyDesignStatuses()
	grant[0].Status = "passed"
	for i, input := range [][]designNodeStatus{
		nil, duplicate, reordered, alien, grant,
		sampleTopologyDesignStatuses()[:5],
		append(sampleTopologyDesignStatuses(), designNodeStatus{NodeID: "08", Status: "present"}),
	} {
		got, err := projectTopology(input)
		if err == nil || !reflect.DeepEqual(got, topologyEvidence{}) {
			t.Fatalf("invalid declaration %d was scheduled", i)
		}
	}
}

func TestStructuralTopologyWaveAdapterRejectsMalformedDependencies(t *testing.T) {
	for i, nodes := range [][]topologyNode{
		{topologyMilestone("one", "test", "two"), topologyMilestone("two", "test", "one")},
		{topologyMilestone("one", "test", "one")},
		{topologyMilestone("one", "test", "missing")},
		{topologyMilestone("one", "test"), topologyMilestone("one", "test")},
	} {
		if waves, err := topologyWaves(nodes); err == nil || waves != nil {
			t.Fatalf("malformed dependency test %d produced waves", i)
		}
	}
}

func sampleTopologyDesignStatuses() []designNodeStatus {
	return []designNodeStatus{
		{NodeID: "02", Status: "present"},
		{NodeID: "03", Status: "declared_not_applicable"},
		{NodeID: "04", Status: "present"},
		{NodeID: "05", Status: "unknown"},
		{NodeID: "06", Status: "present"},
		{NodeID: "07", Status: "unknown"},
	}
}

func requireTopologyNode(t *testing.T, graph topologyEvidence, id string) topologyNode {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("topology node %q not found", id)
	return topologyNode{}
}
