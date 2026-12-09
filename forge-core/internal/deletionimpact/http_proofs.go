package deletionimpact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

const (
	nativeHTTPAPI     = "forgeos.governance.source-bound-http-contract-impact-prescan/v1"
	nativeHTTPDomain  = "forgeos.governance.source-bound-http-contract-impact-prescan.v1\x00"
	httpOverlayNode   = "http-overlay-node-"
	httpOverlayEdge   = "http-overlay-edge-"
	httpPackageFunc   = "go-package-function-lexical-v1"
	httpInterfaceDecl = "go-interface-method-declaration-lexical-v1"
	httpTestFunc      = "go-test-function-lexical-v1"
	httpServeMux      = "go-serve-mux-lexical-operation-v1"
)

// The private canonical mirror is populated only from a locally reconstructed
// native HTTP wire. Neither the declaration nor a replay expectation supplies
// the HTTP paths or native test references.
type httpEvidence struct {
	Identity artifactIdentity
	wire     nativeHTTPWire
}

type nativeHTTPWire struct {
	APIVersion                string                               `json:"api_version"`
	Binding                   *nativeHTTPBinding                   `json:"binding"`
	Canonicalization          string                               `json:"canonicalization"`
	Contract                  *nativeHTTPContract                  `json:"contract"`
	FreshnessStatus           string                               `json:"freshness_status"`
	GoArtifactSHA256          string                               `json:"go_artifact_sha256"`
	ImpactStatus              string                               `json:"impact_status"`
	IndexSHA256               string                               `json:"index_sha256"`
	IndexSourceEnvelopeSHA256 string                               `json:"index_source_envelope_sha256"`
	NativeNodes               []golexicalhttp.OverlayNode          `json:"native_nodes"`
	Paths                     []httpPathProof                      `json:"paths"`
	ProjectID                 string                               `json:"project_id"`
	ReportSHA256              string                               `json:"report_sha256"`
	RequiresInvestigation     bool                                 `json:"requires_investigation"`
	Selector                  sourcealignedindex.ContractOperation `json:"selector"`
	SourceEnvelopeSHA256      string                               `json:"source_envelope_sha256"`
	TestReferences            []golexicalhttp.OverlayTestReference `json:"test_references"`
	TraceStatus               string                               `json:"trace_status"`
	Unknown                   []string                             `json:"unknown_reason_codes"`
}

type nativeHTTPBinding struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
	StartByte     int    `json:"start_byte"`
}

type nativeHTTPContract struct {
	ArtifactSHA256 string `json:"artifact_sha256"`
	ContentSHA256  string `json:"content_sha256"`
	NodeID         string `json:"node_id"`
	Path           string `json:"path"`
	Range          struct {
		EndByte   int `json:"end_byte"`
		StartByte int `json:"start_byte"`
	} `json:"range"`
}

func projectHTTP(index *sourcealignedindex.ExtendedProjection, req Request, capture *sourceevidence.Capture) (httpEvidence, error) {
	if !validDeleteSelector(req.Selector) {
		return httpEvidence{}, fmt.Errorf("deletion impact requires an exact literal DELETE operation selector")
	}
	raw, err := sourcealignedindex.TraceContractImpact(index, sourcealignedindex.ContractImpactRequest{
		ProjectProduction: req.Index.ProjectProduction, Selector: req.Selector,
		BindingPath: req.RouteBindingPath, BindingSource: req.RouteBindingSource,
	})
	if err != nil {
		return httpEvidence{}, fmt.Errorf("deletion impact native HTTP prescan: %w", err)
	}
	view, err := decodeNativeHTTP(raw, req.Selector, capture.Anchor())
	if err != nil {
		return httpEvidence{}, err
	}
	if err := view.validateSources(req, capture); err != nil {
		return httpEvidence{}, err
	}
	return httpEvidence{
		Identity: artifactIdentity{ArtifactSHA256: rawDigest(raw), ReportSHA256: view.ReportSHA256}, wire: view,
	}, nil
}

