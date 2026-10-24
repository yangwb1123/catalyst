// Package executionattempt contains authority-neutral Attempt declarations.
//
// Request validation only checks supplied values and their declared relations;
// it does not resolve references, persist an Attempt, reserve a device, or
// authorize execution.
package executionattempt

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	core "forgeos/forge-core/internal/platformcorecontract"
	"forgeos/forge-core/internal/platformcorecontract/receipt"
)

const (
	maxApprovalRefs               = 16
	maxRequestedEffects           = 32
	maxRequestedEffectBytes       = 64
	maxControlAggregateVersion    = int64(1_000_000_000)
	maxAttemptDurationMS          = int64(31_536_000_000)
	maxAttemptTimeoutMS           = maxAttemptDurationMS
	maxAttemptCostUSDMicros       = int64(1_000_000_000_000_000)
	maxAttemptModelCalls          = int64(1_000_000_000)
	maxAttemptToolCalls           = maxAttemptModelCalls
	maxAttemptInputTokens         = maxAttemptCostUSDMicros
	maxAttemptOutputTokens        = maxAttemptCostUSDMicros
	maxAttemptOutputBytes         = maxAttemptCostUSDMicros
	maxAttemptNetworkBytes        = maxAttemptCostUSDMicros
	workspaceCapabilityRecordType = "forge.runtime.workspace_capability"
	capabilityGrantRecordType     = "forge.control.capability_grant"
	approvalRecordType            = "forge.control.approval_record"
)

type ErrorCode string

const (
	invalidValue      ErrorCode = "invalid_value"
	referenceMismatch ErrorCode = "reference_mismatch"
)

type Error struct {
	code    ErrorCode
	message string
}

func (e *Error) Error() string       { return string(e.code) + ": " + e.message }
func (e *Error) Code() ErrorCode     { return e.code }
func invalid(message string) error   { return &Error{code: invalidValue, message: message} }
func reference(message string) error { return &Error{code: referenceMismatch, message: message} }

func classify(err error) error {
	if err == nil {
		return nil
	}
	code, ok := core.RejectionCodeOf(err)
	if ok && (code == "pc_reference_mismatch" || code == "pc_relation_mismatch") {
		return reference(err.Error())
	}
	return invalid(err.Error())
}

type attemptBudget struct {
	MaxDurationMS    int64 `json:"max_duration_ms"`
	MaxCostUSDMicros int64 `json:"max_cost_usd_micros"`
	MaxModelCalls    int64 `json:"max_model_calls"`
	MaxToolCalls     int64 `json:"max_tool_calls"`
	MaxInputTokens   int64 `json:"max_input_tokens"`
	MaxOutputTokens  int64 `json:"max_output_tokens"`
	MaxOutputBytes   int64 `json:"max_output_bytes"`
	MaxNetworkBytes  int64 `json:"max_network_bytes"`
}

type controlVersionBinding struct {
	ObjectiveVersion int64 `json:"objective_version"`
	ChangeVersion    int64 `json:"change_version"`
	WorkGraphVersion int64 `json:"work_graph_version"`
	WorkItemVersion  int64 `json:"work_item_version"`
}

type attemptRequestInput struct {
	ScopeRef               core.ScopeRef              `json:"scope_ref"`
	AttemptRef             core.EntityRef             `json:"attempt_ref"`
	workItemRef            core.EntityRef             `json:"work_item_ref"`
	ProjectRef             core.EntityRef             `json:"project_ref"`
	ProjectSnapshotRef     core.EntityRef             `json:"project_snapshot_ref"`
	ControlVersions        controlVersionBinding      `json:"control_versions"`
	Executor               receipt.ExecutorDescriptor `json:"executor"`
	ContextArtifactRef     *core.ArtifactRef          `json:"context_artifact_ref"`
	WorkspaceCapabilityRef *core.RecordRef            `json:"workspace_capability_ref"`
	GrantRef               *core.RecordRef            `json:"grant_ref"`
	ApprovalRefs           []core.RecordRef           `json:"approval_refs"`
	RequestedEffects       []string                   `json:"requested_effects"`
	Budget                 attemptBudget              `json:"budget"`
	TimeoutMS              int64                      `json:"timeout_ms"`
	IdempotencyKey         string                     `json:"idempotency_key"`
}

