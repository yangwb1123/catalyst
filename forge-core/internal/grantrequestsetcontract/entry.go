package grantrequestsetcontract

import (
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

func validateEntry(value *Entry) (map[string]any, error) {
	request := &value.ProposalBoundGrantRequest
	transaction := &value.Transaction
	if err := pb.ValidateRequest(request); err != nil {
		return nil, fmt.Errorf("ProposalBoundGrantRequest: %w", err)
	}
	if err := kd.ValidateDecisionTransaction(transaction); err != nil {
		return nil, fmt.Errorf("DecisionTransaction: %w", err)
	}
	action, err := validateAction(value.RequestedAction)
	if err != nil {
		return nil, err
	}
	if err := validateProposalRelations(request, transaction, action); err != nil {
		return nil, err
	}
	return action, nil
}

func selectedOption(value *kd.DecisionTransaction) (*kd.DecisionOption, error) {
	for index := range value.Options {
		if value.Options[index].OptionID == value.SelectedOptionID {
			return &value.Options[index], nil
		}
	}
	return nil, fmt.Errorf("selected DecisionTransaction option is absent")
}

func validateProposalRelations(request *pb.Request, transaction *kd.DecisionTransaction,
	action map[string]any) error {
	selected, err := selectedOption(transaction)
	if err != nil {
		return err
	}
	digest, err := actionDigest(action)
	if err != nil {
		return err
	}
	if request.ProposalRef.DecisionTransactionID != transaction.DecisionTransactionID ||
		request.ProposalRef.DecisionTransactionSHA256 != transaction.DecisionTransactionSHA256 {
		return fmt.Errorf("request proposal_ref differs from DecisionTransaction")
	}
	if request.SelectedOptionID != transaction.SelectedOptionID ||
		request.RequestedActionSHA256 != selected.RequestedActionSHA256 || digest != selected.RequestedActionSHA256 {
		return fmt.Errorf("request/action identity differs from selected option")
	}
	if request.Capability != selected.Capability {
		return fmt.Errorf("request capability differs from selected option")
	}
	if request.Subject != transaction.Actor || !sameTaskScope(request.TaskBinding, transaction.TaskBinding) {
		return fmt.Errorf("request subject or task differs from DecisionTransaction")
	}
	if !requestBindingsMatch(request.Bindings, transaction) {
		return fmt.Errorf("request bindings differ from DecisionTransaction")
	}
	if !budgetAtOrBelow(transaction.Budget, request.Budget) {
		return fmt.Errorf("DecisionTransaction budget exceeds request ceiling")
	}
	if !usageAtOrBelow(action, request.Budget) || !usageAtOrBelow(action, transaction.Budget) {
		return fmt.Errorf("RequestedAction usage exceeds a proposal budget")
	}
	return validateActionScope(request.Scope, action)
}

func requestBindingsMatch(value pb.RequestBindings, transaction *kd.DecisionTransaction) bool {
	bindings := transaction.Bindings
	return value.ContextSHA256 == bindings.ContextSHA256 &&
		value.PolicySHA256 == bindings.PolicySHA256 &&
		value.SourceRevision == bindings.SourceRevision &&
		value.SourceTreeSHA256 == bindings.SourceTreeSHA256
}
