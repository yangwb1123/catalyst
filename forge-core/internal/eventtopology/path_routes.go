package eventtopology

import (
	"fmt"
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

const maxPathRoutes = 8

// DeclaredRouteInput selects one exact sender, optional registry, and sorted
// expected role set. Selected declarations are not runtime observations.
type DeclaredRouteInput struct {
	Sender                Endpoint
	RegistryPath          string
	RegistrySource        []byte
	ExpectedConsumerRoles []string
}

type pathRouteGraph struct {
	Edges  []pathEdge
	Nodes  map[string]*endpointEvidence
	Routes []pathRouteEvidence
}

type pathRouteEvidence struct {
	ConsumerRoles        []pathRouteRole   `json:"consumer_roles"`
	DeclaredTransportID  string            `json:"declared_transport_id"`
	EventName            string            `json:"event_name"`
	NativeArtifactSHA256 string            `json:"native_artifact_sha256"`
	NativeReportSHA256   string            `json:"native_report_sha256"`
	Registry             *registryEvidence `json:"registry"`
	SelectedRegistryPath string            `json:"selected_registry_path"`
	Sender               Endpoint          `json:"sender"`
	SenderNodeID         string            `json:"sender_node_id"`
}

type pathRouteRole struct {
	EdgeID         string `json:"edge_id"`
	ReasonCode     string `json:"reason_code"`
	ReceiverNodeID string `json:"receiver_node_id"`
	Role           string `json:"role"`
	Status         string `json:"status"`
}

// projectPathRoutes consumes the same already bound documents for each native
// v1 route. No supplied report, unexplained adjacency, or matching name can
// create an event binding.
func projectPathRoutes(spine projectsnapshot.Envelope, documents map[string]attachedDocument, selections []DeclaredRouteInput) (pathRouteGraph, error) {
	if err := validatePathRouteSelections(selections); err != nil {
		return pathRouteGraph{}, err
	}
	selectedDocs := orderedPathDocuments(documents)
	graph := pathRouteGraph{
		Edges: make([]pathEdge, 0), Nodes: make(map[string]*endpointEvidence), Routes: make([]pathRouteEvidence, 0, len(selections)),
	}
	for _, selection := range selections {
		report, err := buildPathNativeRoute(spine, documents, selectedDocs, selection)
		if err != nil {
			return pathRouteGraph{}, err
		}
		if err := graph.addNativeRoute(report); err != nil {
			return pathRouteGraph{}, err
		}
	}
	return graph, nil
}

func validatePathRouteSelections(selections []DeclaredRouteInput) error {
	if len(selections) == 0 || len(selections) > maxPathRoutes {
		return fmt.Errorf("event paths require 1..%d route selections", maxPathRoutes)
	}
	registryPaths := make(map[string]bool, len(selections))
	remaining := maxExpectedRoles
	for i, selection := range selections {
		if i > 0 && comparePathEndpoints(selections[i-1].Sender, selection.Sender) >= 0 {
			return fmt.Errorf("event route selections must have unique sorted sender endpoints")
		}
		if len(selection.ExpectedConsumerRoles) > remaining {
			return fmt.Errorf("event routes exceed the combined expected role bound")
		}
		remaining -= len(selection.ExpectedConsumerRoles)
		if err := validateQuery(Request{Sender: selection.Sender, ExpectedConsumerRoles: selection.ExpectedConsumerRoles}); err != nil {
			return err
		}
		path := selection.RegistryPath
		if (path == "" && len(selection.RegistrySource) != 0) ||
			(path != "" && (!validRegistryPath(path) || len(selection.RegistrySource) > maxRegistryBytes)) {
			return fmt.Errorf("event route registry selection is outside bounds")
		}
		if path != "" {
			if registryPaths[path] {
				return fmt.Errorf("event routes cannot reuse a selected registry path")
			}
			registryPaths[path] = true
		}
	}
	return nil
}

func orderedPathDocuments(documents map[string]attachedDocument) []documentEvidence {
	paths := make([]string, 0, len(documents))
	for path := range documents {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	files := make([]DocumentSource, len(paths))
	for i, path := range paths {
		files[i].Path = path
	}
	return selectedDocumentProofs(files, documents)
}

func buildPathNativeRoute(spine projectsnapshot.Envelope, documents map[string]attachedDocument,
	selectedDocs []documentEvidence, selection DeclaredRouteInput) (eventReport, error) {
	registry, proof, err := bindRegistry(spine, selection.RegistryPath, selection.RegistrySource)
	if err != nil {
		return eventReport{}, err
	}
	report := newEventReport(spine, selection.Sender, proof)
	report.SelectedRegistryPath, report.SelectedDocuments = selection.RegistryPath, selectedDocs
	if err := report.connect(documents, selection.ExpectedConsumerRoles, selection.Sender, registry); err != nil {
		return eventReport{}, err
	}
	return report, nil
}

func (g *pathRouteGraph) addNativeRoute(report eventReport) error {
	// Preserve the native artifact's complete bytes and native report seal as
	// separate identities; re-encoding the still-blank seal is its preimage.
	wire, err := sealReport(report)
	if err != nil {
		return err
	}
	preimage, err := encodeCanonical(report)
	if err != nil {
		return err
	}
	from, err := g.recordPathEndpoint(report.Sender)
	if err != nil {
		return err
	}
	route := pathRouteEvidence{
		ConsumerRoles: make([]pathRouteRole, 0, len(report.Consumers)), DeclaredTransportID: report.DeclaredTransportID,
		EventName: report.EventName, NativeArtifactSHA256: rawDigest(wire), NativeReportSHA256: domainDigest(reportDomain, preimage),
		Registry: report.Registry, SelectedRegistryPath: report.SelectedRegistryPath, Sender: report.SelectedSender, SenderNodeID: from,
	}
	for _, consumer := range report.Consumers {
		role, err := g.addConsumerEdge(from, report.Registry, consumer)
		if err != nil {
			return err
		}
		route.ConsumerRoles = append(route.ConsumerRoles, role)
	}
	g.Routes = append(g.Routes, route)
	return nil
}

func (g *pathRouteGraph) recordPathEndpoint(node *endpointEvidence) (string, error) {
	if node == nil {
		return "", nil
	}
	if node.NodeID == "" {
		return "", fmt.Errorf("event route endpoint lacks native node identity")
	}
	if prior := g.Nodes[node.NodeID]; prior != nil && *prior != *node {
		return "", fmt.Errorf("event route endpoint identity has divergent native evidence")
	}
	g.Nodes[node.NodeID] = node
	return node.NodeID, nil
}

func (g *pathRouteGraph) addConsumerEdge(from string, registry *registryEvidence, consumer consumerBinding) (pathRouteRole, error) {
	to, err := g.recordPathEndpoint(consumer.Receiver)
	if err != nil {
		return pathRouteRole{}, err
	}
	role := pathRouteRole{ReasonCode: consumer.ReasonCode, ReceiverNodeID: to, Role: consumer.Role, Status: consumer.Status}
	binding := consumer.Binding
	if consumer.Status == "unknown" && binding == nil {
		return role, nil
	}
	if consumer.Status != "declared_match" || binding == nil || registry == nil || from == "" || to == "" ||
		binding.EdgeID == "" || binding.FromNodeID != from || binding.ToNodeID != to || binding.Relation != "declared_event_binding" {
		return pathRouteRole{}, fmt.Errorf("native event binding and exact selected witnesses disagree")
	}
	role.EdgeID = binding.EdgeID
	g.Edges = append(g.Edges, pathEdge{
		Association: registry, EdgeID: binding.EdgeID, FromNodeID: from, Relation: binding.Relation, Role: consumer.Role, ToNodeID: to,
	})
	return role, nil
}
