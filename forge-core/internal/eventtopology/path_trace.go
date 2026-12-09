package eventtopology

import (
	"bytes"
	"cmp"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

const maxPathSeeds = 8

// DeclaredPathRequest selects exact AsyncAPI and association files from one
// bounded source capture. Nothing is fetched or inferred from names alone.
// All inputs must remain stable during projection or replay.
type DeclaredPathRequest struct {
	ProjectProduction []byte
	Documents         []DocumentSource
	Routes            []DeclaredRouteInput
	HandoffPath       string
	HandoffSource     []byte
	Seeds             []Endpoint
}

// TraceDeclaredEventPaths traverses only verified declaration relationships.
// A path is not an observed event delivery or a complete change impact result.
func TraceDeclaredEventPaths(request DeclaredPathRequest) ([]byte, error) {
	if err := validatePathRequest(request); err != nil {
		return nil, err
	}
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("event impact source capture: %w", err)
	}
	spine := capture.Envelope()
	documents, err := bindAsyncDocuments(request.Documents, request.ProjectProduction, spine.EnvelopeSHA256)
	if err != nil {
		return nil, err
	}
	routes, err := projectPathRoutes(spine, documents, request.Routes)
	if err != nil {
		return nil, err
	}
	handoffs, err := projectPathHandoffs(spine, documents, request.HandoffPath, request.HandoffSource)
	if err != nil {
		return nil, err
	}
	report := newDeclaredPathReport(spine)
	report.Documents, err = pathDocumentWitnesses(spine, request.Documents, documents)
	if err != nil {
		return nil, err
	}
	report.Handoffs, report.Routes = handoffs.Evidence, routes.Routes
	if err := projectDeclaredGraph(&report, routes, handoffs, documents, request.Seeds); err != nil {
		return nil, err
	}
	return sealDeclaredPathReport(report)
}

// ReplayDeclaredEventPaths reconstructs every native observation, proof,
// association, and exact path; expected bytes never supply a graph.
func ReplayDeclaredEventPaths(expected []byte, request DeclaredPathRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected declared event path report outside bounds")
	}
	actual, err := TraceDeclaredEventPaths(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("declared event path report is not the exact proof-bound reconstruction")
	}
	return nil
}

func validatePathRequest(request DeclaredPathRequest) error {
	if err := validatePathRouteSelections(request.Routes); err != nil {
		return err
	}
	first := request.Routes[0]
	if err := validateQuery(Request{Documents: request.Documents, Sender: first.Sender, ExpectedConsumerRoles: first.ExpectedConsumerRoles}); err != nil {
		return err
	}
	if len(request.Seeds) == 0 || len(request.Seeds) > maxPathSeeds {
		return fmt.Errorf("event path request requires 1..%d seeds", maxPathSeeds)
	}
	for i, seed := range request.Seeds {
		if !validEndpoint(seed) || i > 0 && comparePathEndpoints(request.Seeds[i-1], seed) >= 0 {
			return fmt.Errorf("event path seeds must be valid, distinct and sorted")
		}
	}
	return separatePathSourceRoles(request)
}

func separatePathSourceRoles(request DeclaredPathRequest) error {
	used := make(map[string]bool, len(request.Documents)+len(request.Routes)+1)
	for _, document := range request.Documents {
		used[document.Path] = true
	}
	for _, route := range request.Routes {
		if route.RegistryPath == "" {
			continue
		}
		if used[route.RegistryPath] {
			return fmt.Errorf("event path registry overlaps another selected source role")
		}
		used[route.RegistryPath] = true
	}
	if request.HandoffPath != "" && used[request.HandoffPath] {
		return fmt.Errorf("event path handoff overlaps another selected source role")
	}
	return nil
}

func comparePathEndpoints(a, b Endpoint) int {
	if order := cmp.Compare(a.ApplicationID, b.ApplicationID); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Path, b.Path); order != 0 {
		return order
	}
	return cmp.Compare(a.OperationID, b.OperationID)
}
