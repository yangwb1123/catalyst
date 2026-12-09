package authorizedtransactionspeccontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

// DeriveUnsignedProjection deterministically projects exact declared upstream data.
func DeriveUnsignedProjection(input ProjectionInputs) (*UnsignedProjection, error) {
	validated, err := validateProjectionInputs(input)
	if err != nil {
		return nil, err
	}
	if err := validateProjectionRelations(validated); err != nil {
		return nil, err
	}
	return deriveProjectionValidated(validated)
}

func deriveProjectionValidated(input *validatedInputs) (*UnsignedProjection, error) {
	transaction := input.transaction
	policy, err := projectApprovalPolicy(input)
	if err != nil {
		return nil, err
	}
	value := &UnsignedProjection{
		AccountableOwner: transaction.AccountableOwner, Actor: transaction.Actor,
		APIVersion: projectionAPI, ApprovalPolicy: policy,
		Attestations: transaction.Attestations, AuthorizationDecision: authorizationDecision,
		AuthorizationReceiptID: nil, Bindings: transaction.Bindings, Budget: transaction.Budget,
		Canonicalization: canonicalization, CapabilityGrantRef: projectGrantRef(input.grant),
		Compensation: transaction.Compensation, CompletionCondition: transaction.CompletionCondition,
		CreatedAtUnixMS:       transaction.CreatedAtUnixMS,
		DecisionTransactionID: transaction.DecisionTransactionID,
		GoalAtomRef:           transaction.GoalAtomRef, GrantIssuanceReceiptID: nil,
		GuardAtomRefs: transaction.GuardAtomRefs, IdempotencyKey: transaction.IdempotencyKey,
		KernelSignature: nil, Kind: projectionKind, Options: transaction.Options,
		ProjectionMode: projectionMode, ProofObligations: transaction.ProofObligations,
		ProposalAuthorityBindingState: proposalBindingState,
		ProposalSHA256:                transaction.DecisionTransactionSHA256,
		ReadArtifactReceiptRefs:       transaction.ReadArtifactReceiptRefs,
		SelectedOptionID:              transaction.SelectedOptionID,
		SelectionBasisSHA256:          transaction.SelectionBasisSHA256, SpecSHA256: "",
		TaskBinding: transaction.TaskBinding, TriggerAtomRefs: transaction.TriggerAtomRefs,
		Verifier: transaction.Verifier, WritePreconditions: transaction.WritePreconditions,
		WriteSlots: transaction.WriteSlots,
	}
	digest, err := projectionDigest(value)
	if err != nil {
		return nil, err
	}
	value.SpecSHA256 = digest
	return cloneValue(value, maxProjectionBytes)
}

func projectionDigest(value *UnsignedProjection) (string, error) {
	blank := *value
	blank.SpecSHA256 = ""
	if err := validateProjectionLocal(&blank, true); err != nil {
		return "", err
	}
	raw, err := canonicalBytes(&blank, maxProjectionBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(projectionDomain, raw), nil
}

func validateProjectionLocal(value *UnsignedProjection, blank bool) error {
	if value == nil {
		return fmt.Errorf("unsigned projection is nil")
	}
	if value.APIVersion != projectionAPI || value.Canonicalization != canonicalization ||
		value.Kind != projectionKind || value.ProjectionMode != projectionMode ||
		value.AuthorizationDecision != authorizationDecision ||
		value.ProposalAuthorityBindingState != proposalBindingState {
		return fmt.Errorf("unsigned projection constants differ")
	}
	if value.Attestations != (kd.DecisionAttestations{}) {
		return fmt.Errorf("all twenty-two projection attestations must remain false")
	}
	if value.AuthorizationReceiptID != nil || value.GrantIssuanceReceiptID != nil ||
		value.KernelSignature != nil {
		return fmt.Errorf("receipt identifiers and kernel signature must remain null")
	}
	if err := validateGrantRef(*value); err != nil {
		return err
	}
	if err := validateApprovalPolicy(value.ApprovalPolicy); err != nil {
		return err
	}
	if err := validateProjectedTransaction(value); err != nil {
		return err
	}
	if blank && value.SpecSHA256 != "" {
		return fmt.Errorf("projection digest input must have blank spec_sha256")
	}
	if !blank && !lowerHash(value.SpecSHA256) {
		return fmt.Errorf("spec_sha256 must be a lowercase SHA-256")
	}
	_, err := canonicalBytes(value, maxProjectionBytes)
	return err
}

// UnsignedProjectionDigest returns only the local self digest. It does not
// establish that Grant or Approval references came from any upstream document.
func UnsignedProjectionDigest(value *UnsignedProjection) (string, error) {
	if value == nil {
		return "", fmt.Errorf("unsigned projection is nil")
	}
	if value.SpecSHA256 != "" && !lowerHash(value.SpecSHA256) {
		return "", fmt.Errorf("spec_sha256 must be blank or a lowercase SHA-256")
	}
	return projectionDigest(value)
}

// ValidateUnsignedProjection fresh-derives and compares the exact projection.
func ValidateUnsignedProjection(value *UnsignedProjection, input ProjectionInputs) error {
	if err := validateProjectionLocal(value, false); err != nil {
		return err
	}
	digest, err := projectionDigest(value)
	if err != nil {
		return err
	}
	if value.SpecSHA256 != digest {
		return fmt.Errorf("spec_sha256 does not match canonical preimage")
	}
	expected, err := DeriveUnsignedProjection(input)
	if err != nil {
		return err
	}
	if !canonicalEqual(value, expected) {
		return fmt.Errorf("unsigned projection differs from exact fresh derivation")
	}
	return nil
}

// SealUnsignedProjection seals only an exact fresh projection of the supplied inputs.
func SealUnsignedProjection(value *UnsignedProjection,
	input ProjectionInputs) (*UnsignedProjection, error) {
	if value == nil || value.SpecSHA256 != "" {
		return nil, fmt.Errorf("sealing projection requires blank spec_sha256")
	}
	if err := validateProjectionLocal(value, true); err != nil {
		return nil, err
	}
	expected, err := DeriveUnsignedProjection(input)
	if err != nil {
		return nil, err
	}
	if err := compareProjectionIgnoringDigest(value, expected); err != nil {
		return nil, err
	}
	return expected, nil
}

// DecodeUnsignedProjection strictly decodes and validates one canonical projection.
func DecodeUnsignedProjection(raw []byte, input ProjectionInputs) (*UnsignedProjection, error) {
	value, err := decodeExact[UnsignedProjection](raw, maxProjectionBytes)
	if err != nil {
		return nil, err
	}
	return value, ValidateUnsignedProjection(value, input)
}

func compareProjectionIgnoringDigest(value, expected *UnsignedProjection) error {
	left, right := *value, *expected
	left.SpecSHA256, right.SpecSHA256 = "", ""
	leftRaw, leftErr := canonicalBytes(&left, maxProjectionBytes)
	rightRaw, rightErr := canonicalBytes(&right, maxProjectionBytes)
	if leftErr != nil {
		return leftErr
	}
	if rightErr != nil || !bytes.Equal(leftRaw, rightRaw) {
		return fmt.Errorf("unsigned projection is not the exact fresh projection")
	}
	return nil
}

func domainDigest(domain, raw []byte) string {
	digest := sha256.New()
	digest.Write(domain)
	digest.Write(raw)
	return hex.EncodeToString(digest.Sum(nil))
}

func lowerHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && value == string(bytes.ToLower([]byte(value)))
}
