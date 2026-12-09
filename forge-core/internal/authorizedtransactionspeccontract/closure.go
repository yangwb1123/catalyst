package authorizedtransactionspeccontract

import (
	"bytes"
	"encoding/json"
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

// DeriveProjectionClosure embeds exact upstream declarations and their unique projection.
func DeriveProjectionClosure(input DeclaredInputs) (*ProjectionClosure, error) {
	validated, err := validateInputs(input)
	if err != nil {
		return nil, err
	}
	if err := validateRelations(validated); err != nil {
		return nil, err
	}
	projection, err := deriveProjectionValidated(validated)
	if err != nil {
		return nil, err
	}
	value := &ProjectionClosure{
		APIVersion: closureAPI, ApprovalRecords: cloneRaws(validated.recordRaws),
		Attestations: kd.DecisionAttestations{}, Canonicalization: canonicalization,
		CapabilityGrant: cloneRaw(validated.grantRaw), ClosureID: "", ClosureSHA256: "",
		Kind: closureKind, RequestedAction: cloneRaw(validated.actionRaw), Result: successMarker,
		Transaction: *validated.transaction, UnsignedSpec: *projection,
	}
	digest, err := closureDigest(value)
	if err != nil {
		return nil, err
	}
	value.ClosureID, value.ClosureSHA256 = closurePrefix+digest, digest
	return cloneValue(value, maxClosureBytes)
}

func cloneRaws(values []json.RawMessage) []json.RawMessage {
	result := make([]json.RawMessage, len(values))
	for index, value := range values {
		result[index] = cloneRaw(value)
	}
	return result
}

func closureDigest(value *ProjectionClosure) (string, error) {
	blank := *value
	blank.ClosureID, blank.ClosureSHA256 = "", ""
	if err := validateClosureLocal(&blank, true); err != nil {
		return "", err
	}
	raw, err := canonicalBytes(&blank, maxClosureBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(closureDomain, raw), nil
}

func validateClosureLocal(value *ProjectionClosure, blank bool) error {
	if err := validateClosureContent(value); err != nil {
		return err
	}
	if blank {
		if value.ClosureID != "" || value.ClosureSHA256 != "" {
			return fmt.Errorf("closure digest input requires blank identity")
		}
	} else if !lowerHash(value.ClosureSHA256) ||
		value.ClosureID != closurePrefix+value.ClosureSHA256 {
		return fmt.Errorf("closure identity does not bind closure_sha256")
	}
	return nil
}

func validateClosureContent(value *ProjectionClosure) error {
	if value == nil {
		return fmt.Errorf("projection closure is nil")
	}
	if value.APIVersion != closureAPI || value.Canonicalization != canonicalization ||
		value.Kind != closureKind || value.Result != successMarker {
		return fmt.Errorf("projection closure constants differ")
	}
	if value.Attestations != (kd.DecisionAttestations{}) {
		return fmt.Errorf("all twenty-two closure attestations must remain false")
	}
	if value.ApprovalRecords == nil || len(value.ApprovalRecords) > maxApprovals {
		return fmt.Errorf("ApprovalRecord count must be 0..%d", maxApprovals)
	}
	_, err := canonicalBytes(value, maxClosureBytes)
	return err
}

func reconstructClosure(value *ProjectionClosure) (*ProjectionClosure, error) {
	return DeriveProjectionClosure(inputsFromClosure(value))
}

// ProjectionClosureDigest returns the unique digest for an exact closure body.
func ProjectionClosureDigest(value *ProjectionClosure) (string, error) {
	if err := validateClosureContent(value); err != nil {
		return "", err
	}
	expected, err := reconstructClosure(value)
	if err != nil {
		return "", err
	}
	if err := compareClosureIgnoringIdentity(value, expected); err != nil {
		return "", err
	}
	return expected.ClosureSHA256, nil
}

func compareClosureIgnoringIdentity(value, expected *ProjectionClosure) error {
	left, right := *value, *expected
	left.ClosureID, left.ClosureSHA256 = "", ""
	right.ClosureID, right.ClosureSHA256 = "", ""
	leftRaw, leftErr := canonicalBytes(&left, maxClosureBytes)
	rightRaw, rightErr := canonicalBytes(&right, maxClosureBytes)
	if leftErr != nil {
		return leftErr
	}
	if rightErr != nil || !bytes.Equal(leftRaw, rightRaw) {
		return fmt.Errorf("projection closure is not the exact deterministic closure")
	}
	return nil
}

// ValidateProjectionClosure validates all upstream declarations, relations, and digests.
func ValidateProjectionClosure(value *ProjectionClosure) error {
	if err := validateClosureLocal(value, false); err != nil {
		return err
	}
	expected, err := reconstructClosure(value)
	if err != nil {
		return err
	}
	if !canonicalEqual(value, expected) {
		return fmt.Errorf("projection closure differs from exact deterministic reconstruction")
	}
	return nil
}

// SealProjectionClosure seals an exact closure candidate with blank identity.
func SealProjectionClosure(value *ProjectionClosure) (*ProjectionClosure, error) {
	if err := validateClosureLocal(value, true); err != nil {
		return nil, err
	}
	expected, err := reconstructClosure(value)
	if err != nil {
		return nil, err
	}
	if err := compareClosureIgnoringIdentity(value, expected); err != nil {
		return nil, err
	}
	return expected, nil
}

// DecodeProjectionClosure strictly decodes one exact canonical closure.
func DecodeProjectionClosure(raw []byte) (*ProjectionClosure, error) {
	value, err := decodeExact[ProjectionClosure](raw, maxClosureBytes)
	if err != nil {
		return nil, err
	}
	return value, ValidateProjectionClosure(value)
}
