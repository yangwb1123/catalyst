//go:build unix

package changeplanning

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPlanningV2UsesPinnedFrontendFloorWithoutChangingRiskCostOrAuthority(t *testing.T) {
	selected := frontendPlanningFixture(t)
	selected.Request.Floor.BackendTriggers = []string{"event_contract"}
	selected.FrontendTriggers = []string{"authentication_or_payment", "page_or_route"}
	v1, base := mustBuildPlanning(t, selected.Request)
	v2, combined := buildPlanningV2Test(t, selected)
	if combined.APIVersion != "forgeos.governance.change-planning-assessment-preview/v2" ||
		combined.Floor.MinimumMateriality != "L4" || combined.Floor.MinimumWorkflow.ID != "W3_systemic" ||
		combined.Floor.Frontend.PolicyProof.ContentSHA256 != frontendPolicySHA256 ||
		combined.Floor.Frontend.TriggerFloors[0].Materiality != "L4" ||
		combined.Floor.Frontend.TriggerFloors[1].Materiality != "L2" {
		t.Fatal("front and backend floors did not preserve their exact strongest known trigger")
	}
	if !sameJSON(t, combined.Risk, base.Risk) || !sameJSON(t, combined.Cost, base.Cost) ||
		combined.IndependentRiskReview != "required_by_known_input" {
		t.Fatal("frontend policy changed risk scoring, costs, or failed to raise the known review requirement")
	}
	if Replay(v1, selected.Request) != nil || ReplayV2(v2, selected) != nil ||
		Replay(v2, selected.Request) == nil || ReplayV2(v1, selected) == nil {
		t.Fatal("v1/v2 replay accepted a different version or rejected the exact original version")
	}
	combined.Floor.Frontend.PolicyProof = nil
	forged, err := sealPlanningVersion(combined, "forgeos.governance.change-planning-assessment-preview.v2\x00")
	if err != nil || ReplayV2(forged, selected) == nil {
		t.Fatal("re-sealed frontend claim accepted without its native policy witness")
	}
}

func TestPlanningV2NoDeclarationDoesNotInventFloor(t *testing.T) {
	request := planningFixture(t)
	request.Floor = FloorRequest{}
	legacy, _ := mustBuildPlanning(t, request)
	current, report := buildPlanningV2Test(t, RequestV2{Request: request})
	frontend := report.Floor.Frontend
	if frontend == nil || frontend.Status != "not_declared" || frontend.PolicyProof != nil ||
		frontend.TriggerFloors == nil || len(frontend.TriggerFloors) != 0 ||
		report.Floor.MinimumMateriality != "" || report.Floor.MinimumWorkflow != nil {
		t.Fatal("undeclared frontend use became influence, applicability or default W1")
	}
	baseObject := decodePlannerVersionFields(t, legacy)
	versionedObject := decodePlannerVersionFields(t, current)
	floorObject := versionedObject["floor"].(map[string]any)
	delete(floorObject, "frontend")
	versionedObject["api_version"], versionedObject["report_sha256"] = baseObject["api_version"], baseObject["report_sha256"]
	if !bytes.Equal(legacy, canonicalPlanningTestJSON(t, versionedObject)) {
		t.Fatal("v2 with no frontend declaration changed existing planning semantics")
	}
}

func TestPlanningV2PolicyChangeAfterRecaptureIsNotSilentlyAccepted(t *testing.T) {
	selected := frontendPlanningFixture(t)
	selected.FrontendTriggers = []string{"accessibility"}
	for i, source := range selected.Evidence {
		if source.Path == frontendPolicyPath {
			selected.Evidence[i].Content = append(bytes.Clone(source.Content), []byte("\n# changed textual source\n")...)
		}
	}
	recaptureFrontendFixture(t, &selected)
	if got, err := BuildV2(selected); err == nil || got != nil {
		t.Fatal("recaptured, syntactically unchanged policy meaning bypassed exact byte pin")
	}
}

func frontendPlanningFixture(t *testing.T) RequestV2 {
	t.Helper()
	selected := RequestV2{Request: planningFixture(t)}
	path := filepath.Join("..", "..", "..", filepath.FromSlash(frontendPolicyPath))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	selected.Evidence = append(selected.Evidence, SourceInput{Path: frontendPolicyPath, Content: raw})
	slices.SortFunc(selected.Evidence, func(a, b SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	recaptureFrontendFixture(t, &selected)
	return selected
}

func recaptureFrontendFixture(t *testing.T, request *RequestV2) {
	t.Helper()
	request.ProjectProduction = capturePlanningSources(t, request.Evidence, "planning-test-project", "planning-test-run")
}

func buildPlanningV2Test(t *testing.T, request RequestV2) ([]byte, planningWire) {
	t.Helper()
	raw, err := BuildV2(request)
	if err != nil {
		t.Fatal(err)
	}
	var view planningWire
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	if view.G3Eligible || view.Authority != "none" || view.AssessmentJoinStatus != "not_performed" ||
		view.Floor.EffectiveMateriality != "unknown" || view.FreshnessStatus != "unknown" || view.Impact.Status != "unknown" {
		t.Fatal("known frontend declaration promoted authority, materiality or impact")
	}
	return raw, view
}

func decodePlannerVersionFields(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var fields map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&fields); err != nil {
		t.Fatal(err)
	}
	return fields
}
