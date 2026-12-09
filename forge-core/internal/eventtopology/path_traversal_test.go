package eventtopology

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDeriveSeedPathsShortestLexicalWitness(t *testing.T) {
	edges := []pathEdge{
		traversalTestEdge("s-b", "seed", "branch-a"),
		traversalTestEdge("a-a", "branch-a", "target"),
		traversalTestEdge("s-a", "seed", "branch-b"),
		traversalTestEdge("a-z", "branch-b", "target"),
		traversalTestEdge("s-z", "seed", "direct"),
		traversalTestEdge("b-a", "branch-b", "direct"),
		traversalTestEdge("target-z", "target", "tail"),
		traversalTestEdge("direct-z", "direct", "tail"),
	}
	want := []declaredPath{
		{Distance: 1, EdgeIDs: []string{"s-b"}, TargetNodeID: "branch-a"},
		{Distance: 1, EdgeIDs: []string{"s-a"}, TargetNodeID: "branch-b"},
		{Distance: 1, EdgeIDs: []string{"s-z"}, TargetNodeID: "direct"},
		{Distance: 2, EdgeIDs: []string{"s-z", "direct-z"}, TargetNodeID: "tail"},
		{Distance: 2, EdgeIDs: []string{"s-a", "a-z"}, TargetNodeID: "target"},
	}
	original := slices.Clone(edges)
	assertTraversalPaths(t, "seed", edges, want)
	if !reflect.DeepEqual(edges, original) {
		t.Fatal("traversal mutated caller edge order")
	}
	slices.Reverse(edges)
	assertTraversalPaths(t, "seed", edges, want)
}

func TestDeriveSeedPathsLexicalTieOnSharedPrefix(t *testing.T) {
	edges := []pathEdge{
		traversalTestEdge("prefix", "seed", "branch"),
		traversalTestEdge("m-b", "branch", "target"),
		traversalTestEdge("m-a", "branch", "target"),
	}
	assertTraversalPaths(t, "seed", edges, []declaredPath{
		{Distance: 1, EdgeIDs: []string{"prefix"}, TargetNodeID: "branch"},
		{Distance: 2, EdgeIDs: []string{"prefix", "m-a"}, TargetNodeID: "target"},
	})
}

func TestDeriveSeedPathsCycleAndDisconnectedSeeds(t *testing.T) {
	edges := []pathEdge{
		traversalTestEdge("seed-a", "seed", "a"),
		traversalTestEdge("a-b", "a", "b"),
		traversalTestEdge("b-a", "b", "a"),
		traversalTestEdge("b-seed", "b", "seed"),
		traversalTestEdge("unrelated-edge", "disconnected", "remote"),
	}
	assertTraversalPaths(t, "seed", edges, []declaredPath{
		{Distance: 1, EdgeIDs: []string{"seed-a"}, TargetNodeID: "a"},
		{Distance: 2, EdgeIDs: []string{"seed-a", "a-b"}, TargetNodeID: "b"},
	})
	assertTraversalPaths(t, "remote", edges, []declaredPath{})
	assertTraversalPaths(t, "unknown", edges, []declaredPath{})
	assertTraversalPaths(t, "unknown", nil, []declaredPath{})
}

func TestDeriveSeedPathsRejectsInvalidIdentities(t *testing.T) {
	exact := traversalTestEdge("edge", "seed", "target")
	cases := []struct {
		name  string
		seed  string
		edges []pathEdge
	}{
		{"empty seed", "", nil},
		{"blank seed", "seed ", nil},
		{"oversized seed", strings.Repeat("s", maxTraversalIDBytes+1), nil},
		{"empty edge", "seed", []pathEdge{traversalTestEdge("", "seed", "target")}},
		{"empty source", "seed", []pathEdge{traversalTestEdge("edge", "", "target")}},
		{"invalid target", "seed", []pathEdge{traversalTestEdge("edge", "seed", "invalid/target")}},
		{"oversized edge", "seed", []pathEdge{traversalTestEdge(strings.Repeat("e", maxTraversalIDBytes+1), "seed", "target")}},
		{"self edge", "seed", []pathEdge{traversalTestEdge("edge", "seed", "seed")}},
		{"repeated edge", "seed", []pathEdge{exact, exact}},
		{"reused edge identity", "seed", []pathEdge{exact, traversalTestEdge("edge", "elsewhere", "remote")}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got, err := deriveSeedPaths(test.seed, test.edges); err == nil || got != nil {
				t.Fatalf("invalid input yielded paths %v, error %v", got, err)
			}
		})
	}
}

func TestDeriveSeedPathsEdgeCountBoundary(t *testing.T) {
	edges := make([]pathEdge, 0, maxTraversalEdgeCount+1)
	for i := range maxTraversalEdgeCount + 1 {
		edges = append(edges, traversalTestEdge(
			fmt.Sprintf("edge%03d", i), fmt.Sprintf("node%03d", i), fmt.Sprintf("node%03d", i+1),
		))
	}
	paths, err := deriveSeedPaths("node000", edges[:maxTraversalEdgeCount])
	if err != nil || len(paths) != maxTraversalEdgeCount {
		t.Fatalf("bounded chain yielded %d paths, error %v", len(paths), err)
	}
	last := paths[len(paths)-1]
	if last.Distance != maxTraversalEdgeCount || len(last.EdgeIDs) != maxTraversalEdgeCount ||
		last.EdgeIDs[0] != "edge000" || last.EdgeIDs[maxTraversalEdgeCount-1] != "edge095" {
		t.Fatalf("bounded chain lost exact path: %+v", last)
	}
	if got, err := deriveSeedPaths("node000", edges); err == nil || got != nil {
		t.Fatalf("excess edges yielded paths %v, error %v", got, err)
	}
}

func traversalTestEdge(id, from, to string) pathEdge {
	return pathEdge{EdgeID: id, FromNodeID: from, ToNodeID: to}
}

func assertTraversalPaths(t *testing.T, seed string, edges []pathEdge, want []declaredPath) {
	t.Helper()
	got, err := deriveSeedPaths(seed, edges)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("paths from %q = %+v, want %+v", seed, got, want)
	}
}
