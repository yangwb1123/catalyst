package registry

import (
	"fmt"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
)

// PersistedEnrollmentHeartbeatLifecycleRegistryState is the complete,
// owner-scoped value image used by the future registry transaction. Each
// member's Revision is its per-device compare-and-swap revision; there is no
// global registry revision that could let one device update clobber another.
// The value has no storage handle, clock, credential, listener, or execution
// authority.
type PersistedEnrollmentHeartbeatLifecycleRegistryState struct {
	Owner  deviceidentity.Owner                                            `json:"owner"`
	States []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState `json:"states"`
}

// CanonicalizePersistedEnrollmentHeartbeatLifecycleRegistry checks and copies
// a complete owner-scoped registry value image without reading storage or
// acquiring any authority. The returned members are canonical nested values
// in deterministic device/Runner order, so a transport cannot accidentally
// echo an injected unsorted or aliased slice.
func CanonicalizePersistedEnrollmentHeartbeatLifecycleRegistry(
	value PersistedEnrollmentHeartbeatLifecycleRegistryState,
) (PersistedEnrollmentHeartbeatLifecycleRegistryState, error) {
	if !validLifecycleOwner(value.Owner) {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, ErrLifecycleRegistryOwnerMismatch
	}
	states, err := cloneAndValidateLifecycleRegistry(&value, value.Owner)
	if err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, err
	}
	sortLifecycleRegistryStates(states)
	return PersistedEnrollmentHeartbeatLifecycleRegistryState{
		Owner:  value.Owner,
		States: states,
	}, nil
}

// ValidatePersistedEnrollmentHeartbeatLifecycleRegistry checks a complete
// owner-scoped registry value image without reading storage or acquiring any
// authority. It is the shared boundary for adapters that project the
// already-restored lifecycle image into another read-only transport.
func ValidatePersistedEnrollmentHeartbeatLifecycleRegistry(
	value PersistedEnrollmentHeartbeatLifecycleRegistryState,
) error {
	_, err := CanonicalizePersistedEnrollmentHeartbeatLifecycleRegistry(value)
	return err
}

// LifecycleRegistryPersistenceError identifies a rejected aggregate image or
// per-device CAS. It is deliberately distinct from filesystem errors: this
// function only computes a replacement and performs no write.
type LifecycleRegistryPersistenceError string

const (
	ErrLifecycleRegistryOwnerMismatch    LifecycleRegistryPersistenceError = "lifecycle_registry_owner_mismatch"
	ErrLifecycleRegistryRevisionConflict LifecycleRegistryPersistenceError = "lifecycle_registry_revision_conflict"
	ErrLifecycleRegistryInvalidState     LifecycleRegistryPersistenceError = "lifecycle_registry_invalid_state"
	ErrLifecycleRegistryDuplicateDevice  LifecycleRegistryPersistenceError = "lifecycle_registry_duplicate_device"
	ErrLifecycleRegistryDuplicateRunner  LifecycleRegistryPersistenceError = "lifecycle_registry_duplicate_runner"
	ErrLifecycleRegistryCapacityExceeded LifecycleRegistryPersistenceError = "lifecycle_registry_capacity_exceeded"
)

func (e LifecycleRegistryPersistenceError) Error() string { return string(e) }

// CommitPersistedEnrollmentHeartbeatLifecycleRegistry applies one complete
// enrollment/heartbeat/inventory replacement to an owner-scoped registry
// image. expectedDeviceRevision is compared only with the input device's
// current lifecycle image: zero creates a new device, while a nonzero value
// must equal that image's outer Revision. Every existing member is validated
// before the replacement is exposed, and a duplicate Runner identity across
// devices rejects the complete operation.
//
// The returned registry and lifecycle result are value images only. The
// function does not acquire a lock, read a clock, authenticate a proof, write
// a file/database, accept a heartbeat, publish inventory, or grant execution
// authority. A future durable adapter must persist the returned complete image
// under its own transaction and recheck the same owner/CAS boundary.
func CommitPersistedEnrollmentHeartbeatLifecycleRegistry(
	current *PersistedEnrollmentHeartbeatLifecycleRegistryState,
	owner deviceidentity.Owner,
	expectedDeviceRevision uint64,
	input inventorylifecycle.EnrollmentHeartbeatLifecycleInput,
) (PersistedEnrollmentHeartbeatLifecycleRegistryState, inventorylifecycle.EnrollmentHeartbeatLifecycleResult, error) {
	if err := validateLifecycleRegistryCommitScope(owner, input); err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, inventorylifecycle.EnrollmentHeartbeatLifecycleResult{}, err
	}

	states, err := cloneAndValidateLifecycleRegistry(current, owner)
	if err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, inventorylifecycle.EnrollmentHeartbeatLifecycleResult{}, err
	}

	index, err := locateLifecycleRegistryCommitDevice(states, input.Device.DeviceID, expectedDeviceRevision)
	if err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, inventorylifecycle.EnrollmentHeartbeatLifecycleResult{}, err
	}
	var existing *inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState
	if index >= 0 {
		existing = &states[index]
	}

	next, result, err := inventorylifecycle.CommitPersistedEnrollmentHeartbeatLifecycle(existing, expectedDeviceRevision, input)
	if err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, inventorylifecycle.EnrollmentHeartbeatLifecycleResult{}, err
	}

	states, err = storeLifecycleRegistryCommit(states, index, next, owner)
	if err != nil {
		return PersistedEnrollmentHeartbeatLifecycleRegistryState{}, inventorylifecycle.EnrollmentHeartbeatLifecycleResult{}, err
	}

	return PersistedEnrollmentHeartbeatLifecycleRegistryState{
		Owner:  owner,
		States: states,
	}, result, nil
}

