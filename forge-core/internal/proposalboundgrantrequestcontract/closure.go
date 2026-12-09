package proposalboundgrantrequestcontract

import (
	"fmt"

	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

// DeriveClosure embeds an exact ATS closure and its exact related request.
func DeriveClosure(value *ats.ProjectionClosure, request *Request) (*Closure, error) {
	if err := ValidateRequestRelations(value, request); err != nil {
		return nil, err
	}
	validatedATS, err := validatedATSClosure(value)
	if err != nil {
		return nil, err
	}
	validatedRequest, err := cloneValue(request, maxRequestBytes)
	if err != nil {
		return nil, err
	}
	grantDigest, err := GrantEnvelopeDigest(validatedATS.CapabilityGrant)
	if err != nil {
		return nil, err
	}
	approvalDigests, err := ApprovalEnvelopeDigests(validatedATS.ApprovalRecords)
	if err != nil {
		return nil, err
	}
	candidate := &Closure{APIVersion: closureAPI, ApprovalEnvelopeSHA256s: approvalDigests,
		ATSProjectionClosure: *validatedATS, Attestations: kd.DecisionAttestations{},
		Canonicalization: canonicalization, ClosureID: "", ClosureSHA256: "",
		GrantEnvelopeSHA256: grantDigest, Kind: closureKind,
		ProposalBoundGrantRequest: *validatedRequest, Result: successMarker}
	return SealClosure(candidate)
}

func validateClosureLocal(value *Closure, blankIdentity, ignoreIdentity bool) error {
	if value == nil {
		return fmt.Errorf("proposal binding closure is nil")
	}
	if value.APIVersion != closureAPI || value.Canonicalization != canonicalization ||
		value.Kind != closureKind || value.Result != successMarker {
		return fmt.Errorf("proposal binding closure fixed vocabulary drifted")
	}
	if !ignoreIdentity {
		if err := validateClosureIdentity(value, blankIdentity); err != nil {
			return err
		}
	}
	if value.Attestations != (kd.DecisionAttestations{}) {
		return fmt.Errorf("all twenty-two closure attestations must remain false")
	}
	if !lowerHash(value.GrantEnvelopeSHA256) {
		return fmt.Errorf("grant_envelope_sha256 is invalid")
	}
	if err := validateEnvelopeDigestList(value.ApprovalEnvelopeSHA256s); err != nil {
		return err
	}
	_, err := canonicalBytes(value, maxClosureBytes)
	return err
}

func validateClosureIdentity(value *Closure, blank bool) error {
	if blank && value.ClosureID == "" && value.ClosureSHA256 == "" {
		return nil
	}
	if !lowerHash(value.ClosureSHA256) {
		return fmt.Errorf("closure_sha256 must be 64 lowercase hexadecimal characters")
	}
	if value.ClosureID != closurePrefix+value.ClosureSHA256 {
		return fmt.Errorf("closure_id must bind closure_sha256")
	}
	return nil
}

func validateEnvelopeDigestList(values []string) error {
	if values == nil || len(values) > maxApprovals {
		return fmt.Errorf("approval_envelope_sha256s cardinality must be 0..%d", maxApprovals)
	}
	for index, value := range values {
		if !lowerHash(value) {
			return fmt.Errorf("approval_envelope_sha256s[%d] is invalid", index)
		}
	}
	return nil
}

func validateClosureComponents(value *Closure, blankIdentity, ignoreIdentity bool) error {
	if err := validateClosureLocal(value, blankIdentity, ignoreIdentity); err != nil {
		return err
	}
	atsClosure := &value.ATSProjectionClosure
	request := &value.ProposalBoundGrantRequest
	if err := ValidateRequestRelations(atsClosure, request); err != nil {
		return err
	}
	grantDigest, err := GrantEnvelopeDigest(atsClosure.CapabilityGrant)
	if err != nil || value.GrantEnvelopeSHA256 != grantDigest {
		return fmt.Errorf("grant_envelope_sha256 does not bind the complete Grant")
	}
	approvalDigests, err := ApprovalEnvelopeDigests(atsClosure.ApprovalRecords)
	if err != nil || !canonicalEqual(value.ApprovalEnvelopeSHA256s, approvalDigests) {
		return fmt.Errorf("approval envelope digests do not bind the ordered records")
	}
	if value.Attestations != request.Attestations {
		return fmt.Errorf("closure attestations must exactly copy request attestations")
	}
	return nil
}

// ClosureDigest returns the domain-separated digest after blanking only closure identity.
func ClosureDigest(value *Closure) (string, error) {
	if err := validateClosureComponents(value, false, true); err != nil {
		return "", err
	}
	blank := *value
	blank.ClosureID, blank.ClosureSHA256 = "", ""
	raw, err := canonicalBytes(&blank, maxClosureBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(closureDomain, raw), nil
}

// ValidateClosure validates all local identities, upstream documents, and relations.
func ValidateClosure(value *Closure) error {
	if err := validateClosureComponents(value, false, false); err != nil {
		return err
	}
	digest, err := ClosureDigest(value)
	if err != nil {
		return err
	}
	if value.ClosureSHA256 != digest {
		return fmt.Errorf("closure_sha256 does not match the canonical preimage")
	}
	return nil
}

// SealClosure derives identity for an exact candidate whose identity fields are blank.
func SealClosure(value *Closure) (*Closure, error) {
	if value == nil || value.ClosureID != "" || value.ClosureSHA256 != "" {
		return nil, fmt.Errorf("sealing a closure requires blank identity fields")
	}
	sealed, err := cloneValue(value, maxClosureBytes)
	if err != nil {
		return nil, err
	}
	if err := validateClosureComponents(sealed, true, false); err != nil {
		return nil, err
	}
	digest, err := ClosureDigest(sealed)
	if err != nil {
		return nil, err
	}
	sealed.ClosureID, sealed.ClosureSHA256 = closurePrefix+digest, digest
	return sealed, ValidateClosure(sealed)
}

// DecodeClosure strictly decodes one exact compact canonical closure.
func DecodeClosure(raw []byte) (*Closure, error) {
	value, err := decodeExact[Closure](raw, maxClosureBytes)
	if err != nil {
		return nil, err
	}
	return value, ValidateClosure(value)
}
