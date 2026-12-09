//go:build unix

package planningconstraints

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

const (
	frontendPolicyPathForTest = ".agent/engineering/frontend-design-gates.yml"
	frontendPolicyHashForTest = "20e9514477576f1af3f98e9500cf3ff099c8d73551a22aa337e1e903e9a494a8"
	frontendControlAPIForTest = "forgeos.governance.planning-control-constraints-preview/v2"
	frontendPlanAPIForTest    = "forgeos.governance.change-planning-assessment-preview/v2"
	frontendControlDomain     = "forgeos.governance.planning-control-constraints-preview.v2\x00"
	frontendPlanDomain        = "forgeos.governance.change-planning-assessment-preview.v2\x00"
)

type observedFrontendTrigger struct {
	Materiality string `json:"materiality"`
	Trigger     string `json:"trigger"`
	Workflow    string `json:"workflow"`
}

type observedFrontendFloor struct {
	PolicyProof   *changeplanning.Witness   `json:"policy_proof"`
	Status        string                    `json:"status"`
	TriggerFloors []observedFrontendTrigger `json:"trigger_floors"`
}

type observedFrontendConstraints struct {
	constraintsObservedReport
	APIVersion    string                 `json:"api_version"`
	FrontendFloor *observedFrontendFloor `json:"frontend_floor"`
}

func TestFrontendV2CombinesDeclaredFloorsWithoutChangingAuthority(t *testing.T) {
	fixture := newConstraintsFixture(t)
	policy := constraintsReadRepo(t, frontendPolicyPathForTest)
	captureFrontendPolicy(t, &fixture, policy)
	for _, tc := range []struct {
		name                        string
		declared, materiality, flow string
		frontend, backend           []string
		human, independent          bool
	}{
		{"frontend component", "", "L1", "W1_standard", []string{"component_change"}, nil, false, false},
		{"frontend page", "L0", "L2", "W2_assured", []string{"page_or_route"}, nil, true, false},
		{"frontend permission", "L0", "L3", "W3_systemic", []string{"multi_role_permission", "page_or_route"}, nil, true, true},
		{"frontend higher", "L0", "L4", "W3_systemic", []string{"destructive_user_data"}, []string{"public_contract"}, true, true},
		{"backend higher", "L0", "L4", "W3_systemic", []string{"component_change"}, []string{"production_data"}, true, true},
		{"caller higher", "L3", "L3", "W3_systemic", []string{"accessibility"}, []string{"public_contract"}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := frontendConstraintsRequest(fixture.request, tc.frontend)
			req.Planning.Floor.DeclaredMinimum, req.Planning.Floor.BackendTriggers = tc.declared, tc.backend
			_, got := buildFrontendConstraints(t, req)
			if got.Obligations.MinimumMateriality != tc.materiality || got.Obligations.MinimumWorkflow != tc.flow {
				t.Fatalf("combined floor = %s/%s, want %s/%s",
					got.Obligations.MinimumMateriality, got.Obligations.MinimumWorkflow, tc.materiality, tc.flow)
			}
			assertFrontendObligations(t, got, tc.human, tc.independent)
			assertFrontendWitness(t, fixture, got.FrontendFloor, tc.frontend, policy)
		})
	}
}

func TestFrontendV2CostAndGenericHazardDoNotInflateWorkflow(t *testing.T) {
	fixture := newConstraintsFixture(t)
	captureFrontendPolicy(t, &fixture, constraintsReadRepo(t, frontendPolicyPathForTest))
	req := frontendConstraintsRequest(fixture.request, []string{"component_change"})
	req.Planning.Floor.BackendTriggers = nil
	_, base := buildFrontendConstraints(t, req)
	req.Planning.Cost.Items = slices.Clone(req.Planning.Cost.Items)
	minutes := int64(900)
	req.Planning.Cost.Items[0].MaxMinutes = &minutes
	req.Planning.Risk.Hazards = constraintsHighHazard()
	_, escalated := buildFrontendConstraints(t, req)
	plan := frontendPlanningReport(t, req)
	if plan["cost"].(map[string]any)["band"] != "critical" || escalated.Obligations.HighestKnownRisk != "high" {
		t.Fatal("fixture failed to vary independent cost and hazard")
	}
	if base.Obligations.MinimumMateriality != "L1" || base.Obligations.MinimumWorkflow != "W1_standard" ||
		escalated.Obligations.MinimumMateriality != base.Obligations.MinimumMateriality ||
		escalated.Obligations.MinimumWorkflow != base.Obligations.MinimumWorkflow ||
		!reflect.DeepEqual(base.FrontendFloor, escalated.FrontendFloor) {
		t.Fatal("cost or generic hazard set a frontend trigger or higher minimum workflow")
	}
	assertFrontendObligations(t, base, false, false)
	assertFrontendObligations(t, escalated, true, true)
	if escalated.Obligations.SeparationOfDuties.Requirement != "undetermined" {
		t.Fatal("known high hazard implied L3/L4 separation with L1 materiality")
	}
}