func decodeNativeHTTP(raw []byte, selector sourcealignedindex.ContractOperation, anchor sourceevidence.Anchor) (nativeHTTPWire, error) {
	var view nativeHTTPWire
	if len(raw) == 0 || len(raw) > maxWireBytes || json.Unmarshal(raw, &view) != nil {
		return nativeHTTPWire{}, fmt.Errorf("deletion impact native HTTP wire is invalid or outside bounds")
	}
	canonical, err := encodeCanonical(view)
	if err != nil || !bytes.Equal(canonical, raw) {
		return nativeHTTPWire{}, fmt.Errorf("deletion impact requires the closed canonical native HTTP wire")
	}
	if !validDeleteSelector(selector) || view.APIVersion != nativeHTTPAPI || view.Canonicalization != "forgeos.canonical-json/v1" ||
		view.FreshnessStatus != "unknown" || view.ImpactStatus != "unknown" || !view.RequiresInvestigation ||
		!validDigest(view.IndexSHA256) || !validDigest(view.GoArtifactSHA256) || view.Selector != selector ||
		view.ProjectID != anchor.ProjectID || view.SourceEnvelopeSHA256 != anchor.EnvelopeSHA256 ||
		view.IndexSourceEnvelopeSHA256 != anchor.EnvelopeSHA256 {
		return nativeHTTPWire{}, fmt.Errorf("deletion impact requires advisory HTTP evidence from the exact index capture")
	}
	if err := view.validateStatus(); err != nil {
		return nativeHTTPWire{}, err
	}
	claimed := view.ReportSHA256
	view.ReportSHA256 = ""
	preimage, err := encodeCanonical(view)
	if err != nil || claimed != domainDigest(nativeHTTPDomain, preimage) {
		return nativeHTTPWire{}, fmt.Errorf("deletion impact native HTTP report seal does not match")
	}
	view.ReportSHA256 = claimed
	return view, nil
}

func (view nativeHTTPWire) validateStatus() error {
	if view.NativeNodes == nil || view.Paths == nil || view.TestReferences == nil || len(view.Unknown) == 0 ||
		!slices.IsSorted(view.Unknown) {
		return fmt.Errorf("deletion impact native HTTP report lacks closed observation collections")
	}
	for i, code := range view.Unknown {
		if code == "" || i > 0 && code == view.Unknown[i-1] {
			return fmt.Errorf("deletion impact native HTTP report has invalid unknown reasons")
		}
	}
	switch view.TraceStatus {
	case "unknown":
		if len(view.Paths) == 0 && len(view.NativeNodes) == 0 && len(view.TestReferences) == 0 {
			return nil
		}
	case "lexical_paths_observed":
		if view.Contract != nil && view.Binding != nil && len(view.Paths) >= 2 && len(view.NativeNodes) >= 2 {
			return nil
		}
	}
	return fmt.Errorf("deletion impact native HTTP trace status and paths are inconsistent")
}

func (view nativeHTTPWire) validateSources(req Request, capture *sourceevidence.Capture) error {
	if view.Contract != nil {
		contract := *view.Contract
		proof := golexicalhttp.Evidence{Path: contract.Path, ContentSHA256: contract.ContentSHA256,
			StartByte: contract.Range.StartByte, EndByte: contract.Range.EndByte}
		if !validDigest(contract.ArtifactSHA256) || !httpNativeID(contract.NodeID, "contract-operation-") ||
			contract.Path != req.Index.HTTP.Path || contract.ContentSHA256 != rawDigest(req.Index.HTTP.Source) ||
			!capturedHTTPRange(capture, proof) {
			return fmt.Errorf("deletion impact native HTTP operation does not bind the selected contract source")
		}
	}
	if view.Binding != nil {
		binding := *view.Binding
		entry, ok := capture.Witness(binding.Path)
		if !ok || binding.Path != req.RouteBindingPath || binding.Bytes != int64(len(req.RouteBindingSource)) ||
			binding.ContentSHA256 != rawDigest(req.RouteBindingSource) || binding.Bytes != entry.Bytes ||
			binding.ContentSHA256 != entry.ContentSHA256 || binding.EntrySHA256 != entry.EntrySHA256 ||
			binding.PathSHA256 != entry.PathSHA256 || binding.StartByte != 0 || int64(binding.EndByte) != entry.Bytes || entry.Bytes <= 0 {
			return fmt.Errorf("deletion impact native HTTP binding does not bind the selected declaration source")
		}
	}
	return nil
}

func capturedHTTPRange(capture *sourceevidence.Capture, proof golexicalhttp.Evidence) bool {
	witness, ok := capture.Witness(proof.Path)
	return ok && proof.ContentSHA256 == witness.ContentSHA256 && proof.StartByte >= 0 &&
		proof.EndByte > proof.StartByte && int64(proof.EndByte) <= witness.Bytes
}

func httpNativeID(id, prefix string) bool {
	digest, ok := strings.CutPrefix(id, prefix)
	return ok && validDigest(digest)
}

