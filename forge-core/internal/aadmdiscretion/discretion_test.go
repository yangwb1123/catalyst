//go:build linux

package aadmdiscretion

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestSelectedLocalUIRetainsHardRulesAndSuppressesOnlyAdvisoryDomains(t *testing.T) {
	request, _ := discretionFixture(t, false)
	raw, out := mustBuild(t, request)
	if out.Task.Kind != localUI || out.MinimumMateriality != "L2" {
		t.Fatal("bounded accessibility adjustment did not preserve the pinned L2 floor")
	}
	if !slices.Equal(ruleIDs(out.RuleField.Activated), []string{"A11Y", "DESIGN-SYSTEM", "LOCAL-ENGINEERING", "TRUTH"}) ||
		!slices.Equal(ruleIDs(out.RuleField.RetainedHard), []string{"DATA-INTEGRITY", "DIST-CRITICAL"}) ||
		!slices.Equal(ruleIDs(out.RuleField.Suppressed), []string{"DDD", "DIST-SPLIT"}) ||
		!slices.Equal(ruleIDs(out.RuleField.Unknown), []string{"DATA-MIGRATION"}) {
		t.Fatalf("hard rule dropped or advisory group misclassified: %+v", out.RuleField)
	}
	if out.PolicyCeiling.Information != "local_context" || out.PolicyCeiling.Planning != "local_variants" ||
		out.PolicyCeiling.Execution != "small_reversible_local_experiment_only_if_separately_authorized" ||
		out.PolicyCeiling.Learning != "candidate_proposals_only" {
		t.Fatal("local UI did not retain its exact planning-only dimensions")
	}
	if out.Profile.Path != fixtureProfile || out.RuleCatalog.Path != fixtureRules ||
		len(out.PlanningArtifactSHA256) != 64 || len(out.PlanningReportSHA256) != 64 {
		t.Fatal("native source and selected documents not joined")
	}
	checkExactWire(t, raw, out.ReportSHA256)
	out.EffectiveExecution = "granted"
	forged, err := sealReport(out)
	if err != nil || Replay(forged, request) == nil {
		t.Fatal("resealed execution promotion did not fail replay")
	}
}

func TestHighRiskMigrationBroadPlanningButNoExecution(t *testing.T) {
	request, _ := discretionFixture(t, true)
	_, out := mustBuild(t, request)
	if out.Task.Kind != highRiskMigration || out.MinimumMateriality != "L4" ||
		out.HumanReview != "required_by_known_risk_or_floor" ||
		out.PolicyCeiling.Execution != "none" || out.PolicyCeiling.Information != "broad_investigation" ||
		out.PolicyCeiling.Planning != "explore_differentiated_options" {
		t.Fatalf("high-risk migration did not independently constrain execution: %+v", out)
	}
	if !slices.Equal(ruleIDs(out.RuleField.Activated), []string{"DATA-INTEGRITY", "DATA-MIGRATION", "TRUTH"}) ||
		!slices.Equal(ruleIDs(out.RuleField.RetainedHard), []string{"DIST-CRITICAL"}) ||
		len(out.RuleField.Suppressed) != 0 {
		t.Fatal("migration dropped a hard rule or suppressed an area without an applicable local profile")
	}
}

func TestMixedOrUnknownRequirementsDoNotEarnSuppression(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Request, *TaskProfile)
	}{
		{"mixed surfaces", func(_ *Request, p *TaskProfile) { p.Surfaces = []string{"data", "ui"} }},
		{"partial scope coverage", func(_ *Request, p *TaskProfile) { p.Coverage = "partial" }},
		{"unknown reversibility", func(_ *Request, p *TaskProfile) { p.Reversibility = "unknown" }},
		{"higher pinned frontend floor", func(r *Request, _ *TaskProfile) { r.Planning.FrontendTriggers = []string{"shared_token_or_component"} }},
		{"known backend trigger", func(r *Request, _ *TaskProfile) { r.Planning.Floor.BackendTriggers = []string{"production_data"} }},
		{"unrated hazard", func(r *Request, _ *TaskProfile) { r.Planning.Risk.Hazards = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, profile := discretionFixture(t, false)
			tc.mutate(&request, &profile)
			recaptureProfile(t, &request, profile)
			_, out := mustBuild(t, request)
			if out.Task.Kind != undeterminedScope || out.PolicyCeiling.Execution != "none" || len(out.RuleField.Suppressed) != 0 ||
				!slices.Equal(ruleIDs(out.RuleField.Activated), []string{"TRUTH"}) ||
				!slices.Equal(ruleIDs(out.RuleField.RetainedHard), []string{"DATA-INTEGRITY", "DIST-CRITICAL"}) {
				t.Fatal("mixed or unsupported source lowered a hard floor, broadened execution or suppressed a rule")
			}
			if len(request.Planning.Floor.BackendTriggers) != 0 &&
				(out.HumanReview != "required_by_known_risk_or_floor" || out.IndependentRiskReview != "required_by_known_input") {
				t.Fatal("unknown task scope erased source-bound L4 review requirements")
			}
		})
	}
}

