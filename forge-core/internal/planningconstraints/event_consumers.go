package planningconstraints

import (
	"fmt"
	"slices"

	"forgeos/forge-core/internal/eventtopology"
)

// The native event topology limits its edge count to 96. The bridge carries
// no more than one suffix per reachable target and no unrelated nodes.
const maxNativeConsumerEdges = 96

type nativeEventMatch struct {
	Edges      []nativeConsumerEdge `json:"edges"`
	Nodes      []nativeConsumerNode `json:"nodes"`
	Paths      []nativeConsumerPath `json:"paths"`
	SeedNodeID string               `json:"seed_node_id"`
}

type nativeConsumerEdge struct {
	Association *struct {
		ContentSHA256 string `json:"content_sha256"`
		Path          string `json:"path"`
	} `json:"association"`
	EdgeID     string `json:"edge_id"`
	FromNodeID string `json:"from_node_id"`
	Relation   string `json:"relation"`
	Role       string `json:"role"`
	ToNodeID   string `json:"to_node_id"`
}

type nativeConsumerNode struct {
	Endpoint  eventtopology.Endpoint `json:"endpoint"`
	NodeID    string                 `json:"node_id"`
	Operation struct {
		Action string `json:"action"`
	} `json:"operation"`
}

type nativeConsumerPath struct {
	Distance     int      `json:"distance"`
	EdgeIDs      []string `json:"edge_ids"`
	TargetNodeID string   `json:"target_node_id"`
}

func projectDeclaredEventConsumers(match *nativeEventMatch) ([]consumerTarget, error) {
	result := []consumerTarget{}
	if match == nil {
		return result, nil
	}
	nodes, edges, err := indexNativeConsumers(*match)
	if err != nil {
		return nil, err
	}
	previous := ""
	for _, path := range match.Paths {
		if path.TargetNodeID <= previous {
			return nil, fmt.Errorf("native event targets repeat or lack canonical order")
		}
		previous = path.TargetNodeID
		terminal, err := path.terminalEdge(match.SeedNodeID, edges)
		if err != nil {
			return nil, err
		}
		node := nodes[path.TargetNodeID]
		if node.Operation.Action != "receive" {
			continue
		}
		if terminal.Relation != "declared_event_binding" || terminal.Role == "" {
			return nil, fmt.Errorf("declared consumer lacks its terminal event binding and role")
		}
		result = append(result, consumerTarget{
			DeclaredRole: terminal.Role, Distance: path.Distance, EdgeIDs: slices.Clone(path.EdgeIDs),
			Endpoint: node.Endpoint, NodeID: node.NodeID, Status: "unknown",
		})
	}
	return result, nil
}

func indexNativeConsumers(match nativeEventMatch) (map[string]nativeConsumerNode, map[string]nativeConsumerEdge, error) {
	if match.Edges == nil || match.Nodes == nil || match.Paths == nil ||
		len(match.Edges) > maxNativeConsumerEdges || len(match.Paths) > maxNativeConsumerEdges ||
		len(match.Nodes) > maxNativeConsumerEdges+1 {
		return nil, nil, fmt.Errorf("native event witnesses outside bounded declaration scope")
	}
	nodes := make(map[string]nativeConsumerNode, len(match.Nodes))
	for _, node := range match.Nodes {
		if _, duplicate := nodes[node.NodeID]; duplicate || !node.validIdentity() {
			return nil, nil, fmt.Errorf("invalid or duplicate native event endpoint witness")
		}
		nodes[node.NodeID] = node
	}
	if nodes[match.SeedNodeID].Operation.Action != "send" {
		return nil, nil, fmt.Errorf("native event seed is not a declared send endpoint")
	}
	edges := make(map[string]nativeConsumerEdge, len(match.Edges))
	for _, edge := range match.Edges {
		if _, duplicate := edges[edge.EdgeID]; duplicate ||
			!edge.validRelation(nodes[edge.FromNodeID], nodes[edge.ToNodeID]) {
			return nil, nil, fmt.Errorf("invalid or duplicate native event edge witness")
		}
		edges[edge.EdgeID] = edge
	}
	return nodes, edges, nil
}

func (n nativeConsumerNode) validIdentity() bool {
	return n.NodeID != "" && n.Endpoint.ApplicationID != "" && n.Endpoint.OperationID != "" &&
		n.Endpoint.Path != "" && (n.Operation.Action == "send" || n.Operation.Action == "receive")
}

func (e nativeConsumerEdge) validRelation(from, to nativeConsumerNode) bool {
	if e.EdgeID == "" || e.Association == nil || e.Association.Path == "" ||
		!validDigest(e.Association.ContentSHA256) || from.NodeID == "" || to.NodeID == "" {
		return false
	}
	sameApp := from.Endpoint.ApplicationID == to.Endpoint.ApplicationID
	switch e.Relation {
	case "declared_event_binding":
		return !sameApp && e.Role != "" && from.Operation.Action == "send" && to.Operation.Action == "receive"
	case "declared_application_handoff":
		return sameApp && e.Role == "" && from.Operation.Action == "receive" && to.Operation.Action == "send"
	default:
		return false
	}
}

func (p nativeConsumerPath) terminalEdge(seed string, edges map[string]nativeConsumerEdge) (nativeConsumerEdge, error) {
	if p.Distance <= 0 || p.Distance != len(p.EdgeIDs) || p.Distance > len(edges) {
		return nativeConsumerEdge{}, fmt.Errorf("invalid native event path distance")
	}
	current := seed
	visited := map[string]bool{seed: true}
	var terminal nativeConsumerEdge
	for _, edgeID := range p.EdgeIDs {
		edge, found := edges[edgeID]
		if !found || edge.FromNodeID != current || visited[edge.ToNodeID] {
			return nativeConsumerEdge{}, fmt.Errorf("native event path lacks a contiguous simple chain")
		}
		current, terminal = edge.ToNodeID, edge
		visited[current] = true
	}
	if current != p.TargetNodeID {
		return nativeConsumerEdge{}, fmt.Errorf("native event path does not reach its exact target")
	}
	return terminal, nil
}