// attemptRequest is a validated, defensive copy of one caller declaration.
// Its fields remain private so callers cannot mutate the value after
// construction or mistake it for durable Attempt state.
type attemptRequest struct{ input attemptRequestInput }

func NewRequest(value attemptRequestInput) (attemptRequest, error) {
	if err := validate(value); err != nil {
		return attemptRequest{}, err
	}
	value = cloneInput(value)
	sort.Slice(value.ApprovalRefs, func(i, j int) bool {
		left, right := value.ApprovalRefs[i], value.ApprovalRefs[j]
		if left.RecordID != right.RecordID {
			return left.RecordID < right.RecordID
		}
		if left.RecordSHA256 != right.RecordSHA256 {
			return left.RecordSHA256 < right.RecordSHA256
		}
		return left.RecordType < right.RecordType
	})
	value.RequestedEffects = append([]string(nil), value.RequestedEffects...)
	sort.Strings(value.RequestedEffects)
	return attemptRequest{input: value}, nil
}

func (value attemptRequest) initialState() string { return "requested" }

func (value attemptRequest) ScopeRef() core.ScopeRef { return cloneScope(value.input.ScopeRef) }

func (value attemptRequest) AttemptRef() core.EntityRef { return value.input.AttemptRef }

func (value attemptRequest) workItemRef() core.EntityRef { return value.input.workItemRef }

func (value attemptRequest) ProjectRef() core.EntityRef { return value.input.ProjectRef }

func (value attemptRequest) ProjectSnapshotRef() core.EntityRef {
	return value.input.ProjectSnapshotRef
}

func (value attemptRequest) ControlVersions() controlVersionBinding {
	return value.input.ControlVersions
}

func (value attemptRequest) Executor() receipt.ExecutorDescriptor { return value.input.Executor }

func (value attemptRequest) ContextArtifactRef() *core.ArtifactRef {
	if value.input.ContextArtifactRef == nil {
		return nil
	}
	copy := *value.input.ContextArtifactRef
	return &copy
}

func (value attemptRequest) WorkspaceCapabilityRef() *core.RecordRef {
	return cloneRecord(value.input.WorkspaceCapabilityRef)
}

func (value attemptRequest) GrantRef() *core.RecordRef { return cloneRecord(value.input.GrantRef) }

func (value attemptRequest) ApprovalRefs() []core.RecordRef {
	return append([]core.RecordRef(nil), value.input.ApprovalRefs...)
}

func (value attemptRequest) RequestedEffects() []string {
	return append([]string(nil), value.input.RequestedEffects...)
}

func (value attemptRequest) Budget() attemptBudget { return value.input.Budget }

func (value attemptRequest) TimeoutMS() int64 { return value.input.TimeoutMS }

func (value attemptRequest) IdempotencyKey() string { return value.input.IdempotencyKey }

func cloneInput(value attemptRequestInput) attemptRequestInput {
	value.ScopeRef = cloneScope(value.ScopeRef)
	if value.ContextArtifactRef != nil {
		copy := *value.ContextArtifactRef
		value.ContextArtifactRef = &copy
	}
	value.WorkspaceCapabilityRef = cloneRecord(value.WorkspaceCapabilityRef)
	value.GrantRef = cloneRecord(value.GrantRef)
	value.ApprovalRefs = append([]core.RecordRef(nil), value.ApprovalRefs...)
	value.RequestedEffects = append([]string(nil), value.RequestedEffects...)
	return value
}

