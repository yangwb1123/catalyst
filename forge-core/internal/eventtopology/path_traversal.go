package eventtopology

import (
	"cmp"
	"fmt"
	"slices"
)

const (
	maxTraversalEdgeCount = 96
	maxTraversalIDBytes   = 128
)

type declaredPath struct {
	Distance     int      `json:"distance"`
	EdgeIDs      []string `json:"edge_ids"`
	TargetNodeID string   `json:"target_node_id"`
}

type traversalLink struct {
	from   string
	edgeID string
}

// deriveSeedPaths returns exactly one shortest witness for each reachable
// non-seed vertex in the supplied declared subgraph. No path does not imply
// no impact outside that subgraph.
func deriveSeedPaths(seed string, edges []pathEdge) ([]declaredPath, error) {
	adjacency, err := traversalAdjacency(edges)
	if err != nil {
		return nil, err
	}
	return derivePreparedSeedPaths(seed, adjacency)
}

func derivePreparedSeedPaths(seed string, adjacency map[string][]pathEdge) ([]declaredPath, error) {
	if !validTraversalID(seed) {
		return nil, fmt.Errorf("invalid traversal seed identity")
	}
	previous := traversalPredecessors(seed, adjacency)
	targets := make([]string, 0, len(previous)-1)
	for target := range previous {
		if target != seed {
			targets = append(targets, target)
		}
	}
	slices.Sort(targets)
	paths := make([]declaredPath, 0, len(targets))
	for _, target := range targets {
		paths = append(paths, reconstructPath(seed, target, previous))
	}
	return paths, nil
}

func traversalAdjacency(edges []pathEdge) (map[string][]pathEdge, error) {
	if len(edges) > maxTraversalEdgeCount {
		return nil, fmt.Errorf("declared traversal edge count exceeds bound")
	}
	adjacency := make(map[string][]pathEdge, len(edges))
	seen := make(map[string]bool, len(edges))
	for _, edge := range edges {
		if !validTraversalID(edge.EdgeID) || !validTraversalID(edge.FromNodeID) ||
			!validTraversalID(edge.ToNodeID) || edge.FromNodeID == edge.ToNodeID || seen[edge.EdgeID] {
			return nil, fmt.Errorf("invalid or duplicate declared traversal edge identity")
		}
		seen[edge.EdgeID] = true
		adjacency[edge.FromNodeID] = append(adjacency[edge.FromNodeID], edge)
	}
	for _, outgoing := range adjacency {
		slices.SortFunc(outgoing, func(left, right pathEdge) int {
			return cmp.Compare(left.EdgeID, right.EdgeID)
		})
	}
	return adjacency, nil
}

// At each depth the queue is ordered by the full edge-ID sequence, since
// each parent expands in that order and its outgoing edges are sorted.
// First discovery therefore resolves both minimum distance and lexical ties.
func traversalPredecessors(seed string, adjacency map[string][]pathEdge) map[string]traversalLink {
	previous := map[string]traversalLink{seed: {}}
	queue := []string{seed}
	for head := 0; head < len(queue); head++ {
		node := queue[head]
		for _, edge := range adjacency[node] {
			if _, found := previous[edge.ToNodeID]; found {
				continue
			}
			previous[edge.ToNodeID] = traversalLink{from: node, edgeID: edge.EdgeID}
			queue = append(queue, edge.ToNodeID)
		}
	}
	return previous
}

func reconstructPath(seed, target string, previous map[string]traversalLink) declaredPath {
	reversed := make([]string, 0)
	for cursor := target; cursor != seed; {
		link := previous[cursor]
		reversed = append(reversed, link.edgeID)
		cursor = link.from
	}
	slices.Reverse(reversed)
	return declaredPath{Distance: len(reversed), EdgeIDs: reversed, TargetNodeID: target}
}

func validTraversalID(value string) bool {
	if value == "" || len(value) > maxTraversalIDBytes {
		return false
	}
	for i := range len(value) {
		char := value[i]
		if !isRegistryAlnum(char) && char != '-' && char != '_' && char != '.' {
			return false
		}
	}
	return true
}
