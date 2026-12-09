// Package aadmdiscretion derives a bounded declared rule field and pre-grant
// planning ceiling from one replayed source capture. It does not authenticate
// policy, apply rules, issue a grant, or execute a task.
package aadmdiscretion

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/changeplanning"
)

// Request selects two captured canonical documents in the exact V2 planning
// evidence: a bounded task profile and the associated rule-field inventory.
// Inputs must remain unchanged while Build or Replay is running.
type Request struct {
	Planning    changeplanning.RequestV2
	ProfilePath string
	RulesPath   string
}

// Build reconstructs V2; expected or caller-resealed planning reports do not
// supply inputs. The output describes declared applicability, never permission.
func Build(request Request) ([]byte, error) {
	if !documentPath(request.ProfilePath) || !documentPath(request.RulesPath) ||
		request.ProfilePath == request.RulesPath ||
		request.Planning.ContextPath == request.ProfilePath || request.Planning.ContextPath == request.RulesPath ||
		request.Planning.DesignPath == request.ProfilePath || request.Planning.DesignPath == request.RulesPath {
		return nil, fmt.Errorf("task profile and rules require distinct selected JSON paths")
	}
	planningRaw, err := changeplanning.BuildV2(request.Planning)
	if err != nil {
		return nil, fmt.Errorf("rule field: exact planning reconstruction: %w", err)
	}
	source, err := decodePlanningSource(planningRaw)
	if err != nil {
		return nil, err
	}
	profileRaw, profileProof, err := exactDocument(source, request.Planning.Evidence, request.ProfilePath, maxProfileBytes)
	if err != nil {
		return nil, err
	}
	rulesRaw, ruleProof, err := exactDocument(source, request.Planning.Evidence, request.RulesPath, maxRuleBytes)
	if err != nil {
		return nil, err
	}
	profile, rules, err := selectedDeclarations(profileRaw, rulesRaw, source, ruleProof)
	if err != nil {
		return nil, err
	}
	task := selectTask(profile, source)
	return sealReport(newReport(task, rules.Rules, source, planningRaw, profileProof, ruleProof))
}

// Replay compares a supplied result with an exact reconstruction from the
// declared inputs; result bytes cannot change rule selection or budget axes.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("expected rule field report is outside bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("rule field report does not match exact reconstruction")
	}
	return nil
}
