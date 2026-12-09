package decisiondrift

import (
	"fmt"

	"forgeos/forge-core/internal/transitionreceiptcontract"
)

type declaredBasis struct {
	assessmentSHA256 *string
	resumeState      *string
}

func bindBasis(request Request, graph lifecycle, raw []byte) (declaredBasis, error) {
	if request.Current.Sequence == 0 {
		if len(raw) != 0 {
			return declaredBasis{}, fmt.Errorf("initial DRAFT must not supply an ADR-0060 basis")
		}
		return declaredBasis{}, nil
	}
	if len(raw) == 0 || len(raw) > maxBasisBytes {
		return declaredBasis{}, fmt.Errorf("ADR-0060 head basis is outside its byte bound")
	}
	basis, err := transitionreceiptcontract.DecodeCanonicalAssessmentRequest(raw)
	if err != nil {
		return declaredBasis{}, fmt.Errorf("decode ADR-0060 head basis: %w", err)
	}
	if basis["request_sha256"] != *request.BasisRequestSHA256 || basis["evaluated_at_unix_ms"] != request.EvaluatedAtUnixMS {
		return declaredBasis{}, fmt.Errorf("ADR-0060 basis digest or declared evaluation time does not match")
	}
	receipt := basis["transition_receipt"].(map[string]any)
	if !receiptMatches(request, receipt) {
		return declaredBasis{}, fmt.Errorf("ADR-0060 receipt does not bind the exact head, scope, observation time and baseline context/policy")
	}
	if prior, ok := basis["previous_receipt"].(map[string]any); ok {
		if !graph.possiblePredecessor(prior) {
			return declaredBasis{}, fmt.Errorf("ADR-0060 predecessor declares an impossible frozen edge or resume at its sequence")
		}
	}
	assessment, err := transitionreceiptcontract.AssessDeclared(basis)
	if err != nil {
		return declaredBasis{}, fmt.Errorf("assess ADR-0060 head basis: %w", err)
	}
	if !consistentHeadRelations(assessment["relations"].(map[string]any)) {
		return declaredBasis{}, fmt.Errorf("ADR-0060 head basis lacks a consistent declared chain, edge, target, recovery or timeline")
	}
	hash := assessment["assessment_sha256"].(string)
	result := declaredBasis{assessmentSHA256: &hash}
	if resume, ok := receipt["transition"].(map[string]any)["resume_state"].(string); ok {
		result.resumeState = &resume
	}
	return result, nil
}

func receiptMatches(request Request, receipt map[string]any) bool {
	transition := receipt["transition"].(map[string]any)
	task := receipt["task_binding"].(map[string]any)
	bindings := receipt["bindings"].(map[string]any)
	return receipt["receipt_sha256"] == *request.Current.ReceiptSHA256 && receipt["sequence"] == request.Current.Sequence &&
		transition["to_state"] == request.Current.State && transition["declared_at_unix_ms"].(int64) <= request.Observed.ObservedAtUnixMS &&
		receipt["work_id"] == request.Scope.WorkID && task["project_id"] == request.Scope.ProjectID && task["change_id"] == request.Scope.ChangeID &&
		bindings["context_sha256"] == request.Baseline.ContextSHA256 && bindings["policy_sha256"] == request.Baseline.PolicySHA256
}

func consistentHeadRelations(value map[string]any) bool {
	// Failed *declared* preconditions do not erase a caller-declared head or
	// make its effects safe. This checks structural relations only; no head
	// currentness, granted authority or precondition truth is inferred.
	return (value["chain"] == "initial_declared_chain" || value["chain"] == "same_declared_predecessor") &&
		value["continuity"] == "same_declared_state_continuity" && value["edge"] == "listed_declared_edge" &&
		value["recovery"] == "internally_consistent_declared_recovery" && value["target"] == "same_declared_target" &&
		value["temporal"] == "nondecreasing_declared_time"
}
