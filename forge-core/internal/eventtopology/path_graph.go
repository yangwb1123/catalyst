package eventtopology

import (
	"cmp"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

type pathEdge struct {
	Association *registryEvidence `json:"association"`
	EdgeID      string            `json:"edge_id"`
	FromNodeID  string            `json:"from_node_id"`
	Relation    string            `json:"relation"`
	Role        string            `json:"role,omitempty"`
	ToNodeID    string            `json:"to_node_id"`
}

type pathSeed struct {
	Endpoint Endpoint       `json:"endpoint"`
	NodeID   string         `json:"node_id"`
	Paths    []declaredPath `json:"paths"`
	Status   string         `json:"status"`
}

type pathDocumentEvidence struct {
	ApplicationID  string           `json:"application_id"`
	ArtifactSHA256 string           `json:"artifact_sha256"`
	Source         registryEvidence `json:"source"`
}

func pathDocumentWitnesses(spine projectsnapshot.Envelope, selected []DocumentSource, documents map[string]attachedDocument) ([]pathDocumentEvidence, error) {
	out := make([]pathDocumentEvidence, 0, len(selected))
	for _, document := range selected {
		entry, err := exactRegistryEntry(spine.Snapshot.SourceManifest.Entries, document.Path)
		if err != nil {
			return nil, err
		}
		view := documents[document.Path]
		if entry == nil || entry.Kind != "regular" || entry.Bytes != int64(len(document.Source)) ||
			entry.ContentSHA256 == nil || view.observation.SourceContentSHA256 != *entry.ContentSHA256 {
			return nil, fmt.Errorf("path document witness differs from the native source")
		}
		out = append(out, pathDocumentEvidence{
			ApplicationID: view.observation.Contract.ApplicationID, ArtifactSHA256: view.artifactSHA256,
			Source: registryEvidence{Bytes: entry.Bytes, ContentSHA256: *entry.ContentSHA256, EndByte: len(document.Source),
				EntrySHA256: entry.EntrySHA256, Path: entry.Path, PathSHA256: entry.PathSHA256},
		})
	}
	return out, nil
}

func projectDeclaredGraph(report *declaredPathReport, routes pathRouteGraph, handoffs pathHandoffGraph,
	documents map[string]attachedDocument, seeds []Endpoint) error {
	nodes := routes.Nodes
	for _, node := range handoffs.Nodes {
		if err := insertPathNode(nodes, node); err != nil {
			return err
		}
	}
	report.Edges = append(append(make([]pathEdge, 0, len(routes.Edges)+len(handoffs.Edges)), routes.Edges...), handoffs.Edges...)
	slices.SortFunc(report.Edges, func(a, b pathEdge) int { return cmp.Compare(a.EdgeID, b.EdgeID) })
	for _, edge := range report.Edges {
		if !validPathEdgeSemantics(edge, nodes[edge.FromNodeID], nodes[edge.ToNodeID]) {
			return fmt.Errorf("declared event edge lacks correct source association or endpoint direction")
		}
	}
	adjacency, err := traversalAdjacency(report.Edges)
	if err != nil {
		return err
	}
	for _, seed := range seeds {
		entry, err := projectPathSeed(seed, documents, report.ProjectID, nodes, adjacency)
		if err != nil {
			return err
		}
		report.Seeds = append(report.Seeds, entry)
	}
	for _, node := range nodes {
		report.Nodes = append(report.Nodes, node)
	}
	slices.SortFunc(report.Nodes, func(a, b *endpointEvidence) int { return cmp.Compare(a.NodeID, b.NodeID) })
	return nil
}

func validPathEdgeSemantics(edge pathEdge, from, to *endpointEvidence) bool {
	if edge.Association == nil || from == nil || to == nil {
		return false
	}
	sameApp := from.Endpoint.ApplicationID == to.Endpoint.ApplicationID
	switch edge.Relation {
	case "declared_event_binding":
		return !sameApp && validRole(edge.Role) && from.Operation.Action == "send" && to.Operation.Action == "receive"
	case "declared_application_handoff":
		return sameApp && edge.Role == "" && from.Operation.Action == "receive" && to.Operation.Action == "send"
	default:
		return false
	}
}

func insertPathNode(nodes map[string]*endpointEvidence, node *endpointEvidence) error {
	if node == nil || node.NodeID == "" {
		return fmt.Errorf("declared event graph node lacks exact identity")
	}
	if previous := nodes[node.NodeID]; previous != nil && *previous != *node {
		return fmt.Errorf("declared event graph node has inconsistent evidence")
	}
	nodes[node.NodeID] = node
	return nil
}

func projectPathSeed(seed Endpoint, documents map[string]attachedDocument, project string,
	nodes map[string]*endpointEvidence, adjacency map[string][]pathEdge) (pathSeed, error) {
	result := pathSeed{Endpoint: seed, Paths: []declaredPath{}, Status: "seed_not_observed"}
	native, err := findEndpoint(documents, seed, project)
	if err != nil || native == nil {
		return result, err
	}
	if err := insertPathNode(nodes, native); err != nil {
		return pathSeed{}, err
	}
	result.NodeID, result.Status = native.NodeID, "no_bound_path_observed"
	result.Paths, err = derivePreparedSeedPaths(native.NodeID, adjacency)
	if err != nil {
		return pathSeed{}, err
	}
	if len(result.Paths) != 0 {
		result.Status = "declared_paths_observed"
	}
	return result, nil
}