func TestFrontendV2UnselectedPolicyDoesNotBecomeNonApplicabilityOrFloor(t *testing.T) {
	fixture := newConstraintsFixture(t)
	for _, captured := range []bool{false, true} {
		if captured {
			captureFrontendPolicy(t, &fixture, constraintsReadRepo(t, frontendPolicyPathForTest))
		}
		req := frontendConstraintsRequest(fixture.request, nil)
		req.Planning.Floor.BackendTriggers, req.Planning.Floor.DeclaredMinimum = nil, ""
		req.Planning.Risk.Hazards = constraintsHighHazard()
		_, got := buildFrontendConstraints(t, req)
		frontend := got.FrontendFloor
		if frontend.Status != "not_declared" || frontend.PolicyProof != nil ||
			frontend.TriggerFloors == nil || len(frontend.TriggerFloors) != 0 ||
			got.Obligations.MinimumMateriality != "" || got.Obligations.MinimumWorkflow != "" {
			t.Fatal("omitted frontend declaration was turned into policy selection or a known floor")
		}
		assertFrontendObligations(t, got, true, true)
	}
}

func TestFrontendV2RequiresExactPinnedDeclaredPolicy(t *testing.T) {
	fixture := newConstraintsFixture(t)
	trigger := []string{"accessibility"}
	assertFrontendRejected(t, frontendConstraintsRequest(fixture.request, trigger))
	policy := constraintsReadRepo(t, frontendPolicyPathForTest)
	captureFrontendPolicy(t, &fixture, policy)
	for _, bad := range [][]string{
		{"public_contract"}, {"accessibility", "accessibility"}, {"page_or_route", "accessibility"},
	} {
		assertFrontendRejected(t, frontendConstraintsRequest(fixture.request, bad))
	}
	missing := frontendConstraintsRequest(fixture.request, trigger)
	missing.Planning.Evidence = slices.DeleteFunc(slices.Clone(missing.Planning.Evidence),
		func(src changeplanning.SourceInput) bool { return src.Path == frontendPolicyPathForTest })
	assertFrontendRejected(t, missing)
	modified := bytes.Replace(policy, []byte("accessibility: { materiality: L2"), []byte("accessibility: { materiality: L1"), 1)
	if bytes.Equal(modified, policy) || len(modified) != len(policy) {
		t.Fatal("fixture should alter just one policy row without changing size")
	}
	captureFrontendPolicy(t, &fixture, modified)
	assertFrontendRejected(t, frontendConstraintsRequest(fixture.request, trigger))
	spaced := bytes.Replace(policy, []byte("page_or_route: { materiality:"), []byte("page_or_route: {materiality: "), 1)
	if bytes.Equal(spaced, policy) || len(spaced) != len(policy) {
		t.Fatal("fixture should alter only policy whitespace without changing size")
	}
	captureFrontendPolicy(t, &fixture, spaced)
	assertFrontendRejected(t, frontendConstraintsRequest(fixture.request, trigger))
}

