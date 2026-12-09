package changeplanning

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/materiality"
)

func TestFloorKnownMinimumDoesNotSetEffectiveMateriality(t *testing.T) {
	sources := loadFloorSources(t)
	request := FloorRequest{DeclaredMinimum: "L0", BackendTriggers: []string{
		"backend_behavior", "financial_effect", "multi_tenant", "public_contract",
	}}
	got, err := projectFloor(request, sources)
	if err != nil {
		t.Fatal(err)
	}
	if got.MinimumMateriality != "L4" || got.EffectiveMateriality != "unknown" || !got.RequiresInvestigation ||
		got.MinimumWorkflow == nil || got.MinimumWorkflow.ID != "W3_systemic" || !got.MinimumWorkflow.HumanGateRequired {
		t.Fatalf("wrong mandatory floor or effective materiality: %+v", got)
	}
	if len(got.BackendTriggerFloors) != 4 || got.BackendTriggerFloors[1].Materiality != "L4" ||
		got.BackendTriggerFloors[2].Materiality != "L3" || got.BackendTriggerFloors[3].Materiality != "L2" ||
		got.BackendPolicyProof != sources[backendPolicyPath].proof || got.WorkflowPolicyProof != sources[workflowPolicyPath].proof {
		t.Fatalf("wrong trigger/proof projection: %+v", got)
	}
}

func TestFloorUnboundDoesNotBecomeLow(t *testing.T) {
	sources := loadFloorSources(t)
	got, err := projectFloor(FloorRequest{}, sources)
	if err != nil {
		t.Fatal(err)
	}
	if got.MinimumMateriality != "" || got.MinimumWorkflow != nil || got.DeclaredMinimum != materiality.Unbound ||
		got.EffectiveMateriality != "unknown" || !got.RequiresInvestigation || got.BackendTriggerFloors == nil {
		t.Fatalf("unbound declaration must stay unresolved: %+v", got)
	}
	got, err = projectFloor(FloorRequest{BackendTriggers: []string{"public_contract"}}, sources)
	if err != nil || got.MinimumMateriality != "L2" || got.DeclaredMinimum != materiality.Unbound ||
		got.MinimumWorkflow == nil || got.MinimumWorkflow.ID != "W2_assured" || !got.MinimumWorkflow.HumanGateRequired {
		t.Fatalf("backend floor should not require a declared minimum: %+v, %v", got, err)
	}
	got, err = projectFloor(FloorRequest{DeclaredMinimum: "L3", BackendTriggers: []string{"backend_behavior"}}, sources)
	if err != nil || got.MinimumMateriality != "L3" || got.MinimumWorkflow == nil || got.MinimumWorkflow.ID != "W3_systemic" {
		t.Fatalf("lower backend trigger cannot lower declared minimum: %+v, %v", got, err)
	}
}

func TestFloorRejectsUnboundOrEditedPolicyPreimages(t *testing.T) {
	for _, path := range []string{workflowPolicyPath, backendPolicyPath} {
		t.Run(path, func(t *testing.T) {
			sources := loadFloorSources(t)
			captured := sources[path]
			delete(sources, path)
			if _, err := projectFloor(FloorRequest{}, sources); err == nil {
				t.Fatal("missing exact pinned policy accepted")
			}
			captured.raw = bytes.Clone(captured.raw)
			captured.raw[0] ^= 1
			sources[path] = captured
			if _, err := projectFloor(FloorRequest{}, sources); err == nil {
				t.Fatal("changed preimage accepted despite pinned declared digest")
			}
			captured.proof.ContentSHA256 = rawDigest(captured.raw)
			sources[path] = captured
			if _, err := projectFloor(FloorRequest{}, sources); err == nil {
				t.Fatal("resealed changed policy accepted")
			}
		})
	}
}

func TestFloorRejectsInvalidDeclarations(t *testing.T) {
	sources := loadFloorSources(t)
	for _, request := range []FloorRequest{
		{DeclaredMinimum: "low"},
		{BackendTriggers: []string{"not_in_policy"}},
		{BackendTriggers: []string{"public_contract", "backend_behavior"}},
		{BackendTriggers: []string{"public_contract", "public_contract"}},
	} {
		if _, err := projectFloor(request, sources); err == nil {
			t.Errorf("invalid floor request accepted: %+v", request)
		}
	}
}

func loadFloorSources(t *testing.T) map[string]capturedSource {
	t.Helper()
	sources := make(map[string]capturedSource, 2)
	for _, path := range []string{workflowPolicyPath, backendPolicyPath} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		sources[path] = capturedSource{raw: raw, proof: Witness{
			Bytes: int64(len(raw)), ContentSHA256: rawDigest(raw), Path: path, PathSHA256: rawDigest([]byte(path)),
		}}
	}
	return sources
}
