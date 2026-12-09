package sourcealignedindex

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"forgeos/forge-core/internal/golexicalhttp"
)

const (
	maxLiftedImpactPaths    = 4096
	maxLiftedImpactEvidence = 16_384
	maxLiftedImpactBytes    = 1 << 20
)

type impactEvidence struct {
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	Path          string `json:"path"`
	StartByte     int    `json:"start_byte"`
}

// Step endpoints are oriented in traversal order. Direction preserves how the
// exact edge was traversed; a reverse step does not assert a new directed edge.
type impactStep struct {
	Direction    string           `json:"direction"`
	EdgeID       string           `json:"edge_id"`
	FromNodeID   string           `json:"from_node_id"`
	Relation     string           `json:"relation"`
	SourceRanges []impactEvidence `json:"source_ranges"`
	ToNodeID     string           `json:"to_node_id"`
}

type impactPath struct {
	Steps        []impactStep `json:"steps"`
	TargetNodeID string       `json:"target_node_id"`
}

type impactNativeIndex struct {
	edges       map[string]golexicalhttp.OverlayEdge
	nodes       map[string]string
	usedEdges   map[string]bool
	apiID       string
	handlerID   string
	exposesID   string
	implementID string
	bytesLeft   int
	proofsLeft  int
}

// rewriteNativePaths gives exact package-rooted witnesses a distinct contract
// root using the supplied explicit declaration. It never discovers further
// edges, runs tests, or resolves concrete runtime callees.
func rewriteNativePaths(trace golexicalhttp.CompositeTrace, binding impactStep) ([]impactPath, error) {
	index, err := indexNativeImpact(trace, binding)
	if err != nil {
		return nil, err
	}
	paths := make([]impactPath, 0, len(trace.Paths))
	targets := make(map[string]bool, len(trace.Paths))
	for _, native := range trace.Paths {
		if len(native.Steps) < 1 || len(native.Steps) > 3 ||
			native.Steps[0].EdgeID != index.exposesID || native.Steps[0].Direction != "forward" ||
			targets[native.TargetNodeID] {
			return nil, fmt.Errorf("native impact witness has an invalid or ambiguous rooted path")
		}
		path, err := index.startPath(binding)
		if err != nil {
			return nil, err
		}
		for _, proof := range native.Steps[1:] {
			if err := index.appendStep(&path, proof.EdgeID, proof.Direction, len(native.Steps)); err != nil {
				return nil, err
			}
		}
		if path.TargetNodeID != native.TargetNodeID {
			return nil, fmt.Errorf("native impact witness target does not match its traversal")
		}
		targets[path.TargetNodeID] = true
		paths = append(paths, path)
	}
	if !targets[index.apiID] || !targets[index.handlerID] || len(index.usedEdges) != len(index.edges) {
		return nil, fmt.Errorf("native impact witnesses do not preserve the exact selected route trace")
	}
	slices.SortFunc(paths, func(a, b impactPath) int { return cmp.Compare(a.TargetNodeID, b.TargetNodeID) })
	return paths, nil
}

func indexNativeImpact(trace golexicalhttp.CompositeTrace, binding impactStep) (*impactNativeIndex, error) {
	route := trace.Route
	if route == nil || trace.Status != "lexical_paths_observed" ||
		len(trace.Paths) < 2 || len(trace.Paths) > maxLiftedImpactPaths ||
		len(trace.Edges) < 2 || len(trace.Edges) > maxLiftedImpactPaths ||
		len(trace.Nodes) < 2 || len(trace.Nodes) > maxLiftedImpactPaths+1 ||
		len(trace.TestReferences) > maxLiftedImpactEvidence {
		return nil, fmt.Errorf("native impact requires one bounded observed Go route trace")
	}
	index := &impactNativeIndex{
		edges:     make(map[string]golexicalhttp.OverlayEdge, len(trace.Edges)),
		nodes:     make(map[string]string, len(trace.Nodes)),
		usedEdges: make(map[string]bool, len(trace.Edges)), apiID: route.APINodeID,
		handlerID: route.HandlerNodeID, bytesLeft: maxLiftedImpactBytes, proofsLeft: maxLiftedImpactEvidence,
	}
	for _, node := range trace.Nodes {
		if !validImpactIdentifier(node.NodeID) || node.NodeType == "" || index.nodes[node.NodeID] != "" {
			return nil, fmt.Errorf("native impact route trace has ambiguous node identities")
		}
		index.nodes[node.NodeID] = node.NodeType
	}
	if err := index.validateBinding(binding, route.PackageNodeID); err != nil {
		return nil, err
	}
	for _, edge := range trace.Edges {
		if err := index.addEdge(edge, route.PackageNodeID, binding.EdgeID); err != nil {
			return nil, err
		}
	}
	if index.exposesID == "" || index.implementID == "" {
		return nil, fmt.Errorf("native impact route has no exact exposure and implementation anchors")
	}
	if err := index.validateTestReferences(trace.TestReferences); err != nil {
		return nil, err
	}
	index.usedEdges[index.exposesID] = true
	return index, nil
}