func matchHTTP(report httpEvidence, decl associationDeclaration, capture *sourceevidence.Capture) (*httpLinkEvidence, error) {
	view := report.wire
	if err := view.validateStatus(); err != nil {
		return nil, err
	}
	if view.TraceStatus == "unknown" {
		return nil, nil
	}
	walk, err := validateHTTPWalk(view, capture)
	if err != nil {
		return nil, err
	}
	if view.Selector != decl.DeleteOperation ||
		decl.HTTPContract != (fileLocator{ContentSHA256: view.Contract.ContentSHA256, Path: view.Contract.Path}) ||
		decl.HTTPRouteBinding != (fileLocator{ContentSHA256: view.Binding.ContentSHA256, Path: view.Binding.Path}) {
		return nil, nil
	}
	selected, ok := walk.calls[decl.GoCallEdgeID]
	if !ok || selected.TargetNodeID != decl.GoTarget.NodeID {
		return nil, nil
	}
	target := walk.nodes[selected.TargetNodeID]
	if target.IdentityProfile != httpPackageFunc || !slices.Contains(target.Evidence, decl.GoTarget.Definition) ||
		!slices.Contains(selected.Steps[2].SourceRanges, decl.GoTarget.Definition) {
		return nil, nil
	}
	return &httpLinkEvidence{GoTarget: decl.GoTarget, Path: selected, TestReferences: slices.Clone(view.TestReferences)}, nil
}

type httpWalk struct {
	nodes map[string]golexicalhttp.OverlayNode
	calls map[string]httpPathProof
	tests map[string]httpStepProof
}

func validateHTTPWalk(view nativeHTTPWire, capture *sourceevidence.Capture) (httpWalk, error) {
	if view.TraceStatus != "lexical_paths_observed" || view.Binding == nil || view.Contract == nil {
		return httpWalk{}, fmt.Errorf("deletion impact native HTTP walk lacks an observed declared route")
	}
	walk := httpWalk{nodes: make(map[string]golexicalhttp.OverlayNode, len(view.NativeNodes)),
		calls: make(map[string]httpPathProof), tests: make(map[string]httpStepProof)}
	for _, node := range view.NativeNodes {
		if !validHTTPNode(node, view.ProjectID, capture) || walk.nodes[node.NodeID].NodeID != "" {
			return httpWalk{}, fmt.Errorf("deletion impact native HTTP walk has invalid or ambiguous nodes")
		}
		walk.nodes[node.NodeID] = node
	}
	route, handler, err := httpWalkRoots(view, walk.nodes)
	if err != nil {
		return httpWalk{}, err
	}
	targets := make(map[string]bool, len(view.Paths))
	suffixIDs := make(map[string]bool, len(view.Paths))
	for _, path := range view.Paths {
		if err := walk.addPath(path, route, handler, targets, suffixIDs, capture); err != nil {
			return httpWalk{}, err
		}
	}
	if err := walk.validateTestReferences(view.TestReferences, route.ToNodeID, view.Selector.Path); err != nil {
		return httpWalk{}, err
	}
	return walk, nil
}

func validHTTPNode(node golexicalhttp.OverlayNode, project string, capture *sourceevidence.Capture) bool {
	if node.ProjectID != project || !httpNativeID(node.NodeID, httpOverlayNode) ||
		!validHTTPGoRanges(capture, node.Evidence) || slices.Contains(node.Components, "") {
		return false
	}
	switch node.IdentityProfile {
	case httpPackageFunc:
		return node.NodeType == "symbol" && len(node.Components) == 4
	case httpInterfaceDecl:
		return node.NodeType == "symbol" && len(node.Components) == 5
	case httpTestFunc:
		return node.NodeType == "test" && len(node.Components) == 4 && strings.HasPrefix(node.Components[3], "Test")
	case httpServeMux:
		return node.NodeType == "api" && len(node.Components) == 6
	default:
		return false
	}
}

func validHTTPGoRanges(capture *sourceevidence.Capture, ranges []golexicalhttp.Evidence) bool {
	if len(ranges) == 0 {
		return false
	}
	for _, proof := range ranges {
		if !strings.HasSuffix(proof.Path, ".go") || !capturedHTTPRange(capture, proof) {
			return false
		}
	}
	return true
}

func httpWalkRoots(view nativeHTTPWire, nodes map[string]golexicalhttp.OverlayNode) (httpStepProof, httpStepProof, error) {
	var route, handler httpStepProof
	for _, path := range view.Paths {
		switch {
		case len(path.Steps) == 1:
			if route.EdgeID != "" {
				return route, handler, fmt.Errorf("ambiguous native HTTP declared route")
			}
			route = path.Steps[0]
		case len(path.Steps) == 2 && path.Steps[1].Relation == "implements":
			if handler.EdgeID != "" {
				return route, handler, fmt.Errorf("ambiguous native HTTP route implementation")
			}
			handler = path.Steps[1]
		}
	}
	api := nodes[route.ToNodeID]
	anchor := golexicalhttp.Evidence{Path: view.Binding.Path, ContentSHA256: view.Binding.ContentSHA256,
		StartByte: view.Binding.StartByte, EndByte: view.Binding.EndByte}
	if route.Direction != "forward" || route.Relation != "declared_route_binding" ||
		!httpNativeID(route.EdgeID, "contract-binding-") || route.FromNodeID != view.Contract.NodeID ||
		len(route.SourceRanges) != 1 || route.SourceRanges[0] != anchor || api.IdentityProfile != httpServeMux ||
		api.Components[4] != view.Selector.Method || api.Components[5] != view.Selector.Path {
		return route, handler, fmt.Errorf("deletion impact native HTTP declared route is inconsistent")
	}
	if handler.Direction != "reverse" || !httpNativeID(handler.EdgeID, httpOverlayEdge) || handler.FromNodeID != route.ToNodeID ||
		nodes[handler.ToNodeID].IdentityProfile != httpPackageFunc {
		return route, handler, fmt.Errorf("deletion impact native HTTP route lacks an exact handler implementation")
	}
	return route, handler, nil
}

