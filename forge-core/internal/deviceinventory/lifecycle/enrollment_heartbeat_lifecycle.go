package lifecycle

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	"forgeos/forge-core/internal/deviceidentity"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
)

// EnrollmentHeartbeatLifecycleSchemaVersion identifies the joined, value-only
// identity -> heartbeat -> inventory transition. It is deliberately separate
// from the live enrollment and heartbeat API contracts.
const EnrollmentHeartbeatLifecycleSchemaVersion = "forge.device-enrollment-heartbeat-lifecycle/v1"

// EnrollmentHeartbeatLifecycleEvaluationMode documents that this adapter only
// computes a replacement plan from caller-supplied values. It does not verify
// a signature, consume a challenge, read a clock, write storage, or publish
// authoritative inventory.
const EnrollmentHeartbeatLifecycleEvaluationMode = "pure_joined_value_transition"

// LifecycleAuthority is intentionally all false. A successful identity proof
// is still only an input to this offline transition and does not grant any
// production authority.
type LifecycleAuthority struct {
	IdentityVerified    bool `json:"identity_verified"`
	ChallengeConsumed   bool `json:"challenge_consumed"`
	HeartbeatPersisted  bool `json:"heartbeat_persisted"`
	InventoryAuthority  bool `json:"inventory_authoritative"`
	ReservationCreated  bool `json:"reservation_created"`
	ExecutionAuthorized bool `json:"execution_authorized"`
	DispatchPerformed   bool `json:"dispatch_performed"`
}

// EnrollmentHeartbeatLifecycleInput is a complete caller-supplied transition
// image. Current state is optional at revision zero; all timestamps and CAS
// revisions are explicit so the function remains deterministic.
type EnrollmentHeartbeatLifecycleInput struct {
	Owner                     deviceidentity.Owner
	Device                    deviceidentity.DeviceBinding
	Challenge                 deviceidentity.Challenge
	Proof                     deviceidentity.Proof
	Heartbeat                 deviceheartbeat.Heartbeat
	CurrentHeartbeat          *deviceheartbeat.PersistedInstance
	ExpectedHeartbeatRevision uint64
	CurrentInventory          *inventorypersistence.PersistedInventoryState
	ExpectedInventoryRevision uint64
	CordonState               string
	ReservationState          string
	ServerObservedAtMS        uint64
	LeaseTTLMS                uint64
	IdentityNowMS             uint64
	EvaluatedAtMS             uint64
	StaleAfterMS              uint64
}

// EnrollmentHeartbeatLifecycleResult is a metadata-only replacement plan.
// The returned heartbeat and inventory values are not persisted by this
// package; callers must not treat them as authoritative state.
type EnrollmentHeartbeatLifecycleResult struct {
	IdentityBound    bool
	ApprovalRequired bool
	IdentityReason   string
	Heartbeat        deviceheartbeat.PersistedInstance
	Inventory        inventorypersistence.PersistedInventoryState
	Projection       inventorypersistence.PersistedInventoryProjection
	PreviewOnly      bool
	Authority        LifecycleAuthority
}

// LifecycleError is a stable joined-transition rejection reason.
type LifecycleError string

const (
	ErrApprovalRequired LifecycleError = "approval_required"
	ErrOwnerMismatch    LifecycleError = "owner_mismatch"
)

func (e LifecycleError) Error() string { return string(e) }

