package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const publishBindingAPI = "forgeos.governance.declared-go-event-publish-association/v1"

// The declaration references stable identities and raw peer bytes, never the
// capture or derived reports which include the declaration itself.
type publishDeclaration struct {
	APIVersion       string                `json:"api_version"`
	EventSender      declaredPublishSender `json:"event_sender"`
	GoCallEdgeID     string                `json:"go_call_edge_id"`
	GoTarget         publishGoTarget       `json:"go_target"`
	HTTPContract     publishSourceRef      `json:"http_contract"`
	HTTPRouteBinding publishSourceRef      `json:"http_route_binding"`
}

type declaredPublishSender struct {
	Endpoint            eventtopology.Endpoint `json:"endpoint"`
	SourceContentSHA256 string                 `json:"source_content_sha256"`
}

type publishGoTarget struct {
	Definition golexicalhttp.Evidence `json:"definition"`
	NodeID     string                 `json:"node_id"`
}

type publishSourceRef struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

func bindPublishDeclaration(entries []projectsnapshot.Entry, path string, raw []byte) (publishDeclaration, *bindingProof, error) {
	if path == "" && len(raw) == 0 {
		return publishDeclaration{}, nil, nil
	}
	if !validBindingPath(path) || !strings.HasSuffix(path, ".json") || len(raw) > maxBindingBytes {
		return publishDeclaration{}, nil, fmt.Errorf("publish association path or bytes outside declaration bounds")
	}
	entry, err := exactBindingEntry(entries, path)
	if err != nil {
		return publishDeclaration{}, nil, err
	}
	if len(raw) == 0 && (entry == nil || entry.Kind == "tracked_absent") {
		return publishDeclaration{}, nil, nil
	}
	if len(raw) == 0 || entry == nil {
		return publishDeclaration{}, nil, fmt.Errorf("publish association requires an exact captured preimage")
	}
	captured, err := bindPreimage(*entry, selectedFile{content: raw, profile: publishBindingAPI})
	if err != nil {
		return publishDeclaration{}, nil, err
	}
	declaration, err := decodePublishDeclaration(raw)
	if err != nil {
		return publishDeclaration{}, nil, err
	}
	return declaration, &bindingProof{
		Bytes: captured.Bytes, ContentSHA256: captured.ContentSHA256, EndByte: len(raw),
		EntrySHA256: captured.EntrySHA256, Path: captured.Path, PathSHA256: captured.PathSHA256,
	}, nil
}

func decodePublishDeclaration(raw []byte) (publishDeclaration, error) {
	var declaration publishDeclaration
	if len(raw) == 0 || len(raw) > maxBindingBytes || json.Unmarshal(raw, &declaration) != nil {
		return publishDeclaration{}, fmt.Errorf("invalid explicit publish association JSON")
	}
	exact, err := encodeCanonicalWire(declaration)
	if err != nil || !bytes.Equal(raw, exact) {
		return publishDeclaration{}, fmt.Errorf("publish association requires one exact canonical declaration")
	}
	if declaration.APIVersion != publishBindingAPI || !validPublishEndpoint(declaration.EventSender.Endpoint) ||
		!validPublishDigest(declaration.EventSender.SourceContentSHA256) ||
		!validPublishNativeID(declaration.GoCallEdgeID, "http-overlay-edge-") ||
		!validPublishNativeID(declaration.GoTarget.NodeID, "http-overlay-node-") ||
		!validImpactEvidence(impactEvidence(declaration.GoTarget.Definition)) ||
		!strings.HasSuffix(declaration.GoTarget.Definition.Path, ".go") ||
		!validPublishSource(declaration.HTTPContract) || !validPublishSource(declaration.HTTPRouteBinding) {
		return publishDeclaration{}, fmt.Errorf("unsupported explicit publish association fields")
	}
	return declaration, nil
}

func validPublishSource(value publishSourceRef) bool {
	return validBindingPath(value.Path) && validPublishDigest(value.ContentSHA256)
}

func validPublishNativeID(value, prefix string) bool {
	rest, found := strings.CutPrefix(value, prefix)
	return found && validPublishDigest(rest)
}

func validPublishDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	for i := range len(value) {
		c := value[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Keep the declaration's endpoint grammar aligned with the event registry;
// the selected receiver/send role is separately proved by event replay.
func validPublishEndpoint(endpoint eventtopology.Endpoint) bool {
	if !validPublishEventURN(endpoint.ApplicationID) || len(endpoint.OperationID) > 128 ||
		!validBindingPath(endpoint.OperationID) || strings.Contains(endpoint.OperationID, "/") ||
		!validBindingPath(endpoint.Path) {
		return false
	}
	for _, component := range strings.Split(endpoint.Path, "/") {
		if len(component) > 255 {
			return false
		}
	}
	return true
}

func validPublishEventURN(value string) bool {
	body, prefixed := strings.CutPrefix(value, "urn:")
	namespace, identifier, separated := strings.Cut(body, ":")
	if !prefixed || !separated || len(value) > 256 || len(namespace) < 2 || len(namespace) > 32 {
		return false
	}
	for i := range len(namespace) {
		c := namespace[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' && i > 0 && i < len(namespace)-1) {
			return false
		}
	}
	for _, component := range strings.Split(identifier, ":") {
		if component == "." || component == ".." || !bindingIdentifier(component) {
			return false
		}
	}
	return true
}

// Only the admitted direct lexical calls suffix can be associated with a
// publisher. Naming a visited node, test, handler or inferred callee is not
// sufficient; the chosen definition must occur in both native proof sets.
func matchPublishHTTP(http impactWire, d publishDeclaration) (*impactPath, bool, error) {
	if http.TraceStatus != "lexical_paths_observed" {
		return nil, false, nil
	}
	if http.APIVersion != impactAPI || http.Binding == nil || http.Contract == nil {
		return nil, false, fmt.Errorf("observed HTTP trace lacks exact native contract or binding")
	}
	if d.HTTPContract != (publishSourceRef{ContentSHA256: http.Contract.ContentSHA256, Path: http.Contract.Path}) ||
		d.HTTPRouteBinding != (publishSourceRef{ContentSHA256: http.Binding.ContentSHA256, Path: http.Binding.Path}) {
		return nil, false, nil
	}
	selected, err := findPublishCallPath(http.Paths, d)
	if err != nil || selected == nil {
		return nil, false, err
	}
	if !validPublishHTTPPrefix(http, *selected) {
		return nil, false, fmt.Errorf("selected HTTP call path has inconsistent native topology")
	}
	target, err := findPublishTarget(http.NativeNodes, d.GoTarget.NodeID, http.ProjectID)
	if err != nil {
		return nil, false, err
	}
	definition := d.GoTarget.Definition
	if !slices.Contains(target.Evidence, definition) ||
		!slices.Contains(selected.Steps[2].SourceRanges, impactEvidence(definition)) {
		return nil, false, nil
	}
	return selected, true, nil
}

func findPublishCallPath(paths []impactPath, d publishDeclaration) (*impactPath, error) {
	var selected *impactPath
	var seenTarget, seenEdge bool
	for i := range paths {
		candidate := &paths[i]
		target := candidate.TargetNodeID == d.GoTarget.NodeID
		if target && (len(candidate.Steps) == 0 || len(candidate.Steps) > 3) {
			return nil, fmt.Errorf("invalid native path to selected publish target")
		}
		edge := len(candidate.Steps) == 3 && candidate.Steps[2].EdgeID == d.GoCallEdgeID
		if target && seenTarget || edge && seenEdge {
			return nil, fmt.Errorf("ambiguous HTTP publish target or calls edge")
		}
		seenTarget, seenEdge = seenTarget || target, seenEdge || edge
		if target && edge {
			selected = candidate
		}
	}
	return selected, nil
}

func validPublishHTTPPrefix(http impactWire, selected impactPath) bool {
	if len(selected.Steps) != 3 {
		return false
	}
	route, implementation, call := selected.Steps[0], selected.Steps[1], selected.Steps[2]
	anchor := impactEvidence{
		ContentSHA256: http.Binding.ContentSHA256, Path: http.Binding.Path,
		StartByte: http.Binding.StartByte, EndByte: http.Binding.EndByte,
	}
	return route.Relation == "declared_route_binding" && route.Direction == "forward" &&
		validPublishNativeID(route.EdgeID, "contract-binding-") &&
		validPublishNativeID(route.FromNodeID, "contract-operation-") &&
		route.FromNodeID == http.Contract.NodeID && len(route.SourceRanges) == 1 && route.SourceRanges[0] == anchor &&
		validPublishNativeID(route.ToNodeID, "http-overlay-node-") &&
		implementation.Relation == "implements" && implementation.Direction == "reverse" &&
		validPublishNativeID(implementation.EdgeID, "http-overlay-edge-") &&
		implementation.FromNodeID == route.ToNodeID &&
		validPublishNativeID(implementation.ToNodeID, "http-overlay-node-") &&
		call.Relation == "calls" && call.Direction == "forward" &&
		validPublishNativeID(call.EdgeID, "http-overlay-edge-") &&
		validPublishNativeID(call.ToNodeID, "http-overlay-node-") &&
		call.FromNodeID == implementation.ToNodeID && call.ToNodeID == selected.TargetNodeID
}

func findPublishTarget(nodes []golexicalhttp.OverlayNode, target, project string) (*golexicalhttp.OverlayNode, error) {
	var selected *golexicalhttp.OverlayNode
	for i := range nodes {
		node := &nodes[i]
		if node.NodeID != target {
			continue
		}
		if selected != nil || node.NodeType != "symbol" || node.ProjectID != project ||
			node.IdentityProfile != "go-package-function-lexical-v1" && node.IdentityProfile != "go-interface-method-declaration-lexical-v1" {
			return nil, fmt.Errorf("HTTP publish target has ambiguous or unsupported native identity")
		}
		selected = node
	}
	if selected == nil {
		return nil, fmt.Errorf("HTTP direct call target lacks native declaration proof")
	}
	return selected, nil
}