func cloneScope(value core.ScopeRef) core.ScopeRef {
	value.ActionID = cloneString(value.ActionID)
	value.AttemptID = cloneString(value.AttemptID)
	value.ChangeID = cloneString(value.ChangeID)
	value.ObjectiveID = cloneString(value.ObjectiveID)
	value.ProjectID = cloneString(value.ProjectID)
	value.ProjectSnapshotID = cloneString(value.ProjectSnapshotID)
	value.SessionID = cloneString(value.SessionID)
	value.TurnID = cloneString(value.TurnID)
	value.WorkGraphID = cloneString(value.WorkGraphID)
	value.WorkItemID = cloneString(value.WorkItemID)
	return value
}

func cloneRecord(value *core.RecordRef) *core.RecordRef {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func cloneString(value *string) *string {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func validate(value attemptRequestInput) error {
	if err := validateScopeRelations(value); err != nil {
		return err
	}
	if err := validateContextBindings(value); err != nil {
		return err
	}
	if len(value.RequestedEffects) > maxRequestedEffects {
		return invalid("requested_effects exceed the bounded entry limit")
	}
	if len(value.RequestedEffects) > 0 && value.GrantRef == nil {
		return reference("requested_effects require a declared grant_ref")
	}
	if err := validateApprovalRefs(value.ApprovalRefs); err != nil {
		return err
	}
	if err := validateRequestedEffectEntries(value.RequestedEffects); err != nil {
		return err
	}
	if err := validateBudget(value.Budget, value.TimeoutMS); err != nil {
		return err
	}
	if len(value.IdempotencyKey) < 16 || len(value.IdempotencyKey) > 128 || !visibleASCII(value.IdempotencyKey) {
		return invalid("idempotency_key must contain 16..128 visible ASCII bytes")
	}
	return validateControlVersions(value.ControlVersions)
}

func validateScopeRelations(value attemptRequestInput) error {
	if err := classify(core.ValidateReference(value.ScopeRef)); err != nil {
		return err
	}
	scope := value.ScopeRef
	if scope.ProjectID == nil || scope.ProjectSnapshotID == nil || scope.ObjectiveID == nil ||
		scope.ChangeID == nil || scope.WorkGraphID == nil || scope.WorkItemID == nil || scope.AttemptID == nil ||
		scope.SessionID != nil || scope.TurnID != nil || scope.ActionID != nil {
		return reference("scope_ref must be an exact full Attempt scope")
	}
	if err := exactRef(value.AttemptRef, "attempt", scope.AttemptID, "attempt_ref"); err != nil {
		return err
	}
	if err := exactRef(value.workItemRef, "work_item", scope.WorkItemID, "work_item_ref"); err != nil {
		return err
	}
	if err := exactRef(value.ProjectRef, "project", scope.ProjectID, "project_ref"); err != nil {
		return err
	}
	return exactRef(value.ProjectSnapshotRef, "project_snapshot", scope.ProjectSnapshotID, "project_snapshot_ref")
}

func validateContextBindings(value attemptRequestInput) error {
	if err := classify(receipt.ValidateExecutorDescriptor(value.Executor)); err != nil {
		return err
	}
	if value.ContextArtifactRef != nil {
		if err := classify(core.ValidateArtifactRef(value.ContextArtifactRef)); err != nil {
			return err
		}
		if value.ContextArtifactRef.SourceSnapshotRef != value.ProjectSnapshotRef {
			return reference("context_artifact_ref must bind the exact project_snapshot_ref")
		}
		if value.ContextArtifactRef.ProducerAttemptID == value.AttemptRef.EntityID {
			return reference("context_artifact_ref cannot be produced by the requested Attempt")
		}
	}
	if err := optionalRecord(value.WorkspaceCapabilityRef, workspaceCapabilityRecordType, "workspace_capability_ref"); err != nil {
		return err
	}
	return optionalRecord(value.GrantRef, capabilityGrantRecordType, "grant_ref")
}

func validateApprovalRefs(values []core.RecordRef) error {
	seenIDs := make(map[string]struct{}, len(values))
	if len(values) > maxApprovalRefs {
		return invalid("approval_refs exceed the bounded entry limit")
	}
	for _, ref := range values {
		if err := optionalRecord(&ref, approvalRecordType, "approval_ref"); err != nil {
			return err
		}
		if _, exists := seenIDs[ref.RecordID]; exists {
			return invalid("approval_refs contain a duplicate record_id")
		}
		seenIDs[ref.RecordID] = struct{}{}
	}
	return nil
}

func validateRequestedEffectEntries(values []string) error {
	seenEffects := make(map[string]struct{}, len(values))
	for _, effect := range values {
		if !validEffect(effect) {
			return invalid("requested_effect is not a bounded lowercase token")
		}
		if _, exists := seenEffects[effect]; exists {
			return invalid("requested_effects must be unique")
		}
		seenEffects[effect] = struct{}{}
	}
	return nil
}

func validateControlVersions(value controlVersionBinding) error {
	for label, version := range map[string]int64{"objective_version": value.ObjectiveVersion, "change_version": value.ChangeVersion, "work_graph_version": value.WorkGraphVersion, "work_item_version": value.WorkItemVersion} {
		if version < 1 || version > maxControlAggregateVersion {
			return invalid(fmt.Sprintf("control_versions.%s is invalid", label))
		}
	}
	return nil
}

func exactRef(value core.EntityRef, typ string, expected *string, label string) error {
	if string(value.EntityType) != typ {
		return reference(label + " must exactly match its scope_ref identity")
	}
	if err := classify(core.ValidateReference(value)); err != nil {
		return err
	}
	if expected == nil || value.EntityID != *expected {
		return reference(label + " must exactly match its scope_ref identity")
	}
	return nil
}

func optionalRecord(value *core.RecordRef, expected, label string) error {
	if value == nil {
		return nil
	}
	if err := classify(core.ValidateReference(*value)); err != nil {
		return err
	}
	if value.RecordType != expected {
		return reference(label + ".record_type must equal " + expected)
	}
	return nil
}

func validEffect(value string) bool {
	if value == "" || len(value) > maxRequestedEffectBytes || !utf8.ValidString(value) {
		return false
	}
	for index, character := range []byte(value) {
		if (index == 0 && (character < 'a' || character > 'z')) ||
			(index == len(value)-1 && !((character >= 'a' && character <= 'z') || (character >= '0' && character <= '9'))) ||
			!((character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || strings.ContainsRune("._-", rune(character))) {
			return false
		}
	}
	return true
}

func visibleASCII(value string) bool {
	for _, character := range []byte(value) {
		if character < '!' || character > '~' {
			return false
		}
	}
	return true
}

func validateBudget(value attemptBudget, timeout int64) error {
	if value.MaxDurationMS < 1 || value.MaxDurationMS > maxAttemptDurationMS {
		return invalid("budget.max_duration_ms is outside its bounded range")
	}
	checks := map[string]struct{ number, maximum int64 }{
		"max_cost_usd_micros": {value.MaxCostUSDMicros, maxAttemptCostUSDMicros},
		"max_model_calls":     {value.MaxModelCalls, maxAttemptModelCalls},
		"max_tool_calls":      {value.MaxToolCalls, maxAttemptToolCalls},
		"max_input_tokens":    {value.MaxInputTokens, maxAttemptInputTokens},
		"max_output_tokens":   {value.MaxOutputTokens, maxAttemptOutputTokens},
		"max_output_bytes":    {value.MaxOutputBytes, maxAttemptOutputBytes},
		"max_network_bytes":   {value.MaxNetworkBytes, maxAttemptNetworkBytes},
	}
	for label, check := range checks {
		if check.number < 0 || check.number > check.maximum {
			return invalid("budget." + label + " is outside its bounded range")
		}
	}
	if timeout < 1 || timeout > maxAttemptTimeoutMS || timeout > value.MaxDurationMS {
		return invalid("timeout_ms must be positive and at most budget.max_duration_ms")
	}
	return nil
}
