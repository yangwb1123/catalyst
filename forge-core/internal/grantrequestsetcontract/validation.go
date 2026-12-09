package grantrequestsetcontract

import (
	"fmt"
	"sort"
)

func validateSetLocal(value *GrantRequestSet, allowBlank bool) error {
	if value == nil {
		return fmt.Errorf("GrantRequestSet is nil")
	}
	if err := validateFixedVocabulary(value); err != nil {
		return err
	}
	if err := validateIdentity(value, allowBlank); err != nil {
		return err
	}
	if err := validateAttestations(value.Attestations); err != nil {
		return err
	}
	if !keyPattern.MatchString(value.IdempotencyKey) {
		return fmt.Errorf("idempotency_key must be 16..128 closed visible ASCII bytes")
	}
	if value.RequestedAtUnixMS < 0 || value.ExpiresAtUnixMS <= value.RequestedAtUnixMS ||
		value.ExpiresAtUnixMS-value.RequestedAtUnixMS > maxValidityMS {
		return fmt.Errorf("request-set validity must be ordered within five minutes")
	}
	actions, err := validateEntries(value)
	if err != nil {
		return err
	}
	if err := validateAggregate(value); err != nil {
		return err
	}
	return validateMatrix(value, actions)
}

func validateFixedVocabulary(value *GrantRequestSet) error {
	checks := []struct{ actual, expected, field string }{
		{value.APIVersion, setAPI, "api_version"}, {value.Kind, setKind, "kind"},
		{value.Canonicalization, canonicalization, "canonicalization"},
		{value.RequestSetMode, setMode, "request_set_mode"},
		{value.ProposalBindingState, proposalBindingState, "proposal_binding_state"},
		{value.RequesterAuthenticationState, notEvaluated, "requester_authentication_state"},
		{value.GrantAuthenticationState, notEvaluated, "grant_authentication_state"},
		{value.ApprovalAuthenticationState, notEvaluated, "approval_authentication_state"},
		{value.PolicyEvaluationState, notEvaluated, "policy_evaluation_state"},
		{value.FinalRiskEvaluationState, notEvaluated, "final_risk_evaluation_state"},
		{value.BudgetEvaluationState, notEvaluated, "budget_evaluation_state"},
		{value.ScopeEvaluationState, notEvaluated, "scope_evaluation_state"},
		{value.SeparationOfDutyEvaluationState, notEvaluated, "separation_of_duty_evaluation_state"},
		{value.AuthorizationDecision, authorizationNone, "authorization_decision"},
		{value.GrantIssuanceState, issuanceNotPerformed, "grant_issuance_state"},
		{value.IssuancePhase, issuancePhase, "issuance_phase"},
		{value.Persistence, persistenceNone, "persistence"},
	}
	for _, check := range checks {
		if check.actual != check.expected {
			return fmt.Errorf("%s must be %q", check.field, check.expected)
		}
	}
	return nil
}

func validateIdentity(value *GrantRequestSet, allowBlank bool) error {
	if allowBlank && value.RequestSetID == "" && value.RequestSetSHA256 == "" {
		return nil
	}
	if err := validateHash(value.RequestSetSHA256, "request_set_sha256"); err != nil {
		return err
	}
	if value.RequestSetID != setPrefix+value.RequestSetSHA256 {
		return fmt.Errorf("request_set_id must bind request_set_sha256")
	}
	return nil
}

func validateEntries(value *GrantRequestSet) ([]map[string]any, error) {
	if len(value.Entries) < 1 || len(value.Entries) > maxEntries {
		return nil, fmt.Errorf("entries cardinality must be 1..%d", maxEntries)
	}
	actions := make([]map[string]any, len(value.Entries))
	requestIDs := make([]string, len(value.Entries))
	transactionIDs := make([]string, len(value.Entries))
	transactionKeys := make([]string, len(value.Entries))
	requestKeys := make([]string, len(value.Entries))
	for index := range value.Entries {
		action, err := validateEntry(&value.Entries[index])
		if err != nil {
			return nil, fmt.Errorf("entries[%d]: %w", index, err)
		}
		actions[index] = action
		request := value.Entries[index].ProposalBoundGrantRequest
		requestIDs[index], requestKeys[index] = request.RequestSHA256, request.IdempotencyKey
		transactionIDs[index] = value.Entries[index].Transaction.DecisionTransactionSHA256
		transactionKeys[index] = value.Entries[index].Transaction.IdempotencyKey
		if err := validateEntrySetRelations(value, &value.Entries[index]); err != nil {
			return nil, err
		}
	}
	if !sort.StringsAreSorted(requestIDs) || hasDuplicate(requestIDs) {
		return nil, fmt.Errorf("entries must be strictly request_sha256-sorted and unique")
	}
	if hasDuplicate(transactionIDs) || hasDuplicate(transactionKeys) || hasDuplicate(requestKeys) {
		return nil, fmt.Errorf("entry transaction and idempotency identities must be unique")
	}
	return actions, nil
}

func validateEntrySetRelations(set *GrantRequestSet, entry *Entry) error {
	request := entry.ProposalBoundGrantRequest
	if request.Bindings != set.Bindings {
		return fmt.Errorf("entry request bindings differ from request-set bindings")
	}
	if request.RequestedAtUnixMS != set.RequestedAtUnixMS || request.ExpiresAtUnixMS != set.ExpiresAtUnixMS {
		return fmt.Errorf("entry request validity differs from request-set validity")
	}
	first := set.Entries[0].ProposalBoundGrantRequest.TaskBinding
	current := request.TaskBinding
	if current.RunID != first.RunID || current.ChangeID != first.ChangeID ||
		current.ProjectID != first.ProjectID || current.EnvironmentClass != first.EnvironmentClass ||
		current.EnvironmentID != first.EnvironmentID {
		return fmt.Errorf("entries must share run/change/project/environment task bindings")
	}
	return nil
}

func validateAggregate(value *GrantRequestSet) error {
	expected, err := checkedBudgetSum(value.Entries)
	if err != nil {
		return err
	}
	if expected != value.AggregateBudget {
		return fmt.Errorf("aggregate_budget differs from checked component sum")
	}
	return nil
}

func hasDuplicate(values []string) bool {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, exists := seen[value]; exists {
			return true
		}
		seen[value] = struct{}{}
	}
	return false
}
