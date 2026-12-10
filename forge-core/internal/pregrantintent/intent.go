package pregrantintent

import (
	"bytes"
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

// Build seals a pre-Grant input for this exact profile, not an authorization.
// Positive output establishes only the closed relations of supplied bytes.
func Build(inputs Inputs) ([]byte, error) {
	if !within(inputs.DecisionTransactionJSON, maxTransaction) ||
		!within(inputs.RequestedActionJSON, maxAction) || !within(inputs.ReadArtifactReceiptJSON, maxReceipt) {
		return nil, fmt.Errorf("required native preimages exceed their byte bounds")
	}
	plan, err := decodePlan(inputs.PlanPayloadJSON)
	if err != nil {
		return nil, err
	}
	txn, err := kd.DecodeDecisionTransaction(inputs.DecisionTransactionJSON)
	if err != nil {
		return nil, fmt.Errorf("invalid native DecisionTransaction: %w", err)
	}
	if err := validateProposal(txn); err != nil {
		return nil, err
	}
	selected, err := bindAction(inputs.RequestedActionJSON, txn, plan.Reads[0])
	if err != nil {
		return nil, err
	}
	if err := bindReceipt(inputs.ReadArtifactReceiptJSON, txn, plan.Reads[0]); err != nil {
		return nil, err
	}
	output := project(txn, selected, plan, seal(planDomain, inputs.PlanPayloadJSON))
	raw, err := encode(output, maxIntent-64)
	if err != nil {
		return nil, err
	}
	output.IntentSHA256 = seal(intentDomain, raw)
	return encode(output, maxIntent)
}

func project(txn *kd.DecisionTransaction, selected kd.DecisionOption, plan PlanPayload, planSHA string) intent {
	return intent{
		AccountableOwner: txn.AccountableOwner, Actor: txn.Actor, APIVersion: IntentAPI,
		Authorization: "none", Bindings: txn.Bindings, Budget: txn.Budget,
		Canonicalization: canonicalization, Capability: selected.Capability,
		Causality: causeRefs{GoalAtomRef: txn.GoalAtomRef, GuardAtomRefs: txn.GuardAtomRefs,
			SelectionBasisSHA256: txn.SelectionBasisSHA256, TriggerAtomRefs: txn.TriggerAtomRefs},
		Compensation: txn.Compensation, CompletionCondition: txn.CompletionCondition, CreatedAtUnixMS: txn.CreatedAtUnixMS,
		DecisionTransactionID: txn.DecisionTransactionID, DecisionTransactionSHA256: txn.DecisionTransactionSHA256,
		DeclaredGrantRecipient: txn.Actor, EffectState: "not_attempted", IdempotencyKey: txn.IdempotencyKey,
		Plan: plan, PlanSHA256: planSHA, ProofObligations: txn.ProofObligations, ProofState: "obligations_unverified",
		RequestedActionSHA256: selected.RequestedActionSHA256, SelectedOptionID: selected.OptionID,
		TaskBinding: txn.TaskBinding, Verifier: txn.Verifier, WorldState: "declared_expectations_only",
	}
}

// Replay checks exact reconstruction. An expected or locally resealed intent
// is never considered authority and cannot replace any required preimage.
func Replay(expected []byte, inputs Inputs) error {
	if !within(expected, maxIntent) {
		return fmt.Errorf("expected intent violates its byte bound")
	}
	actual, err := Build(inputs)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("intent differs from the exact pre-Grant reconstruction")
	}
	return nil
}