func (index *impactNativeIndex) validateBinding(binding impactStep, packageID string) error {
	if index.nodes[index.apiID] != "api" || index.nodes[index.handlerID] != "symbol" ||
		!validImpactIdentifier(packageID) || index.nodes[packageID] != "" ||
		binding.Direction != "forward" || binding.Relation != "declared_route_binding" ||
		!validImpactIdentifier(binding.EdgeID) || binding.ToNodeID != index.apiID ||
		!validImpactIdentifier(binding.FromNodeID) || binding.FromNodeID == packageID ||
		index.nodes[binding.FromNodeID] != "" || len(binding.SourceRanges) == 0 ||
		len(binding.SourceRanges) > index.proofsLeft {
		return fmt.Errorf("impact route binding does not connect a distinct contract to the selected Go API")
	}
	for _, proof := range binding.SourceRanges {
		if !validImpactEvidence(proof) {
			return fmt.Errorf("impact route binding has invalid source evidence")
		}
	}
	index.proofsLeft -= len(binding.SourceRanges)
	return nil
}

func (index *impactNativeIndex) addEdge(edge golexicalhttp.OverlayEdge, packageID, bindingID string) error {
	if !validImpactIdentifier(edge.EdgeID) || edge.EdgeID == bindingID ||
		index.edges[edge.EdgeID].EdgeID != "" || edge.Axis != "static_source" ||
		len(edge.Evidence) == 0 || len(edge.Evidence) > index.proofsLeft {
		return fmt.Errorf("native impact trace has an invalid or duplicate lexical edge")
	}
	switch edge.Relation {
	case "exposes":
		if edge.SourceRole != "compile" || edge.Discriminator != "literal-serve-mux-registration" ||
			edge.FromID != packageID || edge.ToID != index.apiID || index.exposesID != "" {
			return fmt.Errorf("native impact trace has an invalid or ambiguous exposure anchor")
		}
		index.exposesID = edge.EdgeID
	case "implements":
		if edge.SourceRole != "compile" || edge.Discriminator != "lexical-method-case" ||
			edge.FromID != index.handlerID || edge.ToID != index.apiID || index.implementID != "" {
			return fmt.Errorf("native impact trace has an invalid or ambiguous implementation anchor")
		}
		index.implementID = edge.EdgeID
	case "calls":
		if edge.SourceRole != "compile" || edge.Discriminator != "go-lexical-call:"+index.apiID ||
			edge.FromID != index.handlerID || index.nodes[edge.ToID] != "symbol" {
			return fmt.Errorf("native impact trace call is not lexically bound to the selected Go route")
		}
	case "depends_on":
		if edge.SourceRole != "test" || edge.Discriminator != "lexical-httptest-request-reference" ||
			index.nodes[edge.FromID] != "test" || edge.ToID != index.apiID {
			return fmt.Errorf("native impact trace has an invalid lexical test reference")
		}
	default:
		return fmt.Errorf("native impact trace includes an unsupported lexical relation")
	}
	for _, proof := range edge.Evidence {
		if !validImpactEvidence(impactEvidence(proof)) {
			return fmt.Errorf("native impact trace contains invalid source evidence")
		}
	}
	index.proofsLeft -= len(edge.Evidence)
	index.edges[edge.EdgeID] = edge
	return nil
}

