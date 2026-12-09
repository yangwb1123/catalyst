package releaseworkflowlexical

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const checkedInWorkflowSHA = "42342a74ce979fbf2eb46e2220d56bc770e6e40133e77037041cff2eaa8b43d3"

func checkedInWorkflow(t *testing.T) []byte {
	t.Helper()
	raw := readRepositorySource(t, WorkflowPath)
	if rawDigest(raw) != checkedInWorkflowSHA {
		t.Fatal("real checked-in workflow fixture bytes drifted")
	}
	return raw
}

func readRepositorySource(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCheckedInWorkflowDeclarationsAndRawSpans(t *testing.T) {
	raw := checkedInWorkflow(t)
	workflow, err := extractWorkflow(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !workflow.Readonly.Value || len(workflow.Phases) != 2 ||
		len(workflow.Phases[0].Emits) != 4 || len(workflow.Phases[1].Emits) != 1 {
		t.Fatalf("unexpected phase declarations: %+v", workflow)
	}
	assertRange(t, raw, workflow.ID.Range, "deploy")
	assertRange(t, raw, workflow.Readonly.Range, "true")
	assertText(t, raw, workflow.OutputBindingContract, "local_digest_v1")
	assertPhase(t, raw, workflow.Phases[0], "release-planning")
	assertPhase(t, raw, workflow.Phases[1], "release-plan-validation")
	want := []string{"docs/release/release-manifest.yml", "docs/release/deployment-plan.md",
		"docs/release/deployment-runbook.md", "docs/release/go-no-go-checklist.md",
		"docs/release/deployment-validation.md"}
	for i, output := range append(workflow.Phases[0].Emits, workflow.Phases[1].Emits...) {
		assertText(t, raw, output, want[i])
	}
	gate := workflow.StopCondition
	assertText(t, raw, gate.Type, "human_gate")
	assertText(t, raw, gate.HumanApproval, "required")
	assertRange(t, raw, gate.DurableWait.Range, "true")
	assertRange(t, raw, gate.Expression.Range, `"external_apply_evidence_verified_by_human == true"`)
	assertText(t, raw, gate.OnRejected.TargetPhase, "release-planning")
	assertText(t, raw, gate.NextStage, "evolve")
}

func assertPhase(t *testing.T, raw []byte, phase phaseDeclaration, name string) {
	t.Helper()
	assertText(t, raw, phase.Name, name)
	assertText(t, raw, phase.Agent, "release-engineer")
	assertText(t, raw, phase.ModelTier, "sonnet")
	assertRange(t, raw, phase.Readonly.Range, "true")
	assertRange(t, raw, phase.RequiredGatesRange, "[]")
	if !phase.Readonly.Value || phase.RequiredGates == nil || len(phase.RequiredGates) != 0 {
		t.Fatalf("unexpected fixed phase declaration: %+v", phase)
	}
	if name == "release-planning" {
		if phase.FeedsForward == nil || !phase.FeedsForward.Value || phase.OnFail != nil {
			t.Fatal("planning did not retain only its explicitly declared flow fields")
		}
		assertRange(t, raw, phase.FeedsForward.Range, "true")
		return
	}
	if phase.FeedsForward != nil || phase.OnFail == nil {
		t.Fatal("validation did not retain only its explicitly declared flow fields")
	}
	assertText(t, raw, phase.OnFail.Action, "loop_back")
	assertText(t, raw, phase.OnFail.TargetPhase, "release-planning")
}

func assertText(t *testing.T, raw []byte, got sourceText, want string) {
	t.Helper()
	if got.Value != want {
		t.Fatalf("declaration value = %q, want %q", got.Value, want)
	}
	assertRange(t, raw, got.Range, want)
}

func assertRange(t *testing.T, raw []byte, got sourceRange, want string) {
	t.Helper()
	if got.StartByte < 0 || got.EndByte <= got.StartByte || got.EndByte > len(raw) ||
		string(raw[got.StartByte:got.EndByte]) != want {
		t.Fatalf("range %+v does not identify exact raw token %q", got, want)
	}
}

func TestClosedWorkflowRejectsNearMissesAndForeignGrammar(t *testing.T) {
	raw := checkedInWorkflow(t)
	for _, edit := range []struct{ before, after string }{
		{"id: deploy", "id: &stage deploy"}, {"stage: deploy", "stage: *stage"},
		{"id: deploy", "id: !!str deploy"}, {"id: deploy", "id: deploy\nid: deploy"},
		{"id: deploy", "<<: {id: deploy}\nid: deploy"}, {"id: deploy", "---\nid: deploy"},
		{"title: 已", "title: '已"}, {"readonly: true", "readonly: on"},
		{"phases:", "phases: []"}, {"  - name:", "\t- name:"},
		{"    required_gates: []", "    required_gates: [forge-accept]"},
		{"    emits:", "    emits:\n      - docs/release/extra.md"},
		{"docs/release/deployment-plan.md", "docs/release/../deployment-plan.md"},
		{"docs/release/deployment-validation.md", "docs/release/deployment-plan.md"},
		{"  durable_wait: true", "  durable_wait: false"},
		{"external_apply_evidence_verified_by_human", "auto_approval"},
		{"    next_stage: evolve", "    next_stage: deploy"},
		{"    next_stage: evolve", "    next_stage: evolve\nenvironment: prod"},
	} {
		mutant := bytes.Replace(raw, []byte(edit.before), []byte(edit.after), 1)
		if bytes.Equal(mutant, raw) {
			t.Fatalf("non-mutating negative case %q", edit.before)
		}
		if _, err := extractWorkflow(mutant); err == nil {
			t.Errorf("accepted unsupported profile edit %q", edit.after)
		}
	}
	for _, foreign := range []string{".github/workflows/forge.yml", ".agent/workflows/rollback.yml"} {
		if _, err := extractWorkflow(readRepositorySource(t, foreign)); err == nil {
			t.Errorf("accepted %s as a deploy planning workflow", foreign)
		}
	}
}

func TestWorkflowSourceBoundsAndNoSyntheticOffsets(t *testing.T) {
	raw := checkedInWorkflow(t)
	for _, mutant := range [][]byte{
		nil,
		raw[:len(raw)-1],
		append(bytes.Clone(raw), 0xff, '\n'),
		[]byte(strings.Repeat("\n", maxLines+1)),
		[]byte("#" + strings.Repeat("x", maxLineBytes) + "\n"),
		[]byte(strings.Repeat("x", maxSourceBytes) + "\n"),
		[]byte(strings.ReplaceAll(string(raw), "\n", "\r\n")),
	} {
		if _, err := extractWorkflow(mutant); err == nil {
			t.Errorf("accepted unsupported raw source of %d bytes", len(mutant))
		}
	}
	prefixed := append([]byte("# comentários 中文\n"), raw...)
	workflow, err := extractWorkflow(prefixed)
	if err != nil {
		t.Fatal(err)
	}
	assertText(t, prefixed, workflow.Phases[1].Name, "release-plan-validation")
}
