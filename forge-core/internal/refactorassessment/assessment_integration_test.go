package refactorassessment

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestCapturedGodFileAssessmentBindsMetricsAndDeclaredPlan(t *testing.T) {
	raw, inventory := godFileFixtureSource()
	goFile := FileInput{Path: assessmentFixtureGoPath, Source: raw}
	input := fixturePlanInput(t, syntheticRefactorPlan(goFile, inventory))
	request := Request{ProjectProduction: captureAssessmentFixture(t, goFile, input), GoSource: goFile,
		Selector: assessmentFixtureSelector, Plan: input}
	wire, value := requireRefactorReport(t, request)
	assertMeasuredGodFile(t, value, raw, inventory)
	assertBoundRefactorProposal(t, value, input)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	if _, err := exec.LookPath("git"); err == nil {
		t.Fatal("cold refactor replay unexpectedly has Git on PATH")
	}
	if err := Replay(wire, request); err != nil {
		t.Fatalf("cold refactor assessment: %v", err)
	}
	value.MigrationStatus = "performed"
	forged, err := sealReport(value)
	if err != nil || Replay(forged, request) == nil {
		t.Fatal("self-sealed unobserved migration claim was accepted")
	}
}

func TestCapturedGodFileUnknownsDoNotBecomeFindings(t *testing.T) {
	raw, _ := godFileFixtureSource()
	goFile := FileInput{Path: assessmentFixtureGoPath, Source: raw}
	request := Request{ProjectProduction: captureAssessmentFixture(t, goFile, nil), GoSource: goFile, Selector: assessmentFixtureSelector}
	_, value := requireRefactorReport(t, request)
	if value.Metrics == nil || value.Plan != nil || value.PlanSource != nil || value.PlanStatus != "not_selected" {
		t.Fatal("uncaptured plan became a proposal or original metrics were suppressed")
	}
	request.Selector.Constructor = "OtherConstructor"
	_, value = requireRefactorReport(t, request)
	if value.Metrics != nil || value.MetricsStatus != "unknown" || value.Plan != nil || !value.RequiresReview {
		t.Fatal("missing constructor became count zero or a refactor finding")
	}
}

func TestCapturedGodFileRejectsStaleBytesAndMissingMethod(t *testing.T) {
	raw, inventory := godFileFixtureSource()
	goFile := FileInput{Path: assessmentFixtureGoPath, Source: raw}
	plan := syntheticRefactorPlan(goFile, inventory)
	input := fixturePlanInput(t, plan)
	request := Request{ProjectProduction: captureAssessmentFixture(t, goFile, input), GoSource: goFile,
		Selector: assessmentFixtureSelector, Plan: input}
	t.Run("same_size_go", func(t *testing.T) {
		stale := request
		stale.GoSource.Source = bytes.Replace(raw, []byte("OrderService"), []byte("OrderCarrier"), 1)
		assertRefactorStalePreimage(t, raw, stale.GoSource.Source, stale)
	})
	t.Run("same_size_plan", func(t *testing.T) {
		input := *request.Plan
		input.Source = bytes.Replace(input.Source, []byte("narrow"), []byte("wider!"), 1)
		stale := request
		stale.Plan = &input
		if !json.Valid(input.Source) {
			t.Fatal("altered plan must still have valid JSON")
		}
		assertRefactorStalePreimage(t, request.Plan.Source, input.Source, stale)
	})
	t.Run("exact_capture_omits_method", func(t *testing.T) {
		last := &plan.Responsibilities[len(plan.Responsibilities)-1]
		for i, method := range last.Methods {
			if method != fixtureCaseMethods[last.ID] {
				last.Methods = slices.Delete(last.Methods, i, i+1)
				break
			}
		}
		omitted := fixturePlanInput(t, plan)
		if _, err := decodePlan(omitted.Source); err != nil {
			t.Fatalf("counterexample must have valid declared shape: %v", err)
		}
		request.Plan, request.ProjectProduction = omitted, captureAssessmentFixture(t, goFile, omitted)
		if got, err := Build(request); len(got) != 0 || err == nil || !strings.Contains(err.Error(), "does not cover the observed lexical inputs") {
			t.Fatalf("re-captured partial method map was not rejected at observed coverage: %v", err)
		}
	})
}