// ObserveEnrollmentHeartbeatLifecycle joins the existing pure identity,
// heartbeat CAS, inventory CAS, and fixed-time projection contracts. It
// computes no side effects and returns an error before exposing any partial
// replacement when one boundary rejects the image.
func ObserveEnrollmentHeartbeatLifecycle(
	input EnrollmentHeartbeatLifecycleInput,
) (EnrollmentHeartbeatLifecycleResult, error) {
	decision, err := evaluateLifecycleIdentity(input)
	if err != nil {
		return EnrollmentHeartbeatLifecycleResult{}, err
	}
	nextHeartbeat, err := commitLifecycleHeartbeat(input)
	if err != nil {
		return EnrollmentHeartbeatLifecycleResult{}, err
	}
	nextInventory, err := commitLifecycleInventory(input, nextHeartbeat)
	if err != nil {
		return EnrollmentHeartbeatLifecycleResult{}, err
	}
	projection, err := inventorypersistence.ProjectPersistedInventory(
		nextInventory,
		lifecycleSnapshotOwner(input.Owner),
		input.EvaluatedAtMS,
		input.StaleAfterMS,
	)
	if err != nil {
		return EnrollmentHeartbeatLifecycleResult{}, err
	}

	return EnrollmentHeartbeatLifecycleResult{
		IdentityBound:    decision.IdentityBound,
		ApprovalRequired: decision.ApprovalRequired,
		IdentityReason:   decision.Reason,
		Heartbeat:        nextHeartbeat,
		Inventory:        nextInventory,
		Projection:       projection,
		PreviewOnly:      true,
		Authority:        LifecycleAuthority{},
	}, nil
}

// evaluateLifecycleIdentity applies the existing pure identity transition and
// its approval/owner gates before any replacement value is computed.
func evaluateLifecycleIdentity(input EnrollmentHeartbeatLifecycleInput) (deviceidentity.Decision, error) {
	decision, err := deviceidentity.Evaluate(
		input.Owner,
		input.Device,
		input.Challenge,
		input.Proof,
		input.IdentityNowMS,
	)
	if err != nil {
		return deviceidentity.Decision{}, err
	}
	if decision.ApprovalRequired {
		return deviceidentity.Decision{}, ErrApprovalRequired
	}
	if input.Owner != input.Device.Owner {
		return deviceidentity.Decision{}, ErrOwnerMismatch
	}
	return decision, nil
}

// commitLifecycleHeartbeat applies the existing heartbeat CAS to the
// caller-supplied current instance.
func commitLifecycleHeartbeat(input EnrollmentHeartbeatLifecycleInput) (deviceheartbeat.PersistedInstance, error) {
	return deviceheartbeat.Commit(
		deviceheartbeat.Device{
			DeviceID:      input.Device.DeviceID,
			TenantID:      input.Owner.TenantID,
			ApprovalState: input.Device.ApprovalState,
		},
		input.CurrentHeartbeat,
		input.ExpectedHeartbeatRevision,
		input.Heartbeat,
		input.ServerObservedAtMS,
		input.LeaseTTLMS,
	)
}

// commitLifecycleInventory joins the committed heartbeat instance to the
// inventory CAS. The resulting value is still caller-owned, never persisted.
func commitLifecycleInventory(
	input EnrollmentHeartbeatLifecycleInput,
	nextHeartbeat deviceheartbeat.PersistedInstance,
) (inventorypersistence.PersistedInventoryState, error) {
	instance := nextHeartbeat.Instance
	return inventorypersistence.CommitPersistedInventory(
		input.CurrentInventory,
		input.ExpectedInventoryRevision,
		inventorypersistence.DeviceRecord{
			DeviceID:         input.Device.DeviceID,
			Owner:            lifecycleSnapshotOwner(input.Owner),
			ApprovalState:    input.Device.ApprovalState,
			CordonState:      input.CordonState,
			ReservationState: input.ReservationState,
		},
		inventorypersistence.RunnerInstanceRecord{
			DeviceID:                   instance.DeviceID,
			InstanceID:                 instance.InstanceID,
			Generation:                 instance.Generation,
			HeartbeatSequence:          instance.HeartbeatSequence,
			ServerObservedAtMS:         instance.ServerObservedAtMS,
			CapabilityLeaseExpiresAtMS: instance.CapabilityLeaseExpiresAtMS,
			Liveness:                   "online",
			Capabilities:               instance.Capabilities,
		},
	)
}
