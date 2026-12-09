package decisiondrift

import (
	"fmt"
	"regexp"
)

var scopeID = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
var fingerprint = regexp.MustCompile(`^[0-9a-f]{64}$`)

func validateRequest(value Request, graph lifecycle) error {
	if value.APIVersion != RequestAPIVersion || value.Canonicalization != canonicalization {
		return fmt.Errorf("decision drift request API or canonicalization is unsupported")
	}
	if !validScope(value.Scope) || value.Observed.Scope != value.Scope {
		return fmt.Errorf("decision drift observation does not share the exact requested scope")
	}
	if value.Observed.ObservedAtUnixMS < 0 || value.Observed.ObservedAtUnixMS > value.EvaluatedAtUnixMS {
		return fmt.Errorf("decision drift comparison time does not cover the observation")
	}
	if !validateFingerprints(value.Baseline, value.Observed) {
		return fmt.Errorf("decision drift fingerprints must be exact lowercase SHA-256 or explicitly unknown")
	}
	switch value.Observed.ExternalEffect {
	case "none", "known", "unknown":
	default:
		return fmt.Errorf("decision drift external-effect declaration is unsupported")
	}
	if !validHead(value, graph) {
		return fmt.Errorf("decision drift head must bind the initial DRAFT or one exact declared receipt")
	}
	if target := value.ReworkTarget; target != nil && (!graph.reworkTargets[*target] || !graph.edges[stateRework][*target]) {
		return fmt.Errorf("decision drift rework target is outside the frozen rework edges")
	}
	return nil
}

func validScope(scope Scope) bool {
	return validID(scope.ChangeID) && validID(scope.ProjectID) && validID(scope.WorkID)
}

func validID(value string) bool { return len(value) <= 160 && scopeID.MatchString(value) }

func validateFingerprints(baseline Fingerprints, observed Observation) bool {
	return validHash(baseline.ContextSHA256) && validHash(baseline.PolicySHA256) && validHash(baseline.WorldSHA256) &&
		validOptionalHash(observed.ContextSHA256) && validOptionalHash(observed.PolicySHA256) && validOptionalHash(observed.WorldSHA256)
}

func validHead(request Request, graph lifecycle) bool {
	current := request.Current
	if !graph.states[current.State] {
		return false
	}
	if current.Sequence == 0 {
		return current.State == stateDraft && current.ReceiptSHA256 == nil && request.BasisRequestSHA256 == nil
	}
	return current.Sequence > 0 && current.ReceiptSHA256 != nil && validHash(*current.ReceiptSHA256) &&
		request.BasisRequestSHA256 != nil && validHash(*request.BasisRequestSHA256)
}

func validHash(value string) bool { return len(value) == 64 && fingerprint.MatchString(value) }

func validOptionalHash(value *string) bool { return value == nil || validHash(*value) }