func (index *impactNativeIndex) validateTestReferences(refs []golexicalhttp.OverlayTestReference) error {
	available := make(map[string]map[golexicalhttp.Evidence]bool)
	for id, edge := range index.edges {
		if edge.Relation != "depends_on" {
			continue
		}
		evidence := make(map[golexicalhttp.Evidence]bool, len(edge.Evidence))
		for _, proof := range edge.Evidence {
			evidence[proof] = true
		}
		available[id] = evidence
	}
	selected := make(map[string]struct{}, len(available))
	for _, ref := range refs {
		edge := index.edges[ref.ReferenceEdgeID]
		if edge.Relation != "depends_on" || ref.APINodeID != index.apiID || ref.TestNodeID != edge.FromID ||
			!available[edge.EdgeID][ref.Source] {
			return fmt.Errorf("native impact test reference does not bind its lexical request proof")
		}
		selected[edge.EdgeID] = struct{}{}
	}
	for id, edge := range index.edges {
		if _, exists := selected[id]; edge.Relation == "depends_on" && !exists {
			return fmt.Errorf("native impact dependency lacks its exact lexical test reference")
		}
	}
	return nil
}

func (index *impactNativeIndex) startPath(binding impactStep) (impactPath, error) {
	cost := 0
	for _, proof := range binding.SourceRanges {
		cost += estimateImpactProofBytes(proof.Path)
	}
	if err := index.reserveStep(binding, cost); err != nil {
		return impactPath{}, err
	}
	binding.SourceRanges = slices.Clone(binding.SourceRanges)
	return impactPath{Steps: []impactStep{binding}, TargetNodeID: index.apiID}, nil
}

func (index *impactNativeIndex) appendStep(path *impactPath, id, direction string, total int) error {
	edge := index.edges[id]
	if !index.allowedSuffix(edge, direction, len(path.Steps), total) {
		return fmt.Errorf("native impact path attempted an unsupported lexical traversal")
	}
	from, to := edge.FromID, edge.ToID
	if direction == "reverse" {
		from, to = to, from
	}
	if from != path.TargetNodeID {
		return fmt.Errorf("native impact path lexical edges are not contiguous")
	}
	step := impactStep{Direction: direction, EdgeID: id, FromNodeID: from, Relation: edge.Relation, ToNodeID: to}
	cost := 0
	for _, proof := range edge.Evidence {
		cost += estimateImpactProofBytes(proof.Path)
	}
	if err := index.reserveStep(step, cost); err != nil {
		return err
	}
	step.SourceRanges = make([]impactEvidence, len(edge.Evidence))
	for i, proof := range edge.Evidence {
		step.SourceRanges[i] = impactEvidence(proof)
	}
	path.Steps, path.TargetNodeID = append(path.Steps, step), to
	index.usedEdges[id] = true
	return nil
}

func (index *impactNativeIndex) allowedSuffix(edge golexicalhttp.OverlayEdge, direction string, position, total int) bool {
	switch position {
	case 1:
		return direction == "reverse" &&
			(edge.EdgeID == index.implementID || total == 2 && edge.Relation == "depends_on")
	case 2:
		return direction == "forward" && edge.Relation == "calls"
	default:
		return false
	}
}

func (index *impactNativeIndex) reserveStep(step impactStep, proofBytes int) error {
	cost := proofBytes + 256 + len(step.EdgeID) + len(step.FromNodeID) + len(step.ToNodeID)
	if cost > index.bytesLeft {
		return fmt.Errorf("native impact path evidence exceeds the report budget")
	}
	index.bytesLeft -= cost
	return nil
}

// Leave headroom for the enclosing report. A six-fold path estimate covers
// escaped characters without allocating the final repeated proof wire.
func estimateImpactProofBytes(path string) int { return 224 + 6*len(path) }

func validImpactIdentifier(value string) bool {
	if len(value) == 0 || len(value) > 160 {
		return false
	}
	for _, c := range []byte(value) {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validImpactEvidence(proof impactEvidence) bool {
	if !validImpactPath(proof.Path) || len(proof.ContentSHA256) != 64 ||
		proof.StartByte < 0 || proof.EndByte <= proof.StartByte {
		return false
	}
	for _, c := range []byte(proof.ContentSHA256) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validImpactPath(name string) bool {
	if !validPathLength(name) || path.IsAbs(name) || path.Clean(name) != name ||
		name == "." || name == ".." || strings.HasPrefix(name, "../") ||
		strings.Contains(name, "\\") || !utf8.ValidString(name) {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
