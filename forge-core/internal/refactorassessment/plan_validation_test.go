package refactorassessment

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestDeclaredPlanCanonicalSchema(t *testing.T) {
	plan := declaredPlanTestValue()
	raw := marshalDeclaredPlanForTest(t, plan)
	decoded, err := decodePlan(raw)
	if err != nil || !reflect.DeepEqual(decoded, plan) {
		t.Fatalf("canonical plan did not decode identically: %v", err)
	}
	mutants := map[string][]byte{
		"extra newline":     append(bytes.Clone(raw), '\n'),
		"unknown authority": append([]byte(`{"approval":true,`), raw[1:]...),
		"duplicate key":     append([]byte(`{"api_version":"",`), raw[1:]...),
		"missing field":     bytes.Replace(raw, []byte(`"depends_on":[],`), nil, 1),
		"null collection":   bytes.Replace(raw, []byte(`"depends_on":[]`), []byte(`"depends_on":null`), 1),
		"invalid UTF-8":     bytes.Replace(raw, []byte("Inspect"), []byte{0xff}, 1),
		"outside bound":     bytes.Repeat([]byte{' '}, maxPlanBytes+1),
	}
	for name, input := range mutants {
		t.Run(name, func(t *testing.T) {
			if _, err := decodePlan(input); err == nil {
				t.Fatal("invalid wire format accepted")
			}
		})
	}
}

func TestDeclaredPlanStructuralBounds(t *testing.T) {
	mutants := map[string]func(*planDeclaration){
		"unknown API version":     func(p *planDeclaration) { p.APIVersion = "v0" },
		"unsafe path":             func(p *planDeclaration) { p.Source.Path = "../service.go" },
		"uppercase digest":        func(p *planDeclaration) { p.Source.ContentSHA256 = strings.Repeat("A", 64) },
		"ambiguous selector":      func(p *planDeclaration) { p.Selector.Constructor = p.Selector.Receiver },
		"unordered methods":       func(p *planDeclaration) { p.Responsibilities[0].Methods = []string{"Write", "Read"} },
		"missing pattern":         func(p *planDeclaration) { p.Patterns = p.Patterns[1:] },
		"unknown disposition":     func(p *planDeclaration) { p.Patterns[0].Disposition = "accepted" },
		"missing change reason":   func(p *planDeclaration) { p.Responsibilities[0].ChangeReason = "" },
		"missing seam invariant":  func(p *planDeclaration) { p.Seams[0].Invariant = "" },
		"invisible prose control": func(p *planDeclaration) { p.Seams[0].Output = "result\u202e" },
		"missing rollback":        func(p *planDeclaration) { p.Migration[1].Rollback = "" },
		"missing trigger":         func(p *planDeclaration) { p.Migration[1].RollbackTrigger = "" },
		"missing retirement":      func(p *planDeclaration) { p.Migration[3].RetireWhen = "" },
	}
	for name, mutate := range mutants {
		t.Run(name, func(t *testing.T) {
			plan := declaredPlanTestValue()
			mutate(&plan)
			if _, err := decodePlan(marshalDeclaredPlanForTest(t, plan)); err == nil {
				t.Fatal("invalid authored plan shape accepted")
			}
		})
	}
}

func TestDeclaredPlanSourceAndReferenceClosure(t *testing.T) {
	metrics := &metricsEvidence{
		Methods:          []methodFact{{Name: "Read", Dependencies: []string{"store"}}, {Name: "Status"}, {Name: "Write", Dependencies: []string{"store"}}},
		ConstructorSlots: []dependencySlot{{Name: "store"}, {Name: "audit"}},
	}
	if err := validatePlanCoverage(declaredPlanTestValue(), metrics); err != nil {
		t.Fatalf("fully bound declaration rejected: %v", err)
	}
	if err := validatePlanCoverage(declaredPlanTestValue(), nil); err == nil {
		t.Fatal("unobserved source inventory accepted")
	}
	mutants := map[string]func(*planDeclaration){
		"missing method":        func(p *planDeclaration) { p.Responsibilities[0].Methods = []string{"Read"} },
		"duplicate claim":       func(p *planDeclaration) { p.Responsibilities[1].Methods = []string{"Read", "Status"} },
		"unknown method":        func(p *planDeclaration) { p.Responsibilities[0].Methods[1] = "Wrong" },
		"wrong slot":            func(p *planDeclaration) { p.Responsibilities[0].Dependencies = []string{"audit"} },
		"missing lexical slot":  func(p *planDeclaration) { p.Responsibilities[0].Dependencies = []string{} },
		"cross-owner case":      func(p *planDeclaration) { p.Characterization[0].Methods = []string{"Status"} },
		"unknown seam owner":    func(p *planDeclaration) { p.Seams[0].ResponsibilityID = "unknown" },
		"duplicate seam owner":  func(p *planDeclaration) { p.Seams[1].ResponsibilityID = p.Seams[0].ResponsibilityID },
		"duplicate extraction":  func(p *planDeclaration) { p.Migration[2].SeamID = p.Migration[1].SeamID },
		"omitted baseline case": func(p *planDeclaration) { p.Migration[0].Checks = []string{"data-case"} },
		"unknown case ref":      func(p *planDeclaration) { p.Migration[1].Checks = []string{"unknown"} },
		"omitted own seam case": func(p *planDeclaration) { p.Migration[2].Checks = []string{"data-case"} },
		"skip predecessor":      func(p *planDeclaration) { p.Migration[2].DependsOn = []string{"baseline"} },
		"forward dependency":    func(p *planDeclaration) { p.Migration[1].DependsOn = []string{"baseline", "retire"} },
	}
	for name, mutate := range mutants {
		t.Run(name, func(t *testing.T) {
			plan := declaredPlanTestValue()
			mutate(&plan)
			if err := validatePlanCoverage(plan, metrics); err == nil {
				t.Fatal("unbound declaration accepted")
			}
		})
	}
}

