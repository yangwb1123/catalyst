package authorizedtransactionspeccontract

import (
	"bytes"
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

func validateGrantRef(value UnsignedProjection) error {
	reference := value.CapabilityGrantRef
	if err := shortText(reference.AuthorityDomain, "capability_grant_ref.authority_domain"); err != nil {
		return err
	}
	if !lowerHash(reference.GrantSHA256) {
		return fmt.Errorf("capability_grant_ref.grant_sha256 must be a lowercase SHA-256")
	}
	if reference.GrantID != "capability-grant-"+reference.GrantSHA256 {
		return fmt.Errorf("capability_grant_ref.grant_id must bind grant_sha256")
	}
	return nil
}

func validateApprovalPolicy(value ApprovalPolicy) error {
	if value.PolicyState != policyState || value.RequiredThreshold != nil ||
		value.SeparationOfDutiesProof != nil {
		return fmt.Errorf("approval policy evaluation fields must remain unavailable")
	}
	if value.RecordRefs == nil || len(value.RecordRefs) > maxApprovals {
		return fmt.Errorf("approval_policy.record_refs cardinality must be 0..%d", maxApprovals)
	}
	if err := validateApprovalRefs(value.RecordRefs); err != nil {
		return err
	}
	return validateAuthorityDomains(value.AuthorityDomains, value.RecordRefs)
}

func validateApprovalRefs(values []ApprovalRef) error {
	var prior []byte
	for index, value := range values {
		if !lowerHash(value.ApprovalSHA256) ||
			value.ApprovalID != "approval-record-"+value.ApprovalSHA256 {
			return fmt.Errorf("approval_policy.record_refs[%d] identity does not bind digest", index)
		}
		if err := shortText(value.AuthorityDomain,
			fmt.Sprintf("approval_policy.record_refs[%d].authority_domain", index)); err != nil {
			return err
		}
		raw, err := canonicalBytes(value, maxProjectionBytes)
		if err != nil {
			return err
		}
		if index > 0 && bytes.Compare(prior, raw) >= 0 {
			return fmt.Errorf("approval_policy.record_refs must be sorted and unique")
		}
		prior = raw
	}
	return nil
}

func validateAuthorityDomains(domains []string, refs []ApprovalRef) error {
	if domains == nil || len(domains) > maxApprovals {
		return fmt.Errorf("approval_policy.authority_domains cardinality must be 0..%d", maxApprovals)
	}
	for index, domain := range domains {
		if err := shortText(domain,
			fmt.Sprintf("approval_policy.authority_domains[%d]", index)); err != nil {
			return err
		}
		if index > 0 && domains[index-1] >= domain {
			return fmt.Errorf("approval_policy.authority_domains must be sorted and unique")
		}
	}
	expected := uniqueSortedDomains(refs)
	if len(domains) != len(expected) {
		return fmt.Errorf("approval_policy.authority_domains must project record_refs")
	}
	for index := range domains {
		if domains[index] != expected[index] {
			return fmt.Errorf("approval_policy.authority_domains must project record_refs")
		}
	}
	return nil
}

func shortText(value, label string) error {
	if len(value) == 0 || len(value) > 160 {
		return fmt.Errorf("%s must be non-empty text of at most 160 bytes", label)
	}
	return validateString(value)
}

func projectedTransaction(value *UnsignedProjection) *kd.DecisionTransaction {
	return &kd.DecisionTransaction{
		AccountableOwner: value.AccountableOwner, Actor: value.Actor,
		APIVersion: "forgeos.aadm.decision-transaction/v1", Attestations: value.Attestations,
		Bindings: value.Bindings, Budget: value.Budget, Canonicalization: canonicalization,
		Compensation: value.Compensation, CompletionCondition: value.CompletionCondition,
		CreatedAtUnixMS: value.CreatedAtUnixMS, DecisionTransactionID: value.DecisionTransactionID,
		DecisionTransactionSHA256: value.ProposalSHA256, GoalAtomRef: value.GoalAtomRef,
		GuardAtomRefs: value.GuardAtomRefs, IdempotencyKey: value.IdempotencyKey,
		Kind: "DecisionTransaction", Options: value.Options,
		ProofObligations:        value.ProofObligations,
		ReadArtifactReceiptRefs: value.ReadArtifactReceiptRefs,
		SelectedOptionID:        value.SelectedOptionID, SelectionBasisSHA256: value.SelectionBasisSHA256,
		TaskBinding: value.TaskBinding, TransactionMode: "structural_proposal_only",
		TriggerAtomRefs: value.TriggerAtomRefs, Verifier: value.Verifier,
		WritePreconditions: value.WritePreconditions, WriteSlots: value.WriteSlots,
	}
}

func validateProjectedTransaction(value *UnsignedProjection) error {
	if err := kd.ValidateDecisionTransaction(projectedTransaction(value)); err != nil {
		return fmt.Errorf("projected DecisionTransaction is invalid: %w", err)
	}
	if value.Compensation.Applicability != "not_applicable" {
		return fmt.Errorf("required compensation is unavailable in projection v1")
	}
	return nil
}
