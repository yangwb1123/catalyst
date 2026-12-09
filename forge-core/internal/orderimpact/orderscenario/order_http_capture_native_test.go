package orderscenario

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
)

type orderHTTPSourceRef struct {
	ContentSHA256 string `json:"content_sha256"`
	Path          string `json:"path"`
}

type orderHTTPNativeTrace struct {
	Status   string                               `json:"trace_status"`
	Selector sourcealignedindex.ContractOperation `json:"selector"`
	Binding  *orderHTTPSourceRef                  `json:"binding"`
	Contract *orderHTTPSourceRef                  `json:"contract"`
	Nodes    []golexicalhttp.OverlayNode          `json:"native_nodes"`
	Paths    []orderHTTPTracePath                 `json:"paths"`
	Unknown  []string                             `json:"unknown_reason_codes"`
}

type orderHTTPTracePath struct {
	Steps        []orderHTTPTraceStep `json:"steps"`
	TargetNodeID string               `json:"target_node_id"`
}

type orderHTTPTraceStep struct {
	Direction    string                   `json:"direction"`
	EdgeID       string                   `json:"edge_id"`
	FromNodeID   string                   `json:"from_node_id"`
	Relation     string                   `json:"relation"`
	SourceRanges []golexicalhttp.Evidence `json:"source_ranges"`
	ToNodeID     string                   `json:"to_node_id"`
}

type orderHTTPDirectPath struct {
	Path         orderHTTPTracePath
	Definition   golexicalhttp.Evidence
	Registration []golexicalhttp.Evidence
}

func traceOrderHTTP(t *testing.T, index *sourcealignedindex.ExtendedProjection,
	request sourcealignedindex.HTTPEventBridgeRequest) (orderHTTPNativeTrace, orderHTTPDirectPath) {
	t.Helper()
	raw, err := sourcealignedindex.TraceContractImpact(index, sourcealignedindex.ContractImpactRequest{
		ProjectProduction: request.ProjectProduction, Selector: request.HTTPSelector,
		BindingPath: request.RouteBindingPath, BindingSource: request.RouteBindingSource,
	})
	if err != nil {
		t.Fatalf("trace exact Order HTTP contract: %v", err)
	}
	var native orderHTTPNativeTrace
	if err := json.Unmarshal(raw, &native); err != nil {
		t.Fatal(err)
	}
	if native.Status != "lexical_paths_observed" || native.Selector != request.HTTPSelector ||
		native.Binding == nil || native.Binding.Path != orderHTTPBinding ||
		native.Binding.ContentSHA256 != orderSourceDigest(request.RouteBindingSource) ||
		native.Contract == nil || native.Contract.Path != orderHTTPContract {
		t.Fatalf("exact PATCH contract and explicit route binding were not observed: %+v", native)
	}
	var direct orderHTTPDirectPath
	for _, path := range native.Paths {
		if candidate, ok := orderHTTPDirectWitness(path, native.Nodes); ok {
			if direct.Path.TargetNodeID != "" {
				t.Fatal("more than one direct publishOrderStatus call witness")
			}
			direct = candidate
		}
	}
	if direct.Path.TargetNodeID == "" {
		t.Fatalf("PATCH route did not expose its direct publishOrderStatus declaration: %+v", native)
	}
	return native, direct
}

func orderHTTPDirectWitness(path orderHTTPTracePath, nodes []golexicalhttp.OverlayNode) (orderHTTPDirectPath, bool) {
	if len(path.Steps) != 3 || path.Steps[2].Relation != "calls" {
		return orderHTTPDirectPath{}, false
	}
	var result orderHTTPDirectPath
	for _, node := range nodes {
		if node.NodeID == path.TargetNodeID && node.NodeType == "symbol" &&
			node.IdentityProfile == "go-package-function-lexical-v1" &&
			slices.Contains(node.Components, "publishOrderStatus") && len(node.Evidence) == 1 {
			result.Path, result.Definition = path, node.Evidence[0]
		}
		if node.NodeID == path.Steps[0].ToNodeID && node.NodeType == "api" {
			result.Registration = node.Evidence
		}
	}
	return result, result.Path.TargetNodeID != "" && len(result.Registration) > 0
}

func assertOrderHTTPRouter(t *testing.T, raw []byte, direct orderHTTPDirectPath) {
	t.Helper()
	steps := direct.Path.Steps
	if steps[0].Relation != "declared_route_binding" || steps[0].Direction != "forward" ||
		steps[1].Relation != "implements" || steps[1].Direction != "reverse" ||
		steps[2].Relation != "calls" || steps[2].Direction != "forward" ||
		steps[0].ToNodeID != steps[1].FromNodeID || steps[1].ToNodeID != steps[2].FromNodeID ||
		steps[2].ToNodeID != direct.Path.TargetNodeID || orderHTTPRangeText(t, raw, direct.Definition) != "publishOrderStatus" {
		t.Fatalf("unexpected exact contract→route→method→call witness: %+v", direct)
	}
	const call = "publishOrderStatus(w, r, db)"
	const declaration = "func publishOrderStatus("
	source := string(raw)
	if strings.Count(source, declaration) != 1 || direct.Definition.StartByte != strings.Index(source, declaration)+len("func ") {
		t.Fatalf("Go symbol proof does not select the definition token: %+v", direct.Definition)
	}
	if !slices.Contains(steps[2].SourceRanges, direct.Definition) ||
		!slices.ContainsFunc(steps[2].SourceRanges, func(proof golexicalhttp.Evidence) bool {
			return orderHTTPRangeText(t, raw, proof) == call
		}) || !slices.ContainsFunc(steps[1].SourceRanges, func(proof golexicalhttp.Evidence) bool {
		value := orderHTTPRangeText(t, raw, proof)
		return strings.HasPrefix(value, "case http.MethodPatch:") && strings.Contains(value, call)
	}) || !slices.ContainsFunc(direct.Registration, func(proof golexicalhttp.Evidence) bool {
		value := orderHTTPRangeText(t, raw, proof)
		return strings.HasPrefix(value, `mux.HandleFunc("/orders/status", func(`) && strings.Contains(value, "dispatchOrder(w, r, db)")
	}) {
		t.Fatal("native witness did not preserve exact mux registration, PATCH branch and direct Go call bytes")
	}
}

func orderHTTPRangeText(t *testing.T, raw []byte, proof golexicalhttp.Evidence) string {
	t.Helper()
	if proof.Path != orderHTTPRouter || proof.ContentSHA256 != orderSourceDigest(raw) ||
		proof.StartByte < 0 || proof.EndByte <= proof.StartByte || proof.EndByte > len(raw) {
		t.Fatalf("invalid exact router source interval: %+v", proof)
	}
	return string(raw[proof.StartByte:proof.EndByte])
}