func TestCapturedWitnessPathUsesExactNonHTMLEscapedCanonicalWire(t *testing.T) {
	const selected = "draft/profile&design.json"
	request, _ := discretionFixture(t, false)
	request.ProfilePath = selected
	for i := range request.Planning.Evidence {
		if request.Planning.Evidence[i].Path == fixtureProfile {
			request.Planning.Evidence[i].Path = selected
			break
		}
	}
	recaptureFixture(t, &request)
	raw, out := mustBuild(t, request)
	if out.Profile.Path != selected || !bytes.Contains(raw, []byte(selected)) {
		t.Fatal("captured path is missing or used HTML escaping on canonical wire")
	}
	checkExactWire(t, raw, out.ReportSHA256)
}

func TestRuleFieldRejectsStaleSourceDetachedProfileAndRepinnedPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		mutate     func(*testing.T, *Request, TaskProfile)
	}{
		{"same-size stale rule bytes", "captured digest", func(t *testing.T, r *Request, _ TaskProfile) {
			adjustFixtureSource(r, fixtureRules, bytes.Replace(fixtureSource(t, *r, fixtureRules), []byte("DIST-SPLIT"), []byte("DIST-FRAUD"), 1))
		}},
		{"different declared change", "does not bind", func(t *testing.T, r *Request, p TaskProfile) {
			p.ChangeID = "another-declared-change"
			recaptureProfile(t, r, p)
		}},
		{"re-captured noncanonical declaration", "closed canonical JSON", func(t *testing.T, r *Request, _ TaskProfile) {
			adjustFixtureSource(r, fixtureProfile, append(bytes.Clone(fixtureSource(t, *r, fixtureProfile)), '\n'))
			recaptureFixture(t, r)
		}},
		{"re-captured changed frontend source", "exact pinned policy", func(t *testing.T, r *Request, _ TaskProfile) {
			adjustFixtureSource(r, fixtureFrontend, append(bytes.Clone(fixtureSource(t, *r, fixtureFrontend)), []byte("\n# changed source\n")...))
			recaptureFixture(t, r)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, profile := discretionFixture(t, false)
			tc.mutate(t, &request, profile)
			if raw, err := Build(request); err == nil || raw != nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("wrong failure for source drift: %v", err)
			}
		})
	}
}

func fixtureSource(t *testing.T, request Request, name string) []byte {
	t.Helper()
	for _, src := range request.Planning.Evidence {
		if src.Path == name {
			return src.Content
		}
	}
	t.Fatalf("missing %s fixture input", name)
	return nil
}

func mustBuild(t *testing.T, selected Request) ([]byte, report) {
	t.Helper()
	raw, err := Build(selected)
	if err != nil {
		t.Fatal(err)
	}
	var out report
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Authorization != "none" || out.EffectiveExecution != "none" || out.Freshness != "unknown" ||
		out.ScopeStatus != "declared_selected_rule_inventory_not_authenticated" || Replay(raw, selected) != nil {
		t.Fatal("declared bound bytes claimed currentness, execution or failed cold replay")
	}
	return raw, out
}

func checkExactWire(t *testing.T, raw []byte, checksum string) {
	t.Helper()
	var detached map[string]any
	if err := json.Unmarshal(raw, &detached); err != nil {
		t.Fatal(err)
	}
	canonical, err := independentWire(detached)
	if err != nil || !bytes.Equal(canonical, raw) {
		t.Fatal("report does not independently marshal in exact canonical order")
	}
	detached["report_sha256"] = ""
	preimage, err := independentWire(detached)
	if err != nil || rawSHA(append([]byte(reportDomain), preimage...)) != checksum {
		t.Fatal("report seal mismatches its canonical preimage")
	}
}

func independentWire(object any) ([]byte, error) {
	var raw bytes.Buffer
	w := json.NewEncoder(&raw)
	w.SetEscapeHTML(false)
	err := w.Encode(object)
	return bytes.TrimSuffix(raw.Bytes(), []byte{'\n'}), err
}

func ruleIDs(rows []ruleSelection) []string {
	result := make([]string, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.ID)
	}
	return result
}