func requireRefactorReport(t *testing.T, request Request) ([]byte, report) {
	t.Helper()
	wire, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var value report
	if err := json.Unmarshal(wire, &value); err != nil {
		t.Fatal(err)
	}
	return wire, value
}

func assertMeasuredGodFile(t *testing.T, value report, raw []byte, inventory []godFileFixtureMethod) {
	t.Helper()
	m := value.Metrics
	if m == nil || m.PhysicalLines != 1200 || len(m.Methods) != 35 || len(m.ConstructorSlots) != 18 ||
		m.MethodPairCount != 595 || m.BranchCountProxy < 35 || value.Source.ContentSHA256 != rawDigest(raw) ||
		value.MetricsStatus != "selected_lexical_structure_observed" || bytes.Count(raw, []byte{'\n'}) != 1200 || raw[len(raw)-1] != '\n' {
		t.Fatal("exact fixture does not yield 1200 physical lines, 35 local methods and 18 constructor slots")
	}
	assertRefactorSpanPrefix(t, raw, m.ReceiverDefinition, "OrderService struct")
	assertRefactorSpanPrefix(t, raw, m.ConstructorDefinition, "func NewOrderService(")
	methodSlots := make(map[string]string, len(inventory))
	for _, expected := range inventory {
		methodSlots[expected.name] = expected.dependency
	}
	for _, method := range m.Methods {
		assertRefactorSpanPrefix(t, raw, method.Definition, "func (service *OrderService) "+method.Name+"(")
		if expected, ok := methodSlots[method.Name]; !ok || !slices.Equal(method.Dependencies, []string{expected}) {
			t.Fatalf("local lexical collaborator for %q drifted", method.Name)
		}
	}
}

func assertRefactorSpanPrefix(t *testing.T, raw []byte, span sourceSpan, expected string) {
	t.Helper()
	if span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(raw) || !bytes.HasPrefix(raw[span.StartByte:span.EndByte], []byte(expected)) {
		t.Fatalf("source span %+v does not select %q in the exact captured preimage", span, expected)
	}
}

func assertBoundRefactorProposal(t *testing.T, value report, input *FileInput) {
	t.Helper()
	if value.Plan == nil || value.PlanStatus != "declared_plan_bound" || value.PlanSource == nil ||
		value.PlanSource.Path != input.Path || value.PlanSource.ContentSHA256 != rawDigest(input.Source) ||
		len(value.Plan.Responsibilities) != 5 || len(value.Plan.Seams) != 5 || len(value.Plan.Patterns) != 4 ||
		len(value.Plan.Characterization) != 5 || len(value.Plan.Migration) != 7 || len(value.ResponsibilityMap) != 5 {
		t.Fatal("assessment lost the exact proposal obligations")
	}
	for i, role := range value.Plan.Responsibilities {
		mapped := value.ResponsibilityMap[i]
		if len(role.Methods) != 7 || role.ChangeReason == "" || role.StateOwner == "" || role.PublicContract == "" {
			t.Fatalf("unbound fixture responsibility %s", role.ID)
		}
		if mapped.ID != role.ID || mapped.DeclaredMethodBytes <= 0 || mapped.MethodCount != 7 ||
			mapped.TotalReceiverMethods != 35 || len(mapped.Methods) != 7 {
			t.Fatalf("missing exact source coverage of authored role %s", role.ID)
		}
	}
	if value.Atomic || value.Authorization != "none" || !value.RequiresReview || value.CharacterizationStatus != "not_observed" ||
		value.RollbackStatus != "not_observed" || value.MigrationStatus != "not_performed" ||
		value.HistoryCouplingStatus != "unknown" || value.SemanticCohesionStatus != "unknown" || value.SystemImpactStatus != "unknown" {
		t.Fatal("lexical fixture report overclaimed facts, actions, review or migration completion")
	}
}

func assertRefactorStalePreimage(t *testing.T, original, stale []byte, request Request) {
	t.Helper()
	if len(original) != len(stale) || bytes.Equal(original, stale) {
		t.Fatal("counterexample must change bytes while preserving size")
	}
	if raw, err := Build(request); len(raw) != 0 || err == nil || !strings.Contains(err.Error(), "exact regular capture evidence") {
		t.Fatalf("altered preimage bypassed capture boundary: %v", err)
	}
}
