package authorizedtransactionspeccontract

import (
	"bytes"
	"fmt"
	"sort"

	"forgeos/forge-core/internal/approvalrecordcontract"
	"forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func validateRelations(input *validatedInputs) error {
	if err := validateProjectionRelations(input); err != nil {
		return err
	}
	return validateRequestedActionRelations(input)
}

func validateProjectionRelations(input *validatedInputs) error {
	transaction, grant := input.transaction, input.grant
	selected, err := selectedOption(transaction)
	if err != nil {
		return err
	}
	if !canonicalEqual(selected.Capability, grant["capability"]) {
		return fmt.Errorf("selected option capability differs from CapabilityGrant")
	}
	if !canonicalEqual(transaction.Actor, grant["subject"]) {
		return fmt.Errorf("transaction actor differs from CapabilityGrant subject")
	}
	if !canonicalEqual(transaction.TaskBinding, grant["task_binding"]) {
		return fmt.Errorf("transaction task binding differs from CapabilityGrant")
	}
	if err := validateCommonBindings(transaction, grant); err != nil {
		return err
	}
	if err := validateTransactionBudget(transaction, grant); err != nil {
		return err
	}
	_, err = projectApprovalPolicy(input)
	return err
}

func validateRequestedActionRelations(input *validatedInputs) error {
	selected, err := selectedOption(input.transaction)
	if err != nil {
		return err
	}
	actionDigest, err := capabilitygrantcontract.RequestedActionSHA256(input.action)
	if err != nil || selected.RequestedActionSHA256 != actionDigest {
		return fmt.Errorf("requested action does not bind the selected option")
	}
	if err := validateActionBudget(input.transaction, input.grant, input.action); err != nil {
		return err
	}
	if !scopeCovered(input.grant, input.action) {
		return fmt.Errorf("requested action is not covered by the declared Grant scope")
	}
	return nil
}

func selectedOption(transaction *kd.DecisionTransaction) (*kd.DecisionOption, error) {
	for index := range transaction.Options {
		if transaction.Options[index].OptionID == transaction.SelectedOptionID {
			return &transaction.Options[index], nil
		}
	}
	return nil, fmt.Errorf("selected option is absent")
}

func validateCommonBindings(transaction *kd.DecisionTransaction, grant map[string]any) error {
	bindings := object(grant, "bindings")
	pairs := map[string]string{
		"context_sha256":     transaction.Bindings.ContextSHA256,
		"policy_sha256":      transaction.Bindings.PolicySHA256,
		"source_revision":    transaction.Bindings.SourceRevision,
		"source_tree_sha256": transaction.Bindings.SourceTreeSHA256,
	}
	for field, expected := range pairs {
		if stringField(bindings, field) != expected {
			return fmt.Errorf("CapabilityGrant shared binding %s differs from transaction", field)
		}
	}
	return nil
}

func budgetRelations(transaction *kd.DecisionTransaction) []struct {
	usage, maximum string
	proposed       int64
} {
	return []struct {
		usage, maximum string
		proposed       int64
	}{
		{"call_count", "max_calls", transaction.Budget.MaxCalls},
		{"cost_usd_micros", "max_cost_usd_micros", transaction.Budget.MaxCostUSDMicros},
		{"input_tokens", "max_input_tokens", transaction.Budget.MaxInputTokens},
		{"network_bytes", "max_network_bytes", transaction.Budget.MaxNetworkBytes},
		{"output_bytes", "max_output_bytes", transaction.Budget.MaxOutputBytes},
		{"output_tokens", "max_output_tokens", transaction.Budget.MaxOutputTokens},
		{"timeout_ms", "timeout_ms", transaction.Budget.TimeoutMS},
	}
}

func validateTransactionBudget(transaction *kd.DecisionTransaction, grant map[string]any) error {
	grantBudget := object(grant, "budget")
	for _, pair := range budgetRelations(transaction) {
		if pair.proposed > intField(grantBudget, pair.maximum) {
			return fmt.Errorf("transaction budget %s exceeds Grant ceiling", pair.maximum)
		}
	}
	return nil
}

func validateActionBudget(transaction *kd.DecisionTransaction, grant, action map[string]any) error {
	grantBudget, usage := object(grant, "budget"), object(action, "usage")
	for _, pair := range budgetRelations(transaction) {
		ceiling := intField(grantBudget, pair.maximum)
		used := intField(usage, pair.usage)
		if used > ceiling || used > pair.proposed {
			return fmt.Errorf("requested usage %s exceeds a transaction or Grant ceiling", pair.usage)
		}
	}
	return nil
}

func projectGrantRef(grant map[string]any) op.CapabilityGrantRef {
	issuer := object(object(grant, "authority_proof"), "issuer")
	return op.CapabilityGrantRef{AuthorityDomain: stringField(issuer, "authority_domain"),
		GrantID: stringField(grant, "grant_id"), GrantSHA256: stringField(grant, "grant_sha256")}
}

func projectApprovalPolicy(input *validatedInputs) (ApprovalPolicy, error) {
	grantRefs := array(input.grant, "approval_refs")
	if len(grantRefs) != len(input.records) {
		return ApprovalPolicy{}, fmt.Errorf("ApprovalRecords do not exactly cover Grant approval_refs")
	}
	refs := make([]ApprovalRef, len(input.records))
	for index, record := range input.records {
		projected, err := approvalrecordcontract.ApprovalRef(record)
		if err != nil || !canonicalEqual(projected, grantRefs[index]) {
			return ApprovalPolicy{}, fmt.Errorf("ApprovalRecord[%d] does not resolve its ordered Grant ref", index)
		}
		refs[index] = approvalRefFromMap(projected)
	}
	domains := uniqueSortedDomains(refs)
	return ApprovalPolicy{AuthorityDomains: domains, PolicyState: policyState,
		RecordRefs: refs, RequiredThreshold: nil, SeparationOfDutiesProof: nil}, nil
}

func approvalRefFromMap(value map[string]any) ApprovalRef {
	return ApprovalRef{ApprovalID: stringField(value, "approval_id"),
		ApprovalSHA256:  stringField(value, "approval_sha256"),
		AuthorityDomain: stringField(value, "authority_domain")}
}

func uniqueSortedDomains(refs []ApprovalRef) []string {
	seen := make(map[string]struct{}, len(refs))
	for _, ref := range refs {
		seen[ref.AuthorityDomain] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for domain := range seen {
		result = append(result, domain)
	}
	sort.Strings(result)
	return result
}

func canonicalEqual(left, right any) bool {
	leftRaw, leftErr := canonicalBytes(left, maxClosureBytes)
	rightRaw, rightErr := canonicalBytes(right, maxClosureBytes)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftRaw, rightRaw)
}

func object(value map[string]any, field string) map[string]any {
	return value[field].(map[string]any)
}

func array(value map[string]any, field string) []any {
	return value[field].([]any)
}

func stringField(value map[string]any, field string) string {
	return value[field].(string)
}

func intField(value map[string]any, field string) int64 {
	return value[field].(int64)
}
