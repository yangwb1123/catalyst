package devicehearterror

// ErrorCode is a stable, authority-neutral rejection reason for this model.
type ErrorCode string

const (
	ErrDeviceMismatch                  ErrorCode = "device_mismatch"
	ErrDeviceRevoked                   ErrorCode = "device_revoked"
	ErrUnknownApproval                 ErrorCode = "unknown_approval_state"
	ErrInvalidDeviceID                 ErrorCode = "invalid_device_id"
	ErrInvalidInstanceID               ErrorCode = "invalid_instance_id"
	ErrGenerationMustStartAtOne        ErrorCode = "generation_must_start_at_one"
	ErrOldGeneration                   ErrorCode = "old_generation"
	ErrGenerationSkipped               ErrorCode = "generation_skipped"
	ErrInstanceChangedWithinGeneration ErrorCode = "instance_changed_within_generation"
	ErrSequenceMustStartAtOne          ErrorCode = "sequence_must_start_at_one"
	ErrSequenceNotIncreasing           ErrorCode = "sequence_not_increasing"
	ErrServerTimeWentBackwards         ErrorCode = "server_time_went_backwards"
	ErrInvalidLeaseDuration            ErrorCode = "invalid_lease_duration"
	ErrLeaseExpiryOverflow             ErrorCode = "lease_expiry_overflow"
)

func (e ErrorCode) Error() string { return string(e) }

// ErrUnknownApprovalState is the descriptive alias used by callers that
// prefer the full state-oriented name. Both names carry the same stable wire
// value so a transition cannot accidentally grow two rejection contracts.
const ErrUnknownApprovalState ErrorCode = ErrUnknownApproval

// PersistenceError is a stable, authority-neutral transaction result.
type PersistenceError ErrorCode

const (
	ErrRevisionConflict      PersistenceError = "revision_conflict"
	ErrInvalidPersistedState PersistenceError = "invalid_persisted_state"
	ErrRevisionOverflow      PersistenceError = "revision_overflow"
)

func (e PersistenceError) Error() string { return string(e) }

// CapabilityError is a stable, authority-neutral validation result for a
// Runner capability snapshot.
type CapabilityError string

const (
	ErrInvalidCapabilityValue  CapabilityError = "invalid_capability_value"
	ErrCapabilityLimitExceeded CapabilityError = "capability_limit_exceeded"
	ErrDuplicateGPUIdentifier  CapabilityError = "duplicate_gpu_identifier"
	ErrDuplicateRuntime        CapabilityError = "duplicate_runtime"
)

func (e CapabilityError) Error() string { return string(e) }
