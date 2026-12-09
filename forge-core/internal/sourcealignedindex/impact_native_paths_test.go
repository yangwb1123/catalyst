//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
)

func TestNativeImpactLiftsExactOrientedRouteWitnesses(t *testing.T) {
	trace, binding := nativeImpactFixture(t)
	paths, err := rewriteNativePaths(trace, binding)
	if err != nil || len(paths) != 5 || len(paths) != len(trace.Paths) {
		t.Fatalf("selected GET route did not yield its five native witnesses: %d %v", len(paths), err)
	}
	relations := make(map[string]int)
	for _, path := range paths {
		if !reflect.DeepEqual(path.Steps[0], binding) {
			t.Fatal("lifted witness lacked the exact explicit contract step")
		}
		cursor := binding.FromNodeID
		for _, step := range path.Steps {
			if cursor != step.FromNodeID || len(step.SourceRanges) == 0 || step.Relation == "exposes" {
				t.Fatalf("noncontiguous witness or leaked package exposure: %+v", step)
			}
			cursor = step.ToNodeID
		}
		if cursor != path.TargetNodeID {
			t.Fatal("lifted witness lost its exact native target")
		}
		relations[path.Steps[len(path.Steps)-1].Relation]++
	}
	if !reflect.DeepEqual(relations, map[string]int{
		"declared_route_binding": 1, "implements": 1, "calls": 2, "depends_on": 1,
	}) {
		t.Fatalf("unexpected lexical witness relations: %+v", relations)
	}
	checkImpactNativeOrdering(t, trace, binding, paths)
	paths[0].Steps[0].SourceRanges[0].Path = "mutated"
	if paths[1].Steps[0].SourceRanges[0] != binding.SourceRanges[0] {
		t.Fatal("returned witnesses shared a mutable contract proof slice")
	}
}

func checkImpactNativeOrdering(t *testing.T, trace golexicalhttp.CompositeTrace, binding impactStep, paths []impactPath) {
	t.Helper()
	wire, err := encodeCanonicalWire(paths)
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(trace.Paths)
	slices.Reverse(trace.Edges)
	slices.Reverse(trace.Nodes)
	permuted, err := rewriteNativePaths(trace, binding)
	if err != nil {
		t.Fatal(err)
	}
	again, err := encodeCanonicalWire(permuted)
	if err != nil || !bytes.Equal(wire, again) {
		t.Fatal("native row iteration order changed exact lifted wire ordering")
	}
}

func TestNativeImpactRejectsMalformedOrAmbiguousWitnesses(t *testing.T) {
	trace, binding := nativeImpactFixture(t)
	raw, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*golexicalhttp.CompositeTrace, *impactStep){
		"duplicate target": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			t.Paths = append(t.Paths, t.Paths[0])
		},
		"wrong native prefix direction": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			t.Paths[0].Steps[0].Direction = "reverse"
		},
		"wrong target": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			t.Paths[0].TargetNodeID = t.Route.HandlerNodeID
		},
		"foreign route call": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			i := slices.IndexFunc(t.Edges, func(e golexicalhttp.OverlayEdge) bool { return e.Relation == "calls" })
			t.Edges[i].Discriminator = "go-lexical-call:foreign-api"
		},
		"missing lexical test proof": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			t.TestReferences = nil
		},
		"bridge conflated with native node": func(t *golexicalhttp.CompositeTrace, b *impactStep) {
			b.FromNodeID = t.Route.HandlerNodeID
		},
		"absent explicit source evidence": func(_ *golexicalhttp.CompositeTrace, b *impactStep) {
			b.SourceRanges = nil
		},
		"oversized proof set": func(t *golexicalhttp.CompositeTrace, _ *impactStep) {
			t.Edges[0].Evidence = make([]golexicalhttp.Evidence, maxLiftedImpactEvidence+1)
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			var candidate golexicalhttp.CompositeTrace
			if err := json.Unmarshal(raw, &candidate); err != nil {
				t.Fatal(err)
			}
			bridge := binding
			change(&candidate, &bridge)
			if paths, err := rewriteNativePaths(candidate, bridge); err == nil || paths != nil {
				t.Fatalf("malformed lexical witness returned partial output: %d %v", len(paths), err)
			}
		})
	}
}

func nativeImpactFixture(t *testing.T) (golexicalhttp.CompositeTrace, impactStep) {
	t.Helper()
	_, request := extendedCorpus(t)
	bound, err := golexicalhttp.Bind(request.GoProduction, request.GoFiles)
	if err != nil {
		t.Fatal(err)
	}
	lexical, err := golexicalhttp.Extract(bound, alignedProject)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := golexicalhttp.Compose(lexical)
	if err != nil {
		t.Fatal(err)
	}
	trace, err := golexicalhttp.TraceComposite(projection, golexicalhttp.Query{
		ConstructorName: "New", ConstructorPackage: "example/taskd/internal/httpapi", Method: "GET", MuxPattern: "/tasks",
	})
	if err != nil || trace.Route == nil {
		t.Fatalf("failed to observe selected native fixture route: %v", err)
	}
	return trace, impactStep{
		Direction: "forward", EdgeID: "contract-binding-" + strings.Repeat("1", 64),
		FromNodeID: "contract-operation-" + strings.Repeat("2", 64), Relation: "declared_route_binding",
		SourceRanges: []impactEvidence{{
			ContentSHA256: strings.Repeat("3", 64),
			EndByte:       1,
			Path:          "docs/contracts/fixtures/native-lift-test-only-binding.json",
		}},
		ToNodeID: trace.Route.APINodeID,
	}
}