func marshalDeclaredPlanForTest(t *testing.T, plan planDeclaration) []byte {
	t.Helper()
	encoded, err := encodeCanonical(plan)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func declaredPlanTestValue() planDeclaration {
	return planDeclaration{
		APIVersion: planAPIVersion,
		Characterization: []characterizationCase{
			{ID: "data-case", ResponsibilityID: "data", Input: "Inspect a missing record", Expected: "Not found", Methods: []string{"Read"}},
			{ID: "status-case", ResponsibilityID: "status", Input: "Empty service", Expected: "Ready", Methods: []string{"Status"}},
		},
		Migration: declaredPlanTestMigration(),
		Patterns: []patternChoice{
			{Pattern: "aop", Disposition: "reject", Rationale: "Intercepting all requests obscures their failures"},
			{Pattern: "di", Disposition: "candidate", Rationale: "Preserve the existing store slot"},
			{Pattern: "event", Disposition: "defer", Rationale: "First verify read-after-write ordering"},
			{Pattern: "oop", Disposition: "candidate", Rationale: "Keep state mutation behind one facade"},
		},
		Responsibilities: []responsibilityDeclaration{
			{ID: "data", ChangeReason: "Record retention policy changes", StateOwner: "Store", PublicContract: "Read and write records", Methods: []string{"Read", "Write"}, Dependencies: []string{"store"}},
			{ID: "status", ChangeReason: "Readiness policy changes", StateOwner: "None", PublicContract: "Readiness", Methods: []string{"Status"}, Dependencies: []string{}},
		},
		Seams: []seamDeclaration{
			{ID: "data-seam", ResponsibilityID: "data", Input: "Record ID", Output: "Record or error", Owner: "Store adapter", DependencyDirection: "Facade to store adapter", Invariant: "Keep error identity", Target: "RecordStore"},
			{ID: "status-seam", ResponsibilityID: "status", Input: "Readiness query", Output: "Readiness value", Owner: "Service lifecycle", DependencyDirection: "Facade to readiness policy", Invariant: "Pure read", Target: "Readiness"},
		},
		Selector: Selector{Receiver: "Service", Constructor: "NewService"},
		Source:   planSourceLocator{ContentSHA256: strings.Repeat("a", 64), Path: "service.go"},
	}
}

func declaredPlanTestMigration() []migrationStep {
	return []migrationStep{
		{ID: "baseline", Phase: "baseline", Checks: []string{"data-case", "status-case"}, DependsOn: []string{}, Rollback: "Revert the harness", RollbackTrigger: "Harness has side effects"},
		{ID: "extract-data", Phase: "extract", SeamID: "data-seam", Checks: []string{"data-case"}, DependsOn: []string{"baseline"}, Rollback: "Restore direct store invocation", RollbackTrigger: "Error identity changes"},
		{ID: "extract-status", Phase: "extract", SeamID: "status-seam", Checks: []string{"status-case"}, DependsOn: []string{"extract-data"}, Rollback: "Restore the original readiness implementation", RollbackTrigger: "Readiness changes"},
		{ID: "retire", Phase: "retire", Checks: []string{"data-case", "status-case"}, DependsOn: []string{"extract-status"}, RetireWhen: "No callers register the old implementation", Rollback: "Restore the facade bindings", RollbackTrigger: "A caller loses readiness information"},
	}
}
