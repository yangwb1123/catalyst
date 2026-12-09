package changeplanning

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFrontendFloorUnknownWithoutExplicitTriggers(t *testing.T) {
	for _, sources := range []map[string]capturedSource{nil, {frontendPolicyPath: loadFrontendFloorSource(t)}} {
		for _, triggers := range [][]string{nil, {}} {
			evidence, strongest, err := projectFrontendFloor(triggers, sources)
			if err != nil || strongest != "" || evidence.Status != "not_declared" || evidence.PolicyProof != nil ||
				evidence.TriggerFloors == nil || len(evidence.TriggerFloors) != 0 {
				t.Fatalf("absent frontend declaration must stay unknown: %+v, %q, %v", evidence, strongest, err)
			}
		}
	}
}

func TestFrontendFloorPreservesMaxAndTriggerProvenance(t *testing.T) {
	source := loadFrontendFloorSource(t)
	sources := map[string]capturedSource{frontendPolicyPath: source}
	triggers := []string{"accessibility", "destructive_user_data", "frontend_behavior", "shared_token_or_component"}
	want := []triggerFloor{
		{Materiality: "L2", Trigger: "accessibility", Workflow: "W2_assured"},
		{Materiality: "L4", Trigger: "destructive_user_data", Workflow: "W3_systemic"},
		{Materiality: "L1", Trigger: "frontend_behavior", Workflow: "W1_standard"},
		{Materiality: "L3", Trigger: "shared_token_or_component", Workflow: "W3_systemic"},
	}
	evidence, strongest, err := projectFrontendFloor(triggers, sources)
	triggers[0] = "mutated_after_projection"
	if err != nil || strongest != "L4" || evidence.Status != "declared_bound" || evidence.PolicyProof == nil ||
		*evidence.PolicyProof != source.proof || !slices.Equal(evidence.TriggerFloors, want) {
		t.Fatalf("wrong frontend projection or aliased inputs: %+v, %q, %v", evidence, strongest, err)
	}
}

func TestFrontendFloorRejectsInvalidDeclarations(t *testing.T) {
	source := loadFrontendFloorSource(t)
	sources := map[string]capturedSource{frontendPolicyPath: source}
	for _, tc := range []struct {
		name     string
		triggers []string
	}{
		{"unknown", []string{"not_in_policy"}},
		{"backend trigger", []string{"financial_effect"}},
		{"generic risk", []string{"critical"}},
		{"duplicate", []string{"component_change", "component_change"}},
		{"reordered", []string{"component_change", "accessibility"}},
		{"case shifted", []string{"Accessibility"}},
		{"empty label", []string{""}},
		{"oversized list", make([]string, 21)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frontendFloorMustFail(t, tc.triggers, sources)
		})
	}
}

func TestFrontendFloorRejectsUnboundOrEditedPolicy(t *testing.T) {
	triggers := []string{"authentication_or_payment"}
	exact := loadFrontendFloorSource(t)
	wrongPath, wrongSize, wrongDigest := exact, exact, exact
	wrongPath.proof.Path = backendPolicyPath
	wrongSize.proof.Bytes++
	wrongDigest.proof.ContentSHA256 = rawDigest([]byte("detached digest"))
	edited := exact
	edited.raw = bytes.ReplaceAll(exact.raw, []byte("materiality: L4"), []byte("materiality: L0"))
	if bytes.Equal(edited.raw, exact.raw) {
		t.Fatal("test policy mutation had no effect")
	}
	recaptured := edited
	recaptured.proof.ContentSHA256 = rawDigest(recaptured.raw)
	recaptured.proof.EntrySHA256 = rawDigest(recaptured.raw)
	recaptured.proof.Bytes = int64(len(recaptured.raw))
	for _, tc := range []struct {
		name    string
		sources map[string]capturedSource
	}{
		{"absent", nil},
		{"available at the wrong key", map[string]capturedSource{backendPolicyPath: exact}},
		{"wrong witness path", map[string]capturedSource{frontendPolicyPath: wrongPath}},
		{"wrong witness length", map[string]capturedSource{frontendPolicyPath: wrongSize}},
		{"wrong witness digest", map[string]capturedSource{frontendPolicyPath: wrongDigest}},
		{"policy edited", map[string]capturedSource{frontendPolicyPath: edited}},
		{"edited policy recaptured", map[string]capturedSource{frontendPolicyPath: recaptured}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frontendFloorMustFail(t, triggers, tc.sources)
		})
	}
}

func frontendFloorMustFail(t *testing.T, triggers []string, sources map[string]capturedSource) {
	t.Helper()
	evidence, strongest, err := projectFrontendFloor(triggers, sources)
	if err == nil || strongest != "" || evidence.Status != "" || evidence.PolicyProof != nil || evidence.TriggerFloors != nil {
		t.Fatalf("invalid input yielded floor or partial proof: %+v, %q, %v", evidence, strongest, err)
	}
}

func loadFrontendFloorSource(t *testing.T) capturedSource {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(frontendPolicyPath)))
	if err != nil {
		t.Fatal(err)
	}
	return capturedSource{raw: raw, proof: Witness{
		Bytes: int64(len(raw)), ContentSHA256: rawDigest(raw), EntrySHA256: rawDigest([]byte("test entry")),
		Path: frontendPolicyPath, PathSHA256: rawDigest([]byte(frontendPolicyPath)),
	}}
}
