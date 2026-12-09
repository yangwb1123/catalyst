package proposalboundgrantrequestcontract

import (
	"bytes"
	"fmt"
	"strings"

	grantcontract "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

const frozenEffectVocabularySHA256 = "a45de832e43ccdbebcb22f183575039d451594bfbc9ec713105c657a6adda49f"

var allowedDistinctions = map[string]struct{}{
	"approver_not_issuer":    {},
	"approver_not_requester": {},
	"approver_not_subject":   {},
	"issuer_not_requester":   {},
	"issuer_not_subject":     {},
}

func validateRequestLocal(value *Request, blankIdentity bool) error {
	if value == nil {
		return fmt.Errorf("proposal-bound request is nil")
	}
	if err := validateRequestConstants(value); err != nil {
		return err
	}
	if err := validateRequestIdentity(value, blankIdentity); err != nil {
		return err
	}
	if value.Attestations != (kd.DecisionAttestations{}) {
		return fmt.Errorf("all twenty-two request attestations must remain false")
	}
	if err := validateRequestScalarFields(value); err != nil {
		return err
	}
	if err := validateRequestCollections(value); err != nil {
		return err
	}
	if err := validateRequestThroughGrant(value); err != nil {
		return err
	}
	_, err := canonicalBytes(value, maxRequestBytes)
	return err
}

func validateRequestConstants(value *Request) error {
	actual := []string{value.APIVersion, value.Canonicalization, value.Kind, value.RequestMode,
		value.ProposalBindingState, value.RequesterAuthenticationState,
		value.GrantAuthenticationState, value.ApprovalAuthenticationState,
		value.AuthorizationDecision, value.IssuancePhase}
	expected := []string{requestAPI, canonicalization, requestKind, requestMode,
		proposalBindingState, authenticationState, authenticationState,
		authenticationState, authorizationDecision, "plan_finalization"}
	for index := range actual {
		if actual[index] != expected[index] {
			return fmt.Errorf("proposal-bound request fixed vocabulary drifted")
		}
	}
	return nil
}

func validateRequestIdentity(value *Request, blank bool) error {
	if blank && value.RequestID == "" && value.RequestSHA256 == "" {
		return nil
	}
	if !lowerHash(value.RequestSHA256) {
		return fmt.Errorf("request_sha256 must be 64 lowercase hexadecimal characters")
	}
	if value.RequestID != requestPrefix+value.RequestSHA256 {
		return fmt.Errorf("request_id must bind request_sha256")
	}
	return nil
}

func validateRequestScalarFields(value *Request) error {
	if !lowerHash(value.ProposalRef.DecisionTransactionSHA256) ||
		value.ProposalRef.DecisionTransactionID != "decision-transaction-"+
			value.ProposalRef.DecisionTransactionSHA256 {
		return fmt.Errorf("proposal_ref identity is invalid")
	}
	if !lowerHash(value.RequestedActionSHA256) {
		return fmt.Errorf("requested_action_sha256 is invalid")
	}
	if !identifierPattern.MatchString(value.SelectedOptionID) {
		return fmt.Errorf("selected_option_id must match the frozen identifier grammar")
	}
	if !idempotencyPattern.MatchString(value.IdempotencyKey) {
		return fmt.Errorf("idempotency_key must use the closed 16..128 byte ASCII form")
	}
	return validateRequestTimes(value)
}

func validateRequestTimes(value *Request) error {
	start, end, ttl := value.RequestedAtUnixMS, value.ExpiresAtUnixMS, value.RequestedTTLMS
	if start < 0 || end < 0 || ttl < 0 {
		return fmt.Errorf("request time fields must be non-negative signed int64 integers")
	}
	if start >= end || end-start > maxRequestValidityMS {
		return fmt.Errorf("request validity must be ordered within five minutes")
	}
	if ttl < 1 || ttl > maxRequestedTTLMS {
		return fmt.Errorf("requested_ttl_ms must be within one day")
	}
	return nil
}

func validateRequestCollections(value *Request) error {
	if err := validateRequestBindings(value.Bindings); err != nil {
		return err
	}
	if err := validateRequestScope(value.Scope); err != nil {
		return err
	}
	if err := validateApprovalRefs(value.ApprovalRefs); err != nil {
		return err
	}
	if err := validateRequiredDistinctions(value.SeparationOfDuty.RequiredDistinctions); err != nil {
		return err
	}
	return validateUsagePolicy(value.UsagePolicy)
}

func validateRequestBindings(value RequestBindings) error {
	hashes := []string{value.ContextSHA256, value.ImpactSHA256, value.PlanSHA256,
		value.PolicySHA256, value.RiskSHA256, value.SourceTreeSHA256}
	for _, hash := range hashes {
		if !lowerHash(hash) {
			return fmt.Errorf("request bindings contain an invalid SHA-256")
		}
	}
	return boundedText(value.SourceRevision, "bindings.source_revision", 160)
}

func validateApprovalRefs(values []ApprovalRef) error {
	if values == nil || len(values) > maxApprovals {
		return fmt.Errorf("approval_refs cardinality must be 0..%d", maxApprovals)
	}
	var previous []byte
	for index, value := range values {
		if !lowerHash(value.ApprovalSHA256) ||
			value.ApprovalID != "approval-record-"+value.ApprovalSHA256 {
			return fmt.Errorf("approval_refs[%d] identity is invalid", index)
		}
		if err := boundedText(value.AuthorityDomain, "authority_domain", 160); err != nil {
			return err
		}
		current, err := canonicalBytes(value, maxRequestBytes)
		if err != nil || index > 0 && bytes.Compare(previous, current) >= 0 {
			return fmt.Errorf("approval_refs must be strictly canonical-byte sorted and unique")
		}
		previous = current
	}
	return nil
}

func validateRequiredDistinctions(values []string) error {
	if values == nil || len(values) < 1 || len(values) > len(allowedDistinctions) ||
		!sortedUniqueStrings(values) {
		return fmt.Errorf("required_distinctions must be a sorted non-empty closed set")
	}
	for _, value := range values {
		if _, exists := allowedDistinctions[value]; !exists {
			return fmt.Errorf("required_distinctions must be a sorted non-empty closed set")
		}
	}
	return nil
}

func validateUsagePolicy(value UsagePolicy) error {
	if !value.AtomicReservationRequired || !value.UsageLedgerRequired ||
		value.ConcurrentUse != "forbidden" || value.Replay != "receipt_only_no_reexecute" ||
		value.UncertainEffect != "quarantine" {
		return fmt.Errorf("usage_policy fixed safety fields drifted")
	}
	if value.ConsumptionMode != "bounded_calls" && value.ConsumptionMode != "single_use" {
		return fmt.Errorf("usage_policy consumption_mode is unsupported")
	}
	return nil
}

func validateRequestThroughGrant(value *Request) error {
	candidate, err := syntheticGrantCandidate(value)
	if err != nil {
		return err
	}
	if _, _, err := grantcontract.PrepareGrantForSigning(candidate); err != nil {
		return fmt.Errorf("request Grant components are invalid: %w", err)
	}
	return nil
}

func syntheticGrantCandidate(value *Request) (map[string]any, error) {
	requestMapValue, err := untypedFrom(value, maxRequestBytes)
	if err != nil {
		return nil, err
	}
	requestMap := requestMapValue.(map[string]any)
	bindings := requestMap["bindings"].(map[string]any)
	bindings["grant_request_sha256"] = strings.Repeat("0", 64)
	normalizeSyntheticPolicy(requestMap)
	return map[string]any{
		"api_version": "forgeos.capability-grant/v1", "approval_refs": requestMap["approval_refs"],
		"authority_proof": syntheticAuthorityProof(value), "bindings": bindings,
		"budget": requestMap["budget"], "canonicalization": canonicalization,
		"capability": requestMap["capability"], "effect_vocabulary_sha256": frozenEffectVocabularySHA256,
		"grant_id": "", "grant_sha256": "", "issuance_phase": value.IssuancePhase,
		"kind": "CapabilityGrant", "scope": syntheticValidationScope(),
		"separation_of_duty": requestMap["separation_of_duty"], "subject": requestMap["subject"],
		"task_binding": requestMap["task_binding"], "usage_policy": requestMap["usage_policy"],
		"validity": map[string]any{"expires_at_unix_ms": int64(1), "issued_at_unix_ms": int64(0),
			"not_before_unix_ms": int64(0), "transferable": false},
	}, nil
}

func syntheticValidationScope() map[string]any {
	resource := map[string]any{"match": "exact", "path": "README.md", "scope_kind": "repo_path"}
	return map[string]any{"allow": []any{map[string]any{"resources": []any{resource}}},
		"deny": []any{}, "effect_id": "repo.read"}
}

func normalizeSyntheticPolicy(requestMap map[string]any) {
	usage := requestMap["usage_policy"].(map[string]any)
	if usage["consumption_mode"] == "single_use" {
		requestMap["budget"].(map[string]any)["max_calls"] = int64(1)
	}
}

func syntheticAuthorityProof(value *Request) map[string]any {
	issuer := map[string]any{"authority_class": "external_operator",
		"authority_domain": "forgeos.proposal-bound-request-validator",
		"principal_id":     syntheticIssuerID(value.Subject, value.SeparationOfDuty.Requester),
		"principal_type":   "operator"}
	return map[string]any{"issuer": issuer, "key_id": "synthetic-validation-key",
		"proof_base64url": "", "proof_profile_id": "synthetic-validation/v1",
		"proof_profile_sha256": strings.Repeat("0", 64),
		"trust_domain":         "forgeos.proposal-bound-request-validator", "trust_epoch": int64(0)}
}

func syntheticIssuerID(subject, requester op.Principal) string {
	base := "proposal-bound-request-validator"
	for index := 0; ; index++ {
		candidate := base
		if index > 0 {
			candidate = fmt.Sprintf("%s-%d", base, index)
		}
		if !sameSyntheticPrincipal(candidate, subject) && !sameSyntheticPrincipal(candidate, requester) {
			return candidate
		}
	}
}

func sameSyntheticPrincipal(id string, value op.Principal) bool {
	return value.AuthorityDomain == "forgeos.proposal-bound-request-validator" &&
		value.PrincipalID == id && value.PrincipalType == "operator"
}