// validateLifecycleRegistryCommitScope checks the fixed owner/device tuple
// before any registry member is touched.
func validateLifecycleRegistryCommitScope(owner deviceidentity.Owner, input inventorylifecycle.EnrollmentHeartbeatLifecycleInput) error {
	if !validLifecycleOwner(owner) || input.Owner != owner || !validLifecycleDevice(input.Device, owner) {
		return ErrLifecycleRegistryOwnerMismatch
	}
	return nil
}

// locateLifecycleRegistryCommitDevice finds the input device's current member
// and enforces its per-device CAS revision. A missing member must expect the
// revision-zero create shape.
func locateLifecycleRegistryCommitDevice(
	states []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
	deviceID string,
	expectedDeviceRevision uint64,
) (int, error) {
	for index, state := range states {
		if state.Device.DeviceID == deviceID {
			if state.Revision != expectedDeviceRevision {
				return 0, ErrLifecycleRegistryRevisionConflict
			}
			return index, nil
		}
	}
	if expectedDeviceRevision != 0 {
		return 0, ErrLifecycleRegistryRevisionConflict
	}
	return -1, nil
}

// storeLifecycleRegistryCommit replaces or appends the committed member,
// revalidates the complete aggregate, and restores canonical ordering.
func storeLifecycleRegistryCommit(
	states []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
	index int,
	next inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
	owner deviceidentity.Owner,
) ([]inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState, error) {
	if index >= 0 {
		states[index] = next
	} else {
		if len(states) >= maxPersistedLifecycleRegistryStates {
			return nil, ErrLifecycleRegistryCapacityExceeded
		}
		states = append(states, next)
	}
	if err := validateLifecycleRegistryMembers(states, owner); err != nil {
		return nil, err
	}
	sortLifecycleRegistryStates(states)
	return states, nil
}

func cloneAndValidateLifecycleRegistry(
	current *PersistedEnrollmentHeartbeatLifecycleRegistryState,
	owner deviceidentity.Owner,
) ([]inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState, error) {
	if current == nil {
		return nil, nil
	}
	if current.Owner != owner {
		return nil, ErrLifecycleRegistryOwnerMismatch
	}
	if len(current.States) > maxPersistedLifecycleRegistryStates {
		return nil, ErrLifecycleRegistryCapacityExceeded
	}
	states := make([]inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState, len(current.States))
	copy(states, current.States)
	if err := validateLifecycleRegistryMembers(states, owner); err != nil {
		return nil, err
	}
	return states, nil
}

func validateLifecycleRegistryMembers(
	states []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
	owner deviceidentity.Owner,
) error {
	if len(states) > maxPersistedLifecycleRegistryStates {
		return ErrLifecycleRegistryCapacityExceeded
	}
	seenDevices := make(map[string]struct{}, len(states))
	seenRunners := make(map[string]struct{}, len(states))
	for index := range states {
		state := states[index]
		if state.Owner != owner {
			return ErrLifecycleRegistryOwnerMismatch
		}
		canonical, err := inventorylifecycle.RestorePersistedEnrollmentHeartbeatLifecycle(
			state.Revision,
			state.Owner,
			state.Device,
			state.Heartbeat,
			state.Inventory,
		)
		if err != nil {
			return fmt.Errorf("%w: state %d: %v", ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateApprovalCandidate(state.ApprovalCandidate, state.Owner, state.Device); err != nil {
			return fmt.Errorf("%w: state %d: approval candidate: %v", ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateCredentialCandidate(state.CredentialCandidate, state.Owner, state.Device); err != nil {
			return fmt.Errorf("%w: state %d: credential candidate: %v", ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateChallengeCandidate(state.ChallengeCandidate); err != nil {
			return fmt.Errorf("%w: state %d: challenge candidate: %v", ErrLifecycleRegistryInvalidState, index, err)
		}
		canonical.ApprovalCandidate = cloneApprovalCandidate(state.ApprovalCandidate)
		canonical.CredentialCandidate = cloneCredentialCandidate(state.CredentialCandidate)
		canonical.ChallengeCandidate = cloneChallengeCandidate(state.ChallengeCandidate)
		states[index] = canonical
		deviceID := canonical.Device.DeviceID
		if _, exists := seenDevices[deviceID]; exists {
			return fmt.Errorf("%w: %s", ErrLifecycleRegistryDuplicateDevice, deviceID)
		}
		seenDevices[deviceID] = struct{}{}
		runnerID := canonical.Heartbeat.Instance.InstanceID
		if _, exists := seenRunners[runnerID]; exists {
			return fmt.Errorf("%w: %s", ErrLifecycleRegistryDuplicateRunner, runnerID)
		}
		seenRunners[runnerID] = struct{}{}
	}
	return nil
}
