package proposalboundgrantrequestcontract

import (
	"encoding/json"
	"fmt"

	approvalcontract "forgeos/forge-core/internal/approvalrecordcontract"
	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	grantcontract "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

var requestBindingFields = []string{
	"context_sha256", "impact_sha256", "plan_sha256", "policy_sha256",
	"risk_sha256", "source_revision", "source_tree_sha256",
}

// DeriveRequest projects the exact proposal and Grant declarations into a sealed request.
func DeriveRequest(value *ats.ProjectionClosure, metadata RequestMetadata) (*Request, error) {
	closure, err := validatedATSClosure(value)
	if err != nil {
		return nil, err
	}
	grant, err := decodeGrant(closure.CapabilityGrant)
	if err != nil {
		return nil, err
	}
	request, err := deriveRequestValidated(closure, grant, metadata)
	if err != nil {
		return nil, err
	}
	if err := validateApprovalProfile(closure, request); err != nil {
		return nil, err
	}
	return request, nil
}

func deriveRequestValidated(closure *ats.ProjectionClosure, grant map[string]any,
	metadata RequestMetadata) (*Request, error) {
	request, err := requestCandidate(closure, grant, metadata)
	if err != nil {
		return nil, err
	}
	return SealRequest(request)
}

func requestCandidate(closure *ats.ProjectionClosure, grant map[string]any,
	metadata RequestMetadata) (*Request, error) {
	parts, err := decodeRequestParts(grant)
	if err != nil {
		return nil, err
	}
	selected, err := selectedOption(&closure.Transaction)
	if err != nil {
		return nil, err
	}
	return &Request{
		APIVersion: requestAPI, ApprovalAuthenticationState: authenticationState,
		ApprovalRefs: parts.approvals, Attestations: kd.DecisionAttestations{},
		AuthorizationDecision: authorizationDecision, Bindings: parts.bindings,
		Budget: parts.budget, Canonicalization: canonicalization, Capability: parts.capability,
		ExpiresAtUnixMS: metadata.ExpiresAtUnixMS, GrantAuthenticationState: authenticationState,
		IdempotencyKey: metadata.IdempotencyKey, IssuancePhase: "plan_finalization",
		Kind: requestKind, ProposalBindingState: proposalBindingState,
		ProposalRef: proposalReference(&closure.Transaction), RequestID: "", RequestMode: requestMode,
		RequestSHA256: "", RequestedActionSHA256: selected.RequestedActionSHA256,
		RequestedAtUnixMS: metadata.RequestedAtUnixMS, RequestedTTLMS: metadata.RequestedTTLMS,
		RequesterAuthenticationState: authenticationState, Scope: parts.scope,
		SelectedOptionID: closure.Transaction.SelectedOptionID, SeparationOfDuty: parts.separation,
		Subject: parts.subject, TaskBinding: parts.task, UsagePolicy: parts.usage,
	}, nil
}

type requestParts struct {
	approvals  []ApprovalRef
	bindings   RequestBindings
	budget     kd.Budget
	capability op.CapabilityIdentity
	scope      Scope
	separation SeparationOfDuty
	subject    op.Principal
	task       op.TaskBinding
	usage      UsagePolicy
}

func decodeRequestParts(grant map[string]any) (requestParts, error) {
	var result requestParts
	bindings := projectRequestBindings(objectField(grant, "bindings"))
	conversions := []func() error{
		func() (err error) {
			result.approvals, err = typedFrom[[]ApprovalRef](grant["approval_refs"], maxRequestBytes)
			return
		},
		func() (err error) {
			result.bindings, err = typedFrom[RequestBindings](bindings, maxRequestBytes)
			return
		},
		func() (err error) {
			result.budget, err = typedFrom[kd.Budget](grant["budget"], maxRequestBytes)
			return
		},
		func() (err error) {
			result.capability, err = typedFrom[op.CapabilityIdentity](grant["capability"], maxRequestBytes)
			return
		},
		func() (err error) { result.scope, err = typedFrom[Scope](grant["scope"], maxRequestBytes); return },
		func() (err error) {
			result.separation, err = typedFrom[SeparationOfDuty](grant["separation_of_duty"], maxRequestBytes)
			return
		},
		func() (err error) {
			result.subject, err = typedFrom[op.Principal](grant["subject"], maxRequestBytes)
			return
		},
		func() (err error) {
			result.task, err = typedFrom[op.TaskBinding](grant["task_binding"], maxRequestBytes)
			return
		},
		func() (err error) {
			result.usage, err = typedFrom[UsagePolicy](grant["usage_policy"], maxRequestBytes)
			return
		},
	}
	for _, convert := range conversions {
		if err := convert(); err != nil {
			return requestParts{}, fmt.Errorf("Grant projection is not representable: %w", err)
		}
	}
	return result, nil
}

func projectRequestBindings(grantBindings map[string]any) map[string]any {
	result := make(map[string]any, len(requestBindingFields))
	for _, field := range requestBindingFields {
		result[field] = grantBindings[field]
	}
	return result
}

func selectedOption(transaction *kd.DecisionTransaction) (*kd.DecisionOption, error) {
	for index := range transaction.Options {
		if transaction.Options[index].OptionID == transaction.SelectedOptionID {
			return &transaction.Options[index], nil
		}
	}
	return nil, fmt.Errorf("selected DecisionTransaction option is absent")
}

func proposalReference(transaction *kd.DecisionTransaction) ProposalRef {
	return ProposalRef{DecisionTransactionID: transaction.DecisionTransactionID,
		DecisionTransactionSHA256: transaction.DecisionTransactionSHA256}
}

// ValidateRequestRelations checks the exact proposal/request/Grant/Approval graph.
func ValidateRequestRelations(value *ats.ProjectionClosure, request *Request) error {
	closure, err := validatedATSClosure(value)
	if err != nil {
		return err
	}
	if err := ValidateRequest(request); err != nil {
		return err
	}
	grant, err := decodeGrant(closure.CapabilityGrant)
	if err != nil {
		return err
	}
	metadata := metadataFromRequest(request)
	expected, err := deriveRequestValidated(closure, grant, metadata)
	if err != nil {
		return err
	}
	if err := validateApprovalProfile(closure, request); err != nil {
		return err
	}
	if !canonicalEqual(expected, request) {
		return fmt.Errorf("request is not the exact deterministic proposal projection")
	}
	return validateGrantRequestRelations(grant, request)
}

func metadataFromRequest(value *Request) RequestMetadata {
	return RequestMetadata{RequestedAtUnixMS: value.RequestedAtUnixMS,
		ExpiresAtUnixMS: value.ExpiresAtUnixMS, RequestedTTLMS: value.RequestedTTLMS,
		IdempotencyKey: value.IdempotencyKey}
}

func validateGrantRequestRelations(grant map[string]any, request *Request) error {
	bindings := objectField(grant, "bindings")
	if stringField(bindings, "grant_request_sha256") != request.RequestSHA256 {
		return fmt.Errorf("CapabilityGrant does not bind the exact request digest")
	}
	validity := objectField(grant, "validity")
	issued := intField(validity, "issued_at_unix_ms")
	ends := intField(validity, "expires_at_unix_ms")
	if issued < request.RequestedAtUnixMS || issued >= request.ExpiresAtUnixMS {
		return fmt.Errorf("Grant issuance time is outside request validity")
	}
	if ends-issued > request.RequestedTTLMS {
		return fmt.Errorf("Grant validity exceeds requested_ttl_ms")
	}
	return nil
}

func validateApprovalProfile(closure *ats.ProjectionClosure, request *Request) error {
	expectedArtifact := []any{map[string]any{"artifact_kind": proposalArtifactKind,
		"artifact_ref":    closure.Transaction.DecisionTransactionID,
		"artifact_sha256": closure.Transaction.DecisionTransactionSHA256}}
	for index, raw := range closure.ApprovalRecords {
		record, err := decodeApproval(raw)
		if err != nil {
			return err
		}
		if stringField(record, "decision") != "approve" || !canonicalEqual(record["subject"], request.Subject) {
			return fmt.Errorf("ApprovalRecord[%d] must approve the request subject", index)
		}
		bindings := objectField(record, "bindings")
		if !canonicalEqual(bindings["artifacts"], expectedArtifact) || !approvalBindingsMatch(bindings, request.Bindings) {
			return fmt.Errorf("ApprovalRecord[%d] bindings differ from the proposal-bound request", index)
		}
		if !approvalScopeMatches(objectField(record, "scope"), request) {
			return fmt.Errorf("ApprovalRecord[%d] scope differs from the proposal-bound request", index)
		}
	}
	return nil
}

func approvalBindingsMatch(bindings map[string]any, expected RequestBindings) bool {
	projected, err := typedFrom[RequestBindings](projectRequestBindings(bindings), maxRequestBytes)
	return err == nil && projected == expected
}

func approvalScopeMatches(scope map[string]any, request *Request) bool {
	task := request.TaskBinding
	expected := map[string]any{"change_id": task.ChangeID, "effect_id": request.Scope.EffectID,
		"environment_class": task.EnvironmentClass, "environment_id": task.EnvironmentID,
		"gate_id": nil, "project_id": task.ProjectID, "scope_type": "effect"}
	for key, value := range expected {
		if !canonicalEqual(scope[key], value) {
			return false
		}
	}
	return true
}

// GrantEnvelopeDigest hashes the complete canonical Grant, including its proof bytes.
func GrantEnvelopeDigest(raw json.RawMessage) (string, error) {
	grant, err := decodeGrant(raw)
	if err != nil {
		return "", err
	}
	canonical, err := grantcontract.CanonicalGrantJSON(grant)
	if err != nil {
		return "", err
	}
	return domainDigest(grantEnvelopeDomain, canonical), nil
}

// ApprovalEnvelopeDigests hashes the complete ordered ApprovalRecord envelopes.
func ApprovalEnvelopeDigests(values []json.RawMessage) ([]string, error) {
	if values == nil || len(values) > maxApprovals {
		return nil, fmt.Errorf("approval_records must contain 0..%d items", maxApprovals)
	}
	result := make([]string, len(values))
	for index, raw := range values {
		record, err := decodeApproval(raw)
		if err != nil {
			return nil, err
		}
		canonical, err := approvalcontract.CanonicalRecordJSON(record)
		if err != nil {
			return nil, err
		}
		result[index] = domainDigest(approvalEnvelopeDomain, canonical)
	}
	return result, nil
}

func validatedATSClosure(value *ats.ProjectionClosure) (*ats.ProjectionClosure, error) {
	if value == nil {
		return nil, fmt.Errorf("ATS projection closure is nil")
	}
	raw, err := ats.CanonicalJSON(value)
	if err != nil {
		return nil, fmt.Errorf("ATS projection closure is invalid: %w", err)
	}
	closure, err := ats.DecodeProjectionClosure(raw)
	if err != nil {
		return nil, fmt.Errorf("ATS projection closure is invalid: %w", err)
	}
	return closure, nil
}

func decodeGrant(raw json.RawMessage) (map[string]any, error) {
	grant, err := grantcontract.DecodeCanonicalGrant(raw)
	if err != nil {
		return nil, fmt.Errorf("CapabilityGrant is invalid: %w", err)
	}
	return grant, nil
}

func decodeApproval(raw json.RawMessage) (map[string]any, error) {
	record, err := approvalcontract.DecodeCanonicalRecord(raw)
	if err != nil {
		return nil, fmt.Errorf("ApprovalRecord is invalid: %w", err)
	}
	return record, nil
}

func objectField(value map[string]any, field string) map[string]any {
	return value[field].(map[string]any)
}

func stringField(value map[string]any, field string) string {
	return value[field].(string)
}

func intField(value map[string]any, field string) int64 {
	return value[field].(int64)
}
