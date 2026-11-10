package session

import (
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
)

// ValidateSessionDeviceObservationInventory validates the standalone
// inventory value used by the future owner-scoped read candidate. The value
// remains an unverified declaration: validation checks shape, bounds, owner
// equality, and deterministic ordering only. It does not authenticate a
// device, read a registry, or grant execution authority.
func ValidateSessionDeviceObservationInventory(value SessionDeviceObservationInventory) error {
	if value.EvaluatedAtMS <= 0 || value.EvaluatedAtMS > maxSafeIntegerMS {
		return placementerror.ErrInvalidRequest
	}
	return validateSessionDeviceObservationInventory(value, value.Owner, value.EvaluatedAtMS)
}
