package planningconstraints

import (
	"fmt"

	"forgeos/forge-core/internal/dependency"
)

const topologyNotEvaluated = "not_evaluated"

type topologyEvidence struct {
	Nodes  []topologyNode `json:"nodes"`
	Scope  string         `json:"scope"`
	Status string         `json:"status"`
	Waves  [][]string     `json:"waves"`
}

type topologyNode struct {
	DeclaredDesignStatus string   `json:"declared_design_status,omitempty"`
	DependsOn            []string `json:"depends_on"`
	ID                   string   `json:"id"`
	Kind                 string   `json:"kind"`
	Status               string   `json:"status"`
}

// The slot checks resolve prerequisites, not the order of actual design work.
// In particular, product-context resolution precedes UX and Domain; 02–04
// feed G2, then Architecture uses relevant G2 evidence. Data needs Domain and
// Architecture context, and API checks UX/Domain/Architecture/Data inputs.
// Conditional inputs still require applicability decisions, so reporting
// unknown or declared_not_applicable cannot remove an edge or satisfy a gate.
func projectTopology(designNodes []designNodeStatus) (topologyEvidence, error) {
	statuses, err := topologyDesignStatuses(designNodes)
	if err != nil {
		return topologyEvidence{}, err
	}
	nodes := fixedTopology(statuses)
	waves, err := topologyWaves(nodes)
	if err != nil {
		return topologyEvidence{}, err
	}
	return topologyEvidence{
		Nodes: nodes, Scope: "intake_to_implementation_entry",
		Status: topologyNotEvaluated, Waves: waves,
	}, nil
}

func topologyDesignStatuses(nodes []designNodeStatus) ([6]string, error) {
	orderedIDs := [...]string{"02", "03", "04", "05", "06", "07"}
	var result [6]string
	if len(nodes) != len(orderedIDs) {
		return result, fmt.Errorf("structural topology requires exactly the 02–07 design slots")
	}
	for i, node := range nodes {
		if node.NodeID != orderedIDs[i] {
			return result, fmt.Errorf("structural topology design slots must be ordered 02–07")
		}
		switch node.Status {
		case "present", "declared_not_applicable", "unknown":
			result[i] = node.Status
		default:
			return result, fmt.Errorf("structural topology design slot %s has an invalid declaration status", node.NodeID)
		}
	}
	return result, nil
}

func fixedTopology(design [6]string) []topologyNode {
	return []topologyNode{
		topologyMilestone("step:00:intake_routing", "lifecycle_step"),
		topologyMilestone("join:planning_authorization", "control_plane_join", "step:00:intake_routing"),
		topologyMilestone("gate:G0", "lifecycle_gate", "join:planning_authorization"),
		topologyMilestone("step:01:requirement_baseline", "lifecycle_step", "gate:G0"),
		topologyMilestone("gate:G1", "lifecycle_gate", "step:01:requirement_baseline"),
		topologySlot("02", design[0], "gate:G1"),
		topologySlot("03", design[1], "slot:02"),
		topologySlot("04", design[2], "slot:02"),
		topologyMilestone("gate:G2", "lifecycle_gate", "slot:02", "slot:03", "slot:04"),
		topologySlot("05", design[3], "gate:G2"),
		topologySlot("06", design[4], "slot:04", "slot:05"),
		topologySlot("07", design[5], "slot:03", "slot:04", "slot:05", "slot:06"),
		topologyMilestone("join:assessment", "control_plane_join", "slot:02", "slot:03", "slot:04", "slot:05", "slot:06", "slot:07"),
		topologyMilestone("gate:G3", "lifecycle_gate", "join:assessment"),
		topologyMilestone("step:08:plan_finalization", "lifecycle_step", "gate:G3"),
		topologyMilestone("join:authorization", "control_plane_join", "step:08:plan_finalization"),
		topologyMilestone("gate:G4", "lifecycle_gate", "join:authorization"),
		topologyMilestone("step:09:implementation_entry", "lifecycle_step", "gate:G4"),
	}
}

func topologyMilestone(id, kind string, after ...string) topologyNode {
	if after == nil {
		after = []string{}
	}
	return topologyNode{DependsOn: after, ID: id, Kind: kind, Status: topologyNotEvaluated}
}

func topologySlot(number, claim string, after ...string) topologyNode {
	node := topologyMilestone("slot:"+number, "design_slot_check", after...)
	node.DeclaredDesignStatus = claim
	return node
}

func topologyWaves(nodes []topologyNode) ([][]string, error) {
	graph := make([]dependency.Node, len(nodes))
	for i, node := range nodes {
		graph[i] = dependency.Node{ID: node.ID, Dependencies: node.DependsOn}
	}
	indices, err := dependency.Waves(graph)
	if err != nil {
		return nil, fmt.Errorf("structural topology: %w", err)
	}
	waves := make([][]string, len(indices))
	for i, wave := range indices {
		waves[i] = make([]string, len(wave))
		for j, at := range wave {
			waves[i][j] = nodes[at].ID
		}
	}
	return waves, nil
}
