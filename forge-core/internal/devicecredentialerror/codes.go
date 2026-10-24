package devicecredentialerror

// ErrorCode is a stable pure-model rejection reason.
type ErrorCode string

const (
	ErrCurrentRequired       ErrorCode = "current_required"
	ErrCurrentUnexpected     ErrorCode = "current_unexpected"
	ErrInvalidCredential     ErrorCode = "invalid_credential"
	ErrInvalidOwner          ErrorCode = "invalid_owner"
	ErrInvalidDeviceID       ErrorCode = "invalid_device_id"
	ErrInvalidKey            ErrorCode = "invalid_key"
	ErrInvalidCredentialID   ErrorCode = "invalid_credential_id"
	ErrInvalidApproval       ErrorCode = "invalid_approval_state"
	ErrApprovalRevoked       ErrorCode = "approval_revoked"
	ErrUnknownCredential     ErrorCode = "unknown_credential_state"
	ErrUnknownAction         ErrorCode = "unknown_action"
	ErrOwnerMismatch         ErrorCode = "owner_mismatch"
	ErrDeviceMismatch        ErrorCode = "device_mismatch"
	ErrCredentialMismatch    ErrorCode = "credential_mismatch"
	ErrKeyGenerationMismatch ErrorCode = "key_generation_mismatch"
	ErrCredentialTerminal    ErrorCode = "credential_terminal"
	ErrInvalidWindow         ErrorCode = "invalid_credential_window"
	ErrCredentialNotYetLive  ErrorCode = "credential_not_yet_live"
	ErrCredentialExpired     ErrorCode = "credential_expired"
	ErrLifetimeTooShort      ErrorCode = "credential_lifetime_too_short"
	ErrLifetimeTooLong       ErrorCode = "credential_lifetime_too_long"
	ErrGenerationOverflow    ErrorCode = "key_generation_overflow"
	ErrInvalidRotation       ErrorCode = "invalid_rotation_material"
	ErrRotationUnchanged     ErrorCode = "rotation_unchanged"
)

func (e ErrorCode) Error() string { return string(e) }