func (walk httpWalk) addPath(path httpPathProof, route, handler httpStepProof, targets, suffixIDs map[string]bool, capture *sourceevidence.Capture) error {
	steps := path.Steps
	if len(steps) < 1 || len(steps) > 3 || !sameHTTPStep(steps[0], route) ||
		steps[len(steps)-1].ToNodeID != path.TargetNodeID || targets[path.TargetNodeID] {
		return fmt.Errorf("deletion impact native HTTP path has invalid or ambiguous route topology")
	}
	targets[path.TargetNodeID] = true
	if len(steps) == 1 {
		return nil
	}
	suffix := steps[len(steps)-1]
	if !httpNativeID(suffix.EdgeID, httpOverlayEdge) || suffixIDs[suffix.EdgeID] || !validHTTPGoRanges(capture, suffix.SourceRanges) {
		return fmt.Errorf("deletion impact native HTTP path ends with invalid or ambiguous source evidence")
	}
	suffixIDs[suffix.EdgeID] = true
	node := walk.nodes[path.TargetNodeID]
	switch {
	case len(steps) == 2 && sameHTTPStep(suffix, handler):
		return nil
	case len(steps) == 2 && suffix.Relation == "depends_on" && suffix.Direction == "reverse" &&
		suffix.FromNodeID == route.ToNodeID && node.IdentityProfile == httpTestFunc:
		walk.tests[suffix.EdgeID] = suffix
		return nil
	case len(steps) == 3 && sameHTTPStep(steps[1], handler) && suffix.Relation == "calls" &&
		suffix.Direction == "forward" && suffix.FromNodeID == handler.ToNodeID && node.NodeType == "symbol":
		walk.calls[suffix.EdgeID] = path
		return nil
	default:
		return fmt.Errorf("deletion impact native HTTP path has an unsupported lexical suffix")
	}
}

func sameHTTPStep(a, b httpStepProof) bool {
	return a.Direction == b.Direction && a.EdgeID == b.EdgeID && a.FromNodeID == b.FromNodeID &&
		a.Relation == b.Relation && a.ToNodeID == b.ToNodeID && slices.Equal(a.SourceRanges, b.SourceRanges)
}

func (walk httpWalk) validateTestReferences(refs []golexicalhttp.OverlayTestReference, apiID, muxPath string) error {
	witnessed := make(map[string]bool, len(walk.tests))
	unique := make(map[golexicalhttp.OverlayTestReference]bool, len(refs))
	for _, ref := range refs {
		step, ok := walk.tests[ref.ReferenceEdgeID]
		node := walk.nodes[ref.TestNodeID]
		if !ok || unique[ref] || ref.APINodeID != apiID || ref.TestNodeID != step.ToNodeID ||
			!httpNativeID(ref.TestSourceNodeID, "graph-node-") || !slices.Contains(node.Evidence, ref.TestDefinition) ||
			!slices.Contains(step.SourceRanges, ref.Source) || !slices.Contains(step.SourceRanges, ref.RequestHelper) ||
			!slices.Contains(step.SourceRanges, ref.TestServer) || !httpTestTarget(ref, muxPath) {
			return fmt.Errorf("deletion impact native HTTP test reference does not bind the selected route and source")
		}
		witnessed[ref.ReferenceEdgeID], unique[ref] = true, true
	}
	if len(witnessed) != len(walk.tests) {
		return fmt.Errorf("deletion impact native HTTP dependency lacks a lexical test reference")
	}
	return nil
}

func httpTestTarget(ref golexicalhttp.OverlayTestReference, muxPath string) bool {
	prefix := strings.HasSuffix(muxPath, "/") && strings.HasPrefix(ref.RequestTargetLiteral, muxPath)
	switch ref.RequestTargetShape {
	case "literal_path":
		return ref.RequestTargetLiteral == muxPath || prefix
	case "symbolic_local_suffix":
		return prefix && strings.HasSuffix(ref.RequestTargetLiteral, "/")
	default:
		return false
	}
}
