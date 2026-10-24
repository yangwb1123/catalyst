// Package deviceheartbeat contains the effect-free Runner heartbeat reference
// model. It does not authenticate a device, persist a row, read a clock, or
// open a listener. Forge Core may use these rules only after a separately
// accepted enrollment decision.
package deviceheartbeat

import herror "forgeos/forge-core/internal/devicehearterror"

const (
	MinLeaseTTLMS uint64 = 1_000
	MaxLeaseTTLMS uint64 = 600_000
)

// Device is the already-bound identity and approval state supplied to the
// pure transition. The model never derives it from a caller-provided owner.
type Device struct {
	DeviceID      string
	TenantID      string
	ApprovalState string
}

// Heartbeat is a device-declared Runner incarnation and sequence.
type Heartbeat struct {
	DeviceID     string             `json:"device_id"`
	InstanceID   string             `json:"instance_id"`
	Generation   uint64             `json:"generation"`
	Sequence     uint64             `json:"sequence"`
	Capabilities CapabilitySnapshot `json:"capabilities"`
}

// Instance is the server-observed state produced by an accepted heartbeat.
type Instance struct {
	DeviceID                   string             `json:"device_id"`
	InstanceID                 string             `json:"instance_id"`
	Generation                 uint64             `json:"generation"`
	HeartbeatSequence          uint64             `json:"heartbeat_sequence"`
	ServerObservedAtMS         uint64             `json:"server_observed_at_ms"`
	CapabilityLeaseExpiresAtMS uint64             `json:"capability_lease_expires_at_ms"`
	Capabilities               CapabilitySnapshot `json:"capabilities"`
}

// Apply validates one heartbeat against an optional prior observation. The
// supplied serverObservedAtMS and leaseTTLMS are explicit inputs so this
// transition cannot acquire authority from a local clock or storage layer.
func Apply(device Device, current *Instance, heartbeat Heartbeat, serverObservedAtMS, leaseTTLMS uint64) (Instance, error) {
	if err := validateHeartbeatEnvelope(device, heartbeat, leaseTTLMS); err != nil {
		return Instance{}, err
	}
	capabilities, err := canonicalHeartbeatCapabilities(heartbeat, current)
	if err != nil {
		return Instance{}, err
	}
	if err := validateIncarnation(current, heartbeat, device, serverObservedAtMS); err != nil {
		return Instance{}, err
	}
	expiresAtMS := serverObservedAtMS + leaseTTLMS
	if expiresAtMS < serverObservedAtMS {
		return Instance{}, herror.ErrLeaseExpiryOverflow
	}
	return Instance{
		DeviceID:                   heartbeat.DeviceID,
		InstanceID:                 heartbeat.InstanceID,
		Generation:                 heartbeat.Generation,
		HeartbeatSequence:          heartbeat.Sequence,
		ServerObservedAtMS:         serverObservedAtMS,
		CapabilityLeaseExpiresAtMS: expiresAtMS,
		Capabilities:               capabilities,
	}, nil
}

// validateHeartbeatEnvelope checks device binding, approval state, identity
// shape, and lease duration in the order the rejection contract promises, so a
// malformed capability declaration never masks an earlier boundary failure.
func validateHeartbeatEnvelope(device Device, heartbeat Heartbeat, leaseTTLMS uint64) error {
	if heartbeat.DeviceID != device.DeviceID {
		return herror.ErrDeviceMismatch
	}
	if !validHeartbeatIdentifier(device.DeviceID) {
		return herror.ErrInvalidDeviceID
	}
	switch device.ApprovalState {
	case "approved", "pending":
	case "revoked":
		return herror.ErrDeviceRevoked
	default:
		return herror.ErrUnknownApproval
	}
	if !validHeartbeatIdentifier(heartbeat.InstanceID) {
		return herror.ErrInvalidInstanceID
	}
	if heartbeat.Generation == 0 {
		return herror.ErrGenerationMustStartAtOne
	}
	if heartbeat.Sequence == 0 {
		return herror.ErrSequenceMustStartAtOne
	}
	if leaseTTLMS < MinLeaseTTLMS || leaseTTLMS > MaxLeaseTTLMS {
		return herror.ErrInvalidLeaseDuration
	}
	return nil
}

// canonicalHeartbeatCapabilities canonicalizes the declared snapshot and, when a
// prior observation exists, requires that snapshot to already be canonical so a
// restore boundary cannot launder a non-canonical spelling into state.
func canonicalHeartbeatCapabilities(heartbeat Heartbeat, current *Instance) (CapabilitySnapshot, error) {
	capabilities, err := heartbeat.Capabilities.canonicalize()
	if err != nil {
		return CapabilitySnapshot{}, err
	}
	if current != nil {
		if err := current.Capabilities.Validate(); err != nil {
			return CapabilitySnapshot{}, herror.ErrInvalidCapabilityValue
		}
	}
	return capabilities, nil
}

func validHeartbeatIdentifier(value string) bool {
	_, err := normalizeIdentifier(value)
	return err == nil
}

func validateIncarnation(current *Instance, heartbeat Heartbeat, device Device, serverNowMS uint64) error {
	if current == nil {
		if heartbeat.Generation != 1 {
			return herror.ErrGenerationMustStartAtOne
		}
		if heartbeat.Sequence != 1 {
			return herror.ErrSequenceMustStartAtOne
		}
		return nil
	}
	if current.DeviceID != device.DeviceID {
		return herror.ErrDeviceMismatch
	}
	if serverNowMS < current.ServerObservedAtMS {
		return herror.ErrServerTimeWentBackwards
	}
	if heartbeat.Generation < current.Generation {
		return herror.ErrOldGeneration
	}
	if heartbeat.Generation == current.Generation {
		if heartbeat.InstanceID != current.InstanceID {
			return herror.ErrInstanceChangedWithinGeneration
		}
		if heartbeat.Sequence <= current.HeartbeatSequence {
			return herror.ErrSequenceNotIncreasing
		}
		return nil
	}
	if current.Generation == ^uint64(0) || heartbeat.Generation != current.Generation+1 {
		return herror.ErrGenerationSkipped
	}
	if heartbeat.Sequence != 1 {
		return herror.ErrSequenceMustStartAtOne
	}
	return nil
}