func TestFrontendV2SealsAndRejectsVersionAndAuthorityPromotion(t *testing.T) {
	fixture := newConstraintsFixture(t)
	policy := constraintsReadRepo(t, frontendPolicyPathForTest)
	captureFrontendPolicy(t, &fixture, policy)
	req := frontendConstraintsRequest(fixture.request, []string{"accessibility", "multi_role_permission"})
	raw, report := buildFrontendConstraints(t, req)
	v1, previous := buildConstraintsIntegration(t, fixture.request)
	if !reflect.DeepEqual(report.Topology, previous.Topology) || decodeConstraintJSON(t, v1)["frontend_floor"] != nil {
		t.Fatal("frontend floors changed the inert DAG or escaped into v1")
	}
	assertConstraintTopology(t, report.constraintsObservedReport)
	assertConstraintRefs(t, report.constraintsObservedReport, fixture.request)
	assertFrontendNativeBindings(t, raw, req)
	if ReplayV2(v1, req) == nil || Replay(raw, fixture.request) == nil || Replay(v1, fixture.request) != nil {
		t.Fatal("control previews accepted cross-version replay or regressed legacy replay")
	}
	archived := constraintsReadRepo(t, constraintsGoldenFile)
	if constraintsTestDigest(archived) != constraintsGoldenSHA {
		t.Fatal("archived v1 fixture was changed")
	}
	var golden constraintGolden
	if err := json.Unmarshal(archived, &golden); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := Replay(decodeGoldenConstraintBytes(t, golden.Expected), golden.request(t)); err != nil {
		t.Fatalf("archived v1 fixture no longer replays without Git: %v", err)
	}
	assertFrontendV2Mutations(t, raw, req)
}

func assertFrontendNativeBindings(t *testing.T, raw []byte, req RequestV2) {
	t.Helper()
	planner, err := changeplanning.BuildV2(req.Planning)
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := assessmentinput.Build(req.Assessment)
	if err != nil {
		t.Fatal(err)
	}
	joined := decodeConstraintJSON(t, raw)
	plan, assess := decodeConstraintJSON(t, planner), decodeConstraintJSON(t, assessment)
	if plan["api_version"] != frontendPlanAPIForTest || plan["g3_eligible"] != false || plan["authority"] != "none" ||
		!bytes.Equal(planner, resealFrontendForTest(t, plan, frontendPlanDomain)) ||
		!reflect.DeepEqual(plan["floor"].(map[string]any)["frontend"], joined["frontend_floor"]) {
		t.Fatal("v2 frontend context is aliased to v1 or not anchored to actual v2 output")
	}
	refs := joined["prerequisites"].(map[string]any)
	if refs["planning_artifact_sha256"] != constraintsTestDigest(planner) ||
		refs["planning_report_sha256"] != plan["report_sha256"] ||
		refs["assessment_artifact_sha256"] != constraintsTestDigest(assessment) ||
		refs["assessment_report_sha256"] != assess["report_sha256"] {
		t.Fatal("constraints lost their separate v2 planner and assessment proof anchors")
	}
	legacy, err := changeplanning.Build(req.Planning.Request)
	if err != nil {
		t.Fatal(err)
	}
	if changeplanning.ReplayV2(planner, req.Planning) != nil ||
		changeplanning.ReplayV2(legacy, req.Planning) == nil ||
		changeplanning.Replay(planner, req.Planning.Request) == nil {
		t.Fatal("standalone planner no longer enforces separate v1/v2 replay domains")
	}
}

func assertFrontendV2Mutations(t *testing.T, raw []byte, req RequestV2) {
	t.Helper()
	for _, mutant := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"omit frontend proof", func(v map[string]any) { delete(v, "frontend_floor") }},
		{"forge policy digest", func(v map[string]any) {
			v["frontend_floor"].(map[string]any)["policy_proof"].(map[string]any)["content_sha256"] = constraintsTestDigest([]byte("forged"))
		}},
		{"reduce frontend trigger floor", func(v map[string]any) {
			v["frontend_floor"].(map[string]any)["trigger_floors"].([]any)[0].(map[string]any)["materiality"] = "L0"
		}},
		{"approve gate and authorization", func(v map[string]any) {
			v["g3_eligible"], v["execution_ready"], v["authorization_decision"] = true, true, "approved"
		}},
		{"relabel v1", func(v map[string]any) {
			v["api_version"] = "forgeos.governance.planning-control-constraints-preview/v1"
		}},
	} {
		t.Run(mutant.name, func(t *testing.T) {
			value := decodeConstraintJSON(t, raw)
			mutant.edit(value)
			if ReplayV2(resealFrontendForTest(t, value, frontendControlDomain), req) == nil {
				t.Fatal("re-sealed v2 mutation unexpectedly replayed")
			}
		})
	}
}
