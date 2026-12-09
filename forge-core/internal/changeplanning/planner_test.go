//go:build unix

package changeplanning

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	testContext        = "draft/context.json"
	testDesign         = "draft/design.md"
	testEstimates      = "draft/estimation-basis.md"
	testHazards        = "draft/hazard-basis.md"
	workflowPolicyFile = ".agent/engineering/workflow-profiles.yml"
	backendPolicyFile  = ".agent/engineering/backend-decision-gates.yml"
)

func TestPlanningCostCannotDiluteCriticalRiskOrMaterialityFloor(t *testing.T) {
	request := planningFixture(t)
	exact, baseline := mustBuildPlanning(t, request)
	if baseline.Cost.Band != "low" || baseline.Risk.HighestKnownSeverity != "critical" ||
		baseline.Floor.MinimumMateriality != "L4" || baseline.IndependentRiskReview != "required_by_known_input" {
		t.Fatal("low cost or caller level masked a critical hazard or mandatory trigger")
	}
	if Replay(exact, request) != nil {
		t.Fatal("exact planning inputs did not replay")
	}
	pricier := request
	pricier.Cost.Items = slices.Clone(request.Cost.Items)
	pricier.Cost.Items[0].MaxMinutes = minute(800)
	_, newPlanning := mustBuildPlanning(t, pricier)
	if newPlanning.Cost.Band != "critical" || !sameJSON(t, newPlanning.Risk, baseline.Risk) ||
		!sameJSON(t, newPlanning.Floor, baseline.Floor) {
		t.Fatal("cost change crossed the independent risk or routing-floor boundary")
	}
	baseline.G3Eligible, baseline.Authority, baseline.AssessmentJoinStatus = true, "approved", "performed"
	forged, err := sealPlanning(baseline)
	if err != nil || Replay(forged, request) == nil {
		t.Fatal("caller reseal invented G3 eligibility or approval authority")
	}
}

func TestPlanningIndependentReviewUsesPolicyFloorOrHazardNotCost(t *testing.T) {
	request := planningFixture(t)
	high, low := request.Risk.Hazards, request.Risk.Hazards[1:]
	cases := []struct {
		name, level, status string
		triggers            []string
		hazards             []HazardInput
	}{
		{"production data with no rated hazards", "L4", "required_by_known_input", []string{"production_data"}, nil},
		{"systemic with low known hazard", "L3", "required_by_known_input", []string{"security_privacy"}, low},
		{"critical hazard with no declared floor", "", "required_by_known_input", nil, high},
		{"no known trigger does not say review unnecessary", "", "undetermined", nil, low},
	}
	request.Floor.DeclaredMinimum = ""
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			request.Risk.Hazards, request.Floor.BackendTriggers = c.hazards, c.triggers
			_, report := mustBuildPlanning(t, request)
			if report.Floor.MinimumMateriality != c.level || report.IndependentRiskReview != c.status {
				t.Fatalf("wrong floor / independence requirement: %q / %q", report.Floor.MinimumMateriality, report.IndependentRiskReview)
			}
		})
	}
}

func TestPlanningUnknownCostIsNotZeroAndMissingImpactIsInvestigation(t *testing.T) {
	request := planningFixture(t)
	request.Cost.Items[6] = CostInput{
		Category: "test_review", Confidence: "unknown", Status: "unknown",
		Unknowns: []string{"selected_build_not_observed"},
	}
	_, report := mustBuildPlanning(t, request)
	if report.Cost.Total != nil || report.Cost.Band != "unknown" ||
		report.Risk.HighestKnownSeverity != "critical" || report.Impact.Status != "unknown" ||
		report.Impact.EvidenceStatus != "not_observed" || len(report.Impact.Investigations) != 6 {
		t.Fatal("unknown work or missing impact was promoted to a zero estimate or a settled verdict")
	}
}

func TestPlanningRejectsTamperedOrAmbiguousExactSource(t *testing.T) {
	request := planningFixture(t)
	var cases []Request
	edited := request
	edited.Evidence = slices.Clone(request.Evidence)
	edited.Evidence[2].Content = bytes.Clone(request.Evidence[2].Content)
	edited.Evidence[2].Content[0] ^= 1
	cases = append(cases, edited)
	mislabeled := request
	mislabeled.ContextPath = mislabeled.DesignPath
	cases = append(cases, mislabeled)
	invalidFloor := request
	invalidFloor.Floor.DeclaredMinimum = "L5"
	cases = append(cases, invalidFloor)
	detached := request
	detached.Evidence = append(slices.Clone(request.Evidence), SourceInput{"untracked/detached.md", []byte("not captured")})
	cases = append(cases, detached)
	reordered := request
	reordered.Evidence = slices.Clone(request.Evidence)
	reordered.Evidence[0], reordered.Evidence[1] = reordered.Evidence[1], reordered.Evidence[0]
	cases = append(cases, reordered)
	duplicate := request
	duplicate.Evidence = append(slices.Clone(request.Evidence), request.Evidence[len(request.Evidence)-1])
	cases = append(cases, duplicate)
	unsealed := request
	unsealed.ProjectProduction = bytes.ReplaceAll(request.ProjectProduction, []byte("planning-test-run"), []byte("detached-test-run"))
	cases = append(cases, unsealed)
	for _, spoof := range cases {
		if result, err := Build(spoof); err == nil || result != nil {
			t.Fatal("changed source or invalid declared input produced a report")
		}
	}
}

