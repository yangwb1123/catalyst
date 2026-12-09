package decisiondrift

import (
	"bytes"
	"fmt"
	"math"
)

// Build projects one bounded declared drift comparison. The ADR-0060 basis
// is absent only for DRAFT; other states require the exact assessed head
// and predecessor declarations. No ambient reads, authorization, CAS or
// state mutation are performed.
func Build(requestJSON, basisJSON []byte) ([]byte, error) {
	graph, err := frozenLifecycle()
	if err != nil {
		return nil, err
	}
	request, err := decodeRequest(requestJSON, graph)
	if err != nil {
		return nil, err
	}
	basis, err := bindBasis(request, graph, basisJSON)
	if err != nil {
		return nil, err
	}
	value := project(request, basis, graph, digest(requestDomain, requestJSON))
	return sealReport(value)
}

// Replay reconstructs the expected report from exact input bytes; it does
// not consume the report as a state or authorization declaration.
func Replay(expected, requestJSON, basisJSON []byte) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("decision drift expected report is outside its byte bound")
	}
	actual, err := Build(requestJSON, basisJSON)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("decision drift report is not the exact input reconstruction")
	}
	return nil
}

func project(request Request, basis declaredBasis, graph lifecycle, requestHash string) report {
	observed := request.Observed
	differences := relations{
		Context: compare(request.Baseline.ContextSHA256, observed.ContextSHA256),
		Policy:  compare(request.Baseline.PolicySHA256, observed.PolicySHA256),
		World:   compare(request.Baseline.WorldSHA256, observed.WorldSHA256),
	}
	value := report{
		APIVersion: ReportAPIVersion, AuthorizationDecision: "none", BasisAssessmentSHA256: basis.assessmentSHA256,
		Canonicalization: canonicalization, CASVerification: "not_performed", Current: request.Current,
		EvaluatedAtUnixMS: request.EvaluatedAtUnixMS, ExternalEffect: observed.ExternalEffect,
		Relations: differences, RequestSHA256: requestHash, Scope: request.Scope, StateAuthentication: "not_evaluated",
		TransitionVocabularySHA256: graph.sha256,
	}
	target, trigger := preferred(request.Current.State, observed.ExternalEffect, differences, graph)
	value.Trigger = trigger
	if target == "" {
		value.Disposition, value.ReasonCode = "no_declared_drift", "fingerprints_match"
		return value
	}
	value.PreferredState = &target
	value.Candidate, value.ReasonCode = propose(request, basis, graph, target)
	value.Disposition = "manual_reconciliation_required"
	if value.Candidate != nil {
		value.Disposition = "declared_transition_candidate"
	}
	return value
}

func compare(expected string, observed *string) string {
	if observed == nil {
		return "unknown"
	}
	if expected == *observed {
		return "match"
	}
	return "changed"
}

func preferred(state, effect string, differences relations, graph lifecycle) (string, string) {
	if effect == "unknown" {
		return stateQuarantined, "unknown_external_effect"
	}
	trigger := ""
	switch {
	case differences.Context == "changed" || differences.Policy == "changed" || differences.World == "changed":
		trigger = "declared_fingerprint_drift"
	case differences.Context == "unknown" || differences.Policy == "unknown" || differences.World == "unknown":
		trigger = "unknown_fingerprints"
	default:
		return "", "none"
	}
	if state == stateReleasing {
		return stateQuarantined, trigger
	}
	if graph.edges[state][stateRework] {
		return stateRework, trigger
	}
	return stateBlocked, trigger
}

func propose(request Request, basis declaredBasis, graph lifecycle, to string) (*candidate, string) {
	from := request.Current.State
	if from == to {
		return nil, "preferred_state_is_current"
	}
	kind := graph.edgeBasis(from, to, basis)
	if kind == "" {
		return nil, "preferred_edge_unlisted"
	}
	if request.Current.Sequence == math.MaxInt64 {
		return nil, "receipt_sequence_exhausted"
	}
	value := &candidate{EdgeBasis: kind, FromState: from, ToState: to}
	switch to {
	case stateRework:
		if request.ReworkTarget == nil {
			return nil, "declared_rework_target_required"
		}
		value.ReworkTarget = request.ReworkTarget
	case stateBlocked:
		value.ResumeState = &from
		if from == stateNeedsInfo {
			value.ResumeState = basis.resumeState
		}
	}
	return value, "one_listed_declared_edge"
}
