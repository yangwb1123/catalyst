//go:build linux

package aadmdiscretion

import (
	"cmp"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	fixtureBackend  = ".agent/engineering/backend-decision-gates.yml"
	fixtureFrontend = ".agent/engineering/frontend-design-gates.yml"
	fixtureWorkflow = ".agent/engineering/workflow-profiles.yml"
	fixtureBasis    = "draft/basis.md"
	fixtureContext  = "draft/context.json"
	fixtureDesign   = "draft/design.md"
	fixtureProfile  = "draft/profile.json"
	fixtureRules    = "draft/rules.json"
)

func discretionFixture(t *testing.T, migration bool) (Request, TaskProfile) {
	t.Helper()
	rules, err := CanonicalRuleInventoryJSON(RuleInventory{APIVersion: ruleAPI, Rules: []Rule{
		{"accessibility", "review_trigger", "A11Y", "policy"},
		{"data_integrity", "hard_gate", "DATA-INTEGRITY", "contract"},
		{"data_migration", "review_trigger", "DATA-MIGRATION", "contract"},
		{"domain_modeling", "guidance", "DDD", "heuristic"},
		{"design_system", "guidance", "DESIGN-SYSTEM", "heuristic"},
		{"distributed", "hard_gate", "DIST-CRITICAL", "contract"},
		{"distributed", "guidance", "DIST-SPLIT", "suggestion"},
		{"local_engineering", "review_trigger", "LOCAL-ENGINEERING", "policy"},
		{"security_privacy", "hard_gate", "TRUTH", "invariant"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	contextRaw := []byte(`{"fixture":"synthetic source-bound change"}`)
	designRaw := []byte("Synthetic design, not a reviewed migration or UI change.\n")
	profile := TaskProfile{APIVersion: profileAPI, ProjectID: "synthetic-project", RunID: "synthetic-run",
		ChangeID: "synthetic-ui-adjustment", ContextSHA256: rawSHA(contextRaw), DesignSHA256: rawSHA(designRaw),
		RuleCatalogSHA256: rawSHA(rules), Coverage: "complete", Kind: "ui_adjustment", Observability: "scoped",
		Reversibility: "reversible", Scope: "local_component", Surfaces: []string{"ui"}, Uncertainty: "bounded"}
	if migration {
		profile.ChangeID, profile.Kind, profile.Scope = "synthetic-migration", "data_migration", "system"
		profile.Surfaces, profile.Reversibility, profile.Uncertainty = []string{"backend", "data"}, "irreversible", "high"
	}
	selected := newFixturePlanning(profile, contextRaw, designRaw, rules)
	for _, path := range []string{fixtureBackend, fixtureFrontend, fixtureWorkflow} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		selected.Planning.Evidence = append(selected.Planning.Evidence, changeplanning.SourceInput{Path: path, Content: raw})
	}
	recaptureProfile(t, &selected, profile)
	return selected, profile
}

func newFixturePlanning(profile TaskProfile, contextRaw, designRaw, rules []byte) Request {
	plan := changeplanning.RequestV2{
		Request: changeplanning.Request{
			ChangeID: profile.ChangeID, ContextPath: fixtureContext, DesignPath: fixtureDesign,
			Evidence: []changeplanning.SourceInput{
				{Path: fixtureBasis, Content: []byte("Synthetic estimation and ordinal hazard declaration basis.\n")},
				{Path: fixtureContext, Content: contextRaw}, {Path: fixtureDesign, Content: designRaw},
				{Path: fixtureRules, Content: rules},
			},
			Cost: changeplanning.CostRequest{BandThresholds: changeplanning.CandidateBands{MediumAt: 10, HighAt: 20, CriticalAt: 50},
				HorizonDays: 30, Items: fixtureCost(), PolicyBasisPath: fixtureBasis},
			Risk: changeplanning.RiskRequest{Bands: changeplanning.RiskBands{MediumAt: 4, HighAt: 8, CriticalAt: 12}, PolicyBasisPath: fixtureBasis,
				Hazards: []changeplanning.HazardInput{
					{ID: "synthetic-hazard", BasisPath: fixtureBasis, BlastRadius: "declared synthetic surface", Detectability: "fixture check",
						Exposure: "declared scenario only", Impact: 1, Likelihood: 1, Reversibility: "declared", RiskOwner: "fixture-owner",
						Scenario: "Synthetic selected change may mismatch expected behavior", SecurityPrivacyData: "none declared in fixture"},
				}},
		},
		FrontendTriggers: []string{"accessibility", "component_change"},
	}
	if profile.Kind == "data_migration" {
		plan.FrontendTriggers = nil
		plan.Floor.BackendTriggers = []string{"persistence_schema", "production_data"}
		plan.Risk.Hazards[0].Impact, plan.Risk.Hazards[0].Likelihood = 4, 4
	}
	return Request{Planning: plan, ProfilePath: fixtureProfile, RulesPath: fixtureRules}
}

func fixtureCost() []changeplanning.CostInput {
	rows := []changeplanning.CostInput{}
	for _, category := range []string{"cross_team_coordination", "future_maintenance", "implementation",
		"migration_backfill", "operations_support", "rollout_rollback", "test_review"} {
		rows = append(rows, changeplanning.CostInput{Category: category, Status: "unknown", Confidence: "unknown",
			Unknowns: []string{"not_measured"}})
	}
	return rows
}

func recaptureProfile(t *testing.T, request *Request, profile TaskProfile) {
	t.Helper()
	encoded, err := CanonicalTaskProfileJSON(profile)
	if err != nil {
		t.Fatal(err)
	}
	adjustFixtureSource(request, fixtureProfile, encoded)
	recaptureFixture(t, request)
}

func adjustFixtureSource(request *Request, selected string, raw []byte) {
	cloned := slices.Clone(request.Planning.Evidence)
	for i := range cloned {
		if cloned[i].Path == selected {
			cloned[i].Content = raw
			request.Planning.Evidence = cloned
			return
		}
	}
	request.Planning.Evidence = append(cloned, changeplanning.SourceInput{Path: selected, Content: raw})
}

func recaptureFixture(t *testing.T, request *Request) {
	t.Helper()
	slices.SortFunc(request.Planning.Evidence, func(a, b changeplanning.SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, src := range request.Planning.Evidence {
		target := filepath.Join(root, filepath.FromSlash(src.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, src.Content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	fixtureGit(t, ctx, git, root, "init", "-q", "--template=", "--object-format=sha1")
	fixtureGit(t, ctx, git, root, "add", "--", ".")
	fixtureGit(t, ctx, git, root, "commit", "-qm", "selected synthetic task profile")
	envelope, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)}, "synthetic-project", "synthetic-run")
	if err != nil {
		t.Fatal(err)
	}
	request.Planning.ProjectProduction = envelope.JSON()
}

func fixtureGit(t *testing.T, ctx context.Context, git, root string, args ...string) {
	t.Helper()
	options := []string{"-C", root, "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false",
		"-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false"}
	cmd := exec.CommandContext(ctx, git, append(options, args...)...)
	cmd.Env = []string{"PATH=" + filepath.Dir(git), "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE=2020-03-01T01:02:03Z", "GIT_COMMITTER_DATE=2020-03-01T01:02:03Z"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture Git %v failed: %v %s", args, err, output)
	}
}