func planningFixture(t *testing.T) Request {
	t.Helper()
	inputs := planningSources(t)
	return Request{
		ProjectProduction: capturePlanningSources(t, inputs, "planning-test-project", "planning-test-run"),
		ChangeID:          "synthetic-backend-planning", ContextPath: testContext, DesignPath: testDesign,
		Evidence: inputs,
		Cost: CostRequest{
			BandThresholds: CandidateBands{MediumAt: 100, HighAt: 300, CriticalAt: 500},
			HorizonDays:    90, Items: declaredCostExample(), PolicyBasisPath: testEstimates,
		},
		Risk: RiskRequest{
			Bands:   RiskBands{MediumAt: 4, HighAt: 8, CriticalAt: 12},
			Hazards: declaredRiskExample(), PolicyBasisPath: testHazards,
		},
		Floor: FloorRequest{DeclaredMinimum: "L0", BackendTriggers: []string{"backend_behavior", "production_data"}},
	}
}

func declaredCostExample() []CostInput {
	cats := []string{"cross_team_coordination", "future_maintenance", "implementation",
		"migration_backfill", "operations_support", "rollout_rollback", "test_review"}
	result := make([]CostInput, 0, len(cats))
	for _, category := range cats {
		result = append(result, CostInput{
			Basis: "synthetic worksheet bounds", BasisPath: testEstimates, Category: category,
			Confidence: "low", MinMinutes: minute(1), MaxMinutes: minute(2), Status: "estimated",
		})
	}
	return result
}

func declaredRiskExample() []HazardInput {
	serious := HazardInput{
		ID: "loss-of-records", BasisPath: testHazards, Scenario: "Synthetic loss of production records",
		BlastRadius: "service-scoped", Reversibility: "requires restore", Exposure: "production",
		Detectability: "post-change", SecurityPrivacyData: "data", RiskOwner: "data-owner",
		Likelihood: 4, Impact: 4,
		Mitigation: &RiskMitigationInput{
			Owner: "data-owner", Target: "tested restore path", DueTrigger: "before-rollout", EvidencePath: testHazards,
		},
	}
	small := serious
	small.ID, small.Scenario, small.Likelihood, small.Impact, small.Mitigation =
		"minor-operator-delay", "Synthetic delay in admin review", 1, 1, nil
	return []HazardInput{serious, small}
}

func minute(v int64) *int64 { return &v }

func planningSources(t *testing.T) []SourceInput {
	t.Helper()
	inputs := []SourceInput{
		{testContext, []byte(`{"purpose":"synthetic planning fixture, not current"}`)},
		{testDesign, []byte("Synthetic backend design with no accepted decisions.\n")},
		{testEstimates, []byte("Caller-declared example minute ranges and candidate cutoffs.\n")},
		{testHazards, []byte("Caller-declared example likelihood, impact, proposal for restore.\n")},
	}
	for _, path := range []string{workflowPolicyFile, backendPolicyFile} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, SourceInput{path, raw})
	}
	slices.SortFunc(inputs, func(a, b SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	return inputs
}

func capturePlanningSources(t *testing.T, inputs []SourceInput, projectID, runID string) []byte {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, input := range inputs {
		path := filepath.Join(root, filepath.FromSlash(input.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, input.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runPlanningGit(t, git, root, "init", "-q", "--object-format=sha1")
	runPlanningGit(t, git, root, "add", "--", ".")
	runPlanningGit(t, git, root, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic planning sources")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	captured, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)}, projectID, runID)
	if err != nil {
		t.Fatal(err)
	}
	return captured.JSON()
}

func runPlanningGit(t *testing.T, git, root string, args ...string) {
	t.Helper()
	cmd := exec.Command(git, append([]string{"-C", root, "-c", "core.autocrlf=false"}, args...)...)
	cmd.Env = []string{"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-03-01T01:02:03Z", "GIT_COMMITTER_DATE=2020-03-01T01:02:03Z"}
	if result, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic capture git %v: %v: %s", args, err, result)
	}
}

func mustBuildPlanning(t *testing.T, request Request) ([]byte, planningWire) {
	t.Helper()
	raw, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report planningWire
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.G3Eligible || report.Authority != "none" || report.AssessmentJoinStatus != "not_performed" ||
		report.FreshnessStatus != "unknown" || !report.RequiresInvestigation || report.Impact.Status != "unknown" {
		t.Fatal("declared advisory assessments were elevated to classified impact or G3")
	}
	return raw, report
}

func sameJSON(t *testing.T, first, other any) bool {
	t.Helper()
	a, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(other)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(a, b)
}
