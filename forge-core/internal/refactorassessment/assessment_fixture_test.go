package refactorassessment

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"forgeos/forge-core/internal/projectsnapshot"
)

const assessmentFixtureGoPath = "synthetic/order_service.go"
const assessmentFixturePlanPath = "synthetic/refactor-plan.json"

var assessmentFixtureSelector = Selector{Constructor: "NewOrderService", Receiver: "OrderService"}

func captureAssessmentFixture(t *testing.T, code FileInput, plan *FileInput) []byte {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("native ADR-0070 capture is Linux-only")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeAssessmentFixture(t, root, code)
	if plan != nil {
		writeAssessmentFixture(t, root, *plan)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	assessmentGit(t, ctx, git, root, "init", "--quiet", "--template=", "--object-format=sha1")
	assessmentGit(t, ctx, git, root, "add", "--", ".")
	assessmentGit(t, ctx, git, root, "-c", "user.name=Synthetic Fixture", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgSign=false", "commit", "-qm", "capture synthetic OrderService")
	production, err := projectsnapshot.Capture(ctx, root, []string{"PATH=" + filepath.Dir(git)},
		"synthetic-godfile-order-service", "captured-lexical-refactor-fixture")
	if err != nil {
		t.Fatal(err)
	}
	return production.JSON()
}

func writeAssessmentFixture(t *testing.T, root string, selected FileInput) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(selected.Path))
	if !filepath.IsLocal(selected.Path) || os.MkdirAll(filepath.Dir(name), 0o755) != nil || os.WriteFile(name, selected.Source, 0o644) != nil {
		t.Fatal("could not write exact synthetic refactor preimage")
	}
}

func assessmentGit(t *testing.T, ctx context.Context, git, root string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = root
	cmd.Env = []string{"PATH=" + filepath.Dir(git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0", "LC_ALL=C"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated synthetic Git %s failed: %v %s", args[0], err, output)
	}
}

type syntheticPlanFacts struct {
	reason   string
	owner    string
	contract string
}

var declaredFixtureReasons = map[string]syntheticPlanFacts{
	"audit":       {"Audit envelope and retention constraints evolve independently of order transitions.", "audit-boundary", "Preserve ordering and report write failures without changing domain inputs."},
	"fulfillment": {"Availability and dispatch adapters vary with warehouse contracts.", "fulfillment-workflow", "Preserve accepted inputs and ordered fulfillment port observations."},
	"lifecycle":   {"Order transition and version rules evolve with the order lifecycle.", "order-lifecycle", "Preserve facade errors and eligible lifecycle observations."},
	"pricing":     {"Pricing calculations and rule inputs change independently of storage and delivery.", "pricing-rules", "Preserve the same calculated value and pricing port calls."},
	"risk":        {"Risk and policy checks can be revised without redesigning the order facade.", "risk-policy", "Preserve rejected-input behavior without initiating collaborator calls."},
}

var fixtureCaseMethods = map[string]string{"audit": "Record", "fulfillment": "Reserve", "lifecycle": "Create", "pricing": "Quote", "risk": "Review"}

func syntheticRefactorPlan(code FileInput, methods []godFileFixtureMethod) planDeclaration {
	value := planDeclaration{
		APIVersion: "forgeos.governance.declared-godfile-refactor-plan/v1",
		Selector:   assessmentFixtureSelector,
		Source:     planSourceLocator{ContentSHA256: rawDigest(code.Source), Path: code.Path},
		Patterns: []patternChoice{
			{Pattern: "aop", Disposition: "reject", Rationale: "Do not hide state or pricing rules in interceptors; no uniform failure/ordering envelope is proven."},
			{Pattern: "di", Disposition: "candidate", Rationale: "Reuse narrow explicit effect ports at their owned seams; keep the stable facade rather than adding a locator."},
			{Pattern: "event", Disposition: "defer", Rationale: "Autonomous consumers, schema lifecycle, outbox, retry, ordering and replay are not established here."},
			{Pattern: "oop", Disposition: "candidate", Rationale: "Keep lifecycle identity and rules together; prefer pure functions for independent pricing transformations."},
		},
	}
	for _, responsibility := range []string{"audit", "fulfillment", "lifecycle", "pricing", "risk"} {
		value.Responsibilities = append(value.Responsibilities, syntheticResponsibility(responsibility, methods))
		value.Seams = append(value.Seams, syntheticSeam(responsibility))
		selected := fixtureCaseMethods[responsibility]
		value.Characterization = append(value.Characterization, characterizationCase{
			ID: "case-" + responsibility, ResponsibilityID: responsibility, Methods: []string{selected},
			Input:    "Compare one valid fixture input and one rejected input across the stable facade.",
			Expected: "Preserve public values and errors, ordered eligible collaborator calls, and zero calls on rejected input.",
		})
	}
	value.Migration = syntheticMigration(value.Seams, value.Characterization)
	return value
}

func syntheticResponsibility(id string, methods []godFileFixtureMethod) responsibilityDeclaration {
	facts := declaredFixtureReasons[id]
	value := responsibilityDeclaration{ID: id, ChangeReason: facts.reason, StateOwner: facts.owner,
		PublicContract: facts.contract, Dependencies: []string{}}
	seen := make(map[string]bool)
	for _, method := range methods {
		if method.responsibility != id {
			continue
		}
		value.Methods = append(value.Methods, method.name)
		if !seen[method.dependency] {
			value.Dependencies = append(value.Dependencies, method.dependency)
			seen[method.dependency] = true
		}
	}
	sort.Strings(value.Methods)
	sort.Strings(value.Dependencies)
	return value
}

func syntheticSeam(id string) seamDeclaration {
	facts := declaredFixtureReasons[id]
	return seamDeclaration{ID: "seam-" + id, ResponsibilityID: id, Owner: facts.owner,
		Target: id + "-component", Input: "Existing facade request with explicit required port dependencies.",
		Output: "Existing public response/error and only the existing eligible effects.", Invariant: facts.contract,
		DependencyDirection: "facade_to_owned_port"}
}

func syntheticMigration(seams []seamDeclaration, refs []characterizationCase) []migrationStep {
	var checks []string
	for _, ref := range refs {
		checks = append(checks, ref.ID)
	}
	steps := []migrationStep{{ID: "baseline", Phase: "baseline", Checks: checks, DependsOn: []string{},
		Rollback: "Do not route any callers onto the proposed seam.", RollbackTrigger: "Missing or mismatched baseline characterization."}}
	previous := "baseline"
	for _, seam := range seams {
		current := "extract-" + seam.ResponsibilityID
		steps = append(steps, migrationStep{ID: current, Phase: "extract", SeamID: seam.ID,
			Checks: []string{"case-" + seam.ResponsibilityID}, DependsOn: []string{previous},
			Rollback:        "Restore the previous facade route and rerun baseline observations.",
			RollbackTrigger: "Any output, error, dependency order or observed effect differs."})
		previous = current
	}
	return append(steps, migrationStep{ID: "retire", Phase: "retire", Checks: checks, DependsOn: []string{previous},
		RetireWhen: "All facade callers are verified and all seam checks have actual reviewed evidence.",
		Rollback:   "Restore the previous facade route and retained implementation.", RollbackTrigger: "Any retained caller contract differs."})
}

func fixturePlanInput(t *testing.T, value planDeclaration) *FileInput {
	t.Helper()
	raw, err := encodeCanonical(value)
	if err != nil || strings.TrimSpace(string(raw)) != string(raw) {
		t.Fatalf("could not encode exact authored synthetic plan: %v", err)
	}
	return &FileInput{Path: assessmentFixturePlanPath, Source: raw}
}
