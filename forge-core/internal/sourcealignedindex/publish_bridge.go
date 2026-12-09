package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
)

// HTTPEventBridgeRequest selects two bounded lexical observations and one
// explicit publish association from one capture. It supplies no graph or
// publication result. Inputs must remain stable during derivation and replay.
type HTTPEventBridgeRequest struct {
	ProjectProduction  []byte
	HTTPSelector       ContractOperation
	RouteBindingPath   string
	RouteBindingSource []byte
	AssociationPath    string
	AssociationSource  []byte
	Event              EventBridgeInput
}

// TraceHTTPEventBridge derives a declared cross-surface impact path, not an
// actual publication, runtime call graph, or complete event-consumer report.
func TraceHTTPEventBridge(index *ExtendedProjection, request HTTPEventBridgeRequest) ([]byte, error) {
	captured, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("HTTP/event bridge project capture: %w", err)
	}
	http, nativeHTTP, err := projectPublishHTTP(index, request)
	if err != nil {
		return nil, err
	}
	if err := separatePublishAssociationPaths(index, request); err != nil {
		return nil, err
	}
	spine := captured.Envelope()
	declaration, witness, err := bindPublishDeclaration(spine.Snapshot.SourceManifest.Entries, request.AssociationPath, request.AssociationSource)
	if err != nil {
		return nil, fmt.Errorf("HTTP/event association: %w", err)
	}
	event, err := projectPublishEvent(spine, request.ProjectProduction, request.Event)
	if err != nil {
		return nil, err
	}
	report := newHTTPEventBridgeWire(spine, nativeHTTP, bridgeNativeIdentity{event.ArtifactSHA256, event.ReportSHA256}, witness)
	if err := composeHTTPEventLink(&report, http, event, declaration); err != nil {
		return nil, err
	}
	return sealHTTPEventBridge(report)
}

// ReplayHTTPEventBridge cold-rebuilds the source index and independently
// reconstructs the joined report. Expected bytes supply no associations.
func ReplayHTTPEventBridge(expected []byte, indexInput ExtendedRequest, request HTTPEventBridgeRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected HTTP/event bridge report outside bounds")
	}
	if !bytes.Equal(indexInput.ProjectProduction, request.ProjectProduction) {
		return fmt.Errorf("HTTP/event cold replay requires the same exact index and bridge capture")
	}
	index, err := BuildExtended(indexInput)
	if err != nil {
		return err
	}
	actual, err := TraceHTTPEventBridge(index, request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("HTTP/event bridge report is not the exact proof-bound reconstruction")
	}
	return nil
}

func projectPublishHTTP(index *ExtendedProjection, request HTTPEventBridgeRequest) (impactWire, bridgeNativeIdentity, error) {
	raw, err := TraceContractImpact(index, ContractImpactRequest{
		ProjectProduction: request.ProjectProduction, Selector: request.HTTPSelector,
		BindingPath: request.RouteBindingPath, BindingSource: request.RouteBindingSource,
	})
	if err != nil {
		return impactWire{}, bridgeNativeIdentity{}, fmt.Errorf("HTTP/event bridge native HTTP: %w", err)
	}
	var http impactWire
	if json.Unmarshal(raw, &http) != nil || http.APIVersion != impactAPI ||
		http.ImpactStatus != "unknown" || http.FreshnessStatus != "unknown" || !http.RequiresInvestigation {
		return impactWire{}, bridgeNativeIdentity{}, fmt.Errorf("HTTP/event bridge requires an exact advisory HTTP report")
	}
	return http, bridgeNativeIdentity{rawDigest(raw), http.ReportSHA256}, nil
}

func composeHTTPEventLink(report *httpEventBridgeWire, http impactWire, event eventPublishProjection, declaration publishDeclaration) error {
	switch {
	case http.ProjectID != report.ProjectID || http.SourceEnvelopeSHA256 != report.SourceEnvelopeSHA256:
		return fmt.Errorf("native HTTP report does not share the exact bridge capture")
	case http.IndexSourceEnvelopeSHA256 != report.SourceEnvelopeSHA256:
		report.Unknown = append(report.Unknown, "index_not_bound_to_supplied_capture")
		return nil
	case report.Association == nil:
		report.Unknown = append(report.Unknown, "explicit_publish_association_not_observed")
		return nil
	}
	prefix, matched, err := matchPublishHTTP(http, declaration)
	if err != nil {
		return err
	}
	if !matched {
		report.Unknown = append(report.Unknown, "declared_native_http_call_not_observed")
		return nil
	}
	suffix, err := event.matchSender(declaration.EventSender)
	if err != nil {
		return err
	}
	if suffix == nil {
		report.Unknown = append(report.Unknown, "declared_event_sender_not_bound_to_selected_route_and_seed")
		return nil
	}
	bridge, err := newDeclaredPublishEdge(*report.Association, report.ProjectID, prefix.TargetNodeID, suffix.SeedNodeID)
	if err != nil {
		return err
	}
	report.Bridge, report.HTTPPrefix, report.EventMatch = &bridge, prefix, suffix
	if len(suffix.Paths) == 0 {
		report.TraceStatus = "declared_publisher_link_observed"
		report.Unknown = append(report.Unknown, "no_bound_downstream_event_path_observed")
	} else {
		report.TraceStatus = "declared_cross_surface_paths_observed"
	}
	return nil
}

func separatePublishAssociationPaths(index *ExtendedProjection, request HTTPEventBridgeRequest) error {
	path := request.AssociationPath
	if path == "" {
		return nil
	}
	if path == request.RouteBindingPath || path == request.Event.HandoffPath {
		return fmt.Errorf("publish association overlaps another selected declaration role")
	}
	for _, proof := range index.view.MatchedPreimages {
		if proof.Path == path {
			return fmt.Errorf("publish association overlaps a selected index preimage")
		}
	}
	for _, document := range request.Event.Documents {
		if document.Path == path {
			return fmt.Errorf("publish association overlaps a selected event document")
		}
	}
	for _, route := range request.Event.Routes {
		if route.RegistryPath == path {
			return fmt.Errorf("publish association overlaps a selected event registry")
		}
	}
	return nil
}
