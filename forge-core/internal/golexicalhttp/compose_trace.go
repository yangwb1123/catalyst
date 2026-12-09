package golexicalhttp

import (
	"fmt"
	"slices"
)

type traversalStep struct {
	EdgeID    string `json:"edge_id"`
	Direction string `json:"direction"`
}

type overlayPath struct {
	TargetNodeID string          `json:"target_node_id"`
	Steps        []traversalStep `json:"steps"`
}

// CompositeTrace traverses explicit graph edges for one selected operation.
// It is not a system-wide ChangeImpactReport.
type CompositeTrace struct {
	Status                  string                 `json:"status"`
	ProjectID               string                 `json:"project_id"`
	ADR0053ProductionSHA256 string                 `json:"adr_0053_production_sha256"`
	BaseEnvelopeSHA256      string                 `json:"base_envelope_sha256"`
	BaseEnvelopeBase64URL   string                 `json:"base_envelope_base64url"`
	Route                   *overlayRoute          `json:"route"`
	Paths                   []overlayPath          `json:"paths"`
	Nodes                   []OverlayNode          `json:"visited_overlay_nodes"`
	Edges                   []OverlayEdge          `json:"traversed_edges"`
	TestReferences          []OverlayTestReference `json:"test_references"`
	MethodGaps              []composedMethodGap    `json:"unresolved_method_partitions"`
	Unknown                 []string               `json:"unknown_reason_codes"`
}

func TraceComposite(projection *CompositeProjection, selection Query) (CompositeTrace, error) {
	if projection == nil || projection.view.APIVersion != compositeAPI ||
		ValidateSelection(projection.view.ProjectID, &selection) != nil {
		return CompositeTrace{}, fmt.Errorf("trace requires a composed projection and exact selector")
	}
	view := projection.view
	result := CompositeTrace{
		Status: "unknown", ProjectID: view.ProjectID,
		ADR0053ProductionSHA256: view.ADR0053ProductionSHA256, BaseEnvelopeSHA256: view.BaseEnvelopeSHA256,
		BaseEnvelopeBase64URL: view.BaseEnvelopeBase64URL, Paths: []overlayPath{},
		Nodes: []OverlayNode{}, Edges: []OverlayEdge{}, TestReferences: []OverlayTestReference{},
		MethodGaps: []composedMethodGap{}, Unknown: slices.Clone(view.Unknown),
	}
	routeIndex := slices.IndexFunc(view.Routes, func(route overlayRoute) bool { return route.Selection == selection })
	if routeIndex < 0 {
		result.recordSelectionGap(view.MethodGaps, selection)
		return result, nil
	}
	route := view.Routes[routeIndex]
	first, handler := routeEdges(view.OverlayEdges, route)
	if first.EdgeID == "" || handler.EdgeID == "" {
		result.Unknown = append(result.Unknown, "base_to_overlay_join_not_observed")
		return result, nil
	}
	result.Route, result.Status = &route, "lexical_paths_observed"
	result.addRoutePaths(view, route, first, handler)
	result.addVisitedNodes(view.OverlayNodes)
	return result, nil
}

func (trace *CompositeTrace) recordSelectionGap(gaps []composedMethodGap, selection Query) {
	for _, gap := range gaps {
		if gap.Gap.matches(selection) {
			trace.MethodGaps = append(trace.MethodGaps, gap)
		}
	}
	reason := "lexical_route_not_observed"
	if len(trace.MethodGaps) > 0 {
		reason = unprovenMethodPartition
	}
	trace.Unknown = append(trace.Unknown, reason)
}

func (trace *CompositeTrace) addVisitedNodes(nodes []OverlayNode) {
	visited := map[string]bool{trace.Route.ConstructorNodeID: true}
	for _, path := range trace.Paths {
		visited[path.TargetNodeID] = true
	}
	for _, node := range nodes {
		if visited[node.NodeID] {
			node.Components = slices.Clone(node.Components)
			node.Evidence = slices.Clone(node.Evidence)
			trace.Nodes = append(trace.Nodes, node)
		}
	}
}

func routeEdges(edges []OverlayEdge, route overlayRoute) (OverlayEdge, OverlayEdge) {
	var exposes, implements OverlayEdge
	for _, edge := range edges {
		if edge.ToID != route.APINodeID {
			continue
		}
		if edge.Relation == "exposes" && edge.FromID == route.PackageNodeID {
			exposes = edge
		}
		if edge.Relation == "implements" && edge.FromID == route.HandlerNodeID {
			implements = edge
		}
	}
	return exposes, implements
}

func (trace *CompositeTrace) addRoutePaths(view CompositeView, route overlayRoute, first, handler OverlayEdge) {
	start := traversalStep{first.EdgeID, "forward"}
	handlerStep := traversalStep{handler.EdgeID, "reverse"}
	trace.appendEdge(first)
	trace.appendEdge(handler)
	trace.Paths = append(trace.Paths,
		overlayPath{route.APINodeID, []traversalStep{start}},
		overlayPath{route.HandlerNodeID, []traversalStep{start, handlerStep}})
	for _, edge := range view.OverlayEdges {
		if edge.FromID == route.HandlerNodeID && edge.Relation == "calls" &&
			edge.Discriminator == "go-lexical-call:"+route.APINodeID {
			trace.Paths = append(trace.Paths, overlayPath{edge.ToID,
				[]traversalStep{start, handlerStep, {edge.EdgeID, "forward"}}})
			trace.appendEdge(edge)
		}
		if edge.ToID == route.APINodeID && edge.Relation == "depends_on" && edge.SourceRole == testRole {
			trace.Paths = append(trace.Paths, overlayPath{edge.FromID,
				[]traversalStep{start, {edge.EdgeID, "reverse"}}})
			trace.appendEdge(edge)
		}
	}
	for _, ref := range view.TestReferences {
		if ref.APINodeID == route.APINodeID {
			trace.TestReferences = append(trace.TestReferences, ref)
		}
	}
	if len(trace.TestReferences) == 0 {
		trace.Unknown = append(trace.Unknown, "lexical_test_reference_not_observed")
	}
}

func (trace *CompositeTrace) appendEdge(edge OverlayEdge) {
	edge.Evidence = slices.Clone(edge.Evidence)
	trace.Edges = append(trace.Edges, edge)
}
