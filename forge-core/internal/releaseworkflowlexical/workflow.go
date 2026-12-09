package releaseworkflowlexical

const WorkflowPath = ".agent/workflows/deploy.yml"

type sourceText struct {
	Range sourceRange `json:"range"`
	Value string      `json:"value"`
}

type sourceBool struct {
	Range sourceRange `json:"range"`
	Value bool        `json:"value"`
}

type loopback struct {
	Action      sourceText `json:"action"`
	TargetPhase sourceText `json:"target_phase"`
}

type phaseDeclaration struct {
	Agent              sourceText   `json:"agent"`
	Emits              []sourceText `json:"emits"`
	FeedsForward       *sourceBool  `json:"feeds_forward"`
	ModelTier          sourceText   `json:"model_tier"`
	Name               sourceText   `json:"name"`
	OnFail             *loopback    `json:"on_fail"`
	Readonly           sourceBool   `json:"readonly"`
	RequiredGates      []string     `json:"required_gates"`
	RequiredGatesRange sourceRange  `json:"required_gates_range"`
}

type gateDeclaration struct {
	DurableWait   sourceBool `json:"durable_wait"`
	Expression    sourceText `json:"expression"`
	HumanApproval sourceText `json:"human_approval"`
	NextStage     sourceText `json:"next_stage"`
	OnRejected    loopback   `json:"on_rejected"`
	Type          sourceText `json:"type"`
}

type workflowDeclaration struct {
	ID                    sourceText         `json:"id"`
	OutputBindingContract sourceText         `json:"output_binding_contract"`
	Phases                []phaseDeclaration `json:"phases"`
	Readonly              sourceBool         `json:"readonly"`
	Stage                 sourceText         `json:"stage"`
	StopCondition         gateDeclaration    `json:"stop_condition"`
}

func extractWorkflow(raw []byte) (workflowDeclaration, error) {
	lines, err := splitWorkflowSource(raw)
	if err != nil {
		return workflowDeclaration{}, err
	}
	p := layout{lines: lines}
	workflow := p.workflowHeader()
	p.literal(0, "", "phases:")
	workflow.Phases = []phaseDeclaration{p.planning(), p.validation()}
	workflow.StopCondition = p.gate()
	if err := p.finish(); err != nil {
		return workflowDeclaration{}, err
	}
	return workflow, nil
}

func (p *layout) workflowHeader() workflowDeclaration {
	id := p.text(0, "id: ", "deploy")
	stage := p.text(0, "stage: ", "deploy")
	p.title()
	readonly := p.yes(0, "readonly: ")
	binding := p.text(0, "output_binding_contract: ", "local_digest_v1")
	p.description(0)
	return workflowDeclaration{ID: id, Stage: stage, Readonly: readonly, OutputBindingContract: binding}
}

func (p *layout) phase(name string) phaseDeclaration {
	phase := phaseDeclaration{
		Name:               p.text(2, "- name: ", name),
		Agent:              p.text(4, "agent: ", "release-engineer"),
		Readonly:           p.yes(4, "readonly: "),
		RequiredGates:      []string{},
		RequiredGatesRange: p.literal(4, "required_gates: ", "[]"),
		ModelTier:          p.text(4, "model_tier: ", "sonnet"),
	}
	if name == "release-planning" {
		declared := p.yes(4, "feeds_forward: ")
		phase.FeedsForward = &declared
	}
	p.description(4)
	p.literal(4, "", "emits:")
	return phase
}

func (p *layout) planning() phaseDeclaration {
	phase := p.phase("release-planning")
	for _, path := range []string{
		"docs/release/release-manifest.yml", "docs/release/deployment-plan.md",
		"docs/release/deployment-runbook.md", "docs/release/go-no-go-checklist.md",
	} {
		phase.Emits = append(phase.Emits, p.text(6, "- ", path))
	}
	return phase
}

func (p *layout) validation() phaseDeclaration {
	phase := p.phase("release-plan-validation")
	phase.Emits = []sourceText{p.text(6, "- ", "docs/release/deployment-validation.md")}
	p.literal(4, "", "on_fail:")
	back := p.loopback(6)
	phase.OnFail = &back
	return phase
}

func (p *layout) loopback(indent int) loopback {
	return loopback{
		Action:      p.text(indent, "action: ", "loop_back"),
		TargetPhase: p.text(indent, "target_phase: ", "release-planning"),
	}
}

func (p *layout) gate() gateDeclaration {
	p.literal(0, "", "stop_condition:")
	typ := p.text(2, "type: ", "human_gate")
	approval := p.text(2, "human_approval: ", "required")
	wait := p.yes(2, "durable_wait: ")
	const expr = "external_apply_evidence_verified_by_human == true"
	expression := sourceText{Value: expr, Range: p.literal(2, "expression: ", `"`+expr+`"`)}
	p.literal(2, "", "on_rejected:")
	rejected := p.loopback(4)
	p.literal(2, "", "on_approved:")
	next := p.text(4, "next_stage: ", "evolve")
	return gateDeclaration{Type: typ, HumanApproval: approval, DurableWait: wait,
		Expression: expression, OnRejected: rejected, NextStage: next}
}
