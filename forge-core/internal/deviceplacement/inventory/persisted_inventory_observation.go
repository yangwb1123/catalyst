package inventory

import (
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	inventorystatus "forgeos/forge-core/internal/deviceinventory/status"
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"sort"
)

// PersistedInventoryObservationError identifies a value-level conversion
// failure. The conversion has no storage, clock, transport, or execution
// authority; callers must treat the returned inventory as an unverified
// observation even when conversion succeeds.
type PersistedInventoryObservationError string

const (
	ErrInvalidPersistedInventoryObservation     PersistedInventoryObservationError = "invalid_persisted_inventory_observation"
	ErrUnsupportedPersistedInventoryObservation PersistedInventoryObservationError = "unsupported_persisted_inventory_observation"
	ErrDuplicatePersistedInventoryDevice        PersistedInventoryObservationError = "duplicate_persisted_inventory_device"
	ErrDuplicatePersistedInventoryInstance      PersistedInventoryObservationError = "duplicate_persisted_inventory_instance"
)

func (e PersistedInventoryObservationError) Error() string { return string(e) }

// BuildPersistedInventoryObservation converts already restored inventory
// values into the owner-bound, display-only inventory envelope used by the
// private read candidate. It evaluates every value at the explicit supplied
// time and never reads a clock or writes storage.
//
// The current observation envelope cannot represent multiple GPUs or a
// reservation declaration without losing information. Such values are
// rejected until a lossless versioned envelope exists; silently dropping
// either declaration would make a later client decision unsafe.
func BuildPersistedInventoryObservation(
	values []inventorypersistence.PersistedInventoryState,
	evaluationOwner inventorysnapshot.SnapshotOwner,
	evaluatedAtMS uint64,
) (placementsession.SessionDeviceObservationInventory, error) {
	owner := placementowner.Owner{
		Issuer:   evaluationOwner.Issuer,
		Subject:  evaluationOwner.Subject,
		TenantID: evaluationOwner.TenantID,
	}
	if !(owner).Valid() || evaluatedAtMS == 0 || evaluatedAtMS > uint64(maxSafeIntegerMS) || len(values) > maxDevices {
		return placementsession.SessionDeviceObservationInventory{}, ErrInvalidPersistedInventoryObservation
	}

	devices := make([]placementsession.SessionPlacementCandidate, 0, len(values))
	seenDevices := make(map[string]struct{}, len(values))
	seenInstances := make(map[string]struct{}, len(values))
	for _, value := range values {
		canonical, err := canonicalPersistedInventoryObservationState(value, evaluationOwner, evaluatedAtMS)
		if err != nil {
			return placementsession.SessionDeviceObservationInventory{}, err
		}
		candidate := persistedInventoryObservationCandidate(canonical, owner)
		if _, exists := seenDevices[candidate.Device.DeviceID]; exists {
			return placementsession.SessionDeviceObservationInventory{}, ErrDuplicatePersistedInventoryDevice
		}
		if _, exists := seenInstances[candidate.InstanceID]; exists {
			return placementsession.SessionDeviceObservationInventory{}, ErrDuplicatePersistedInventoryInstance
		}
		seenDevices[candidate.Device.DeviceID] = struct{}{}
		seenInstances[candidate.InstanceID] = struct{}{}
		devices = append(devices, candidate)
	}
	sort.Slice(devices, func(left, right int) bool {
		return devices[left].Device.DeviceID < devices[right].Device.DeviceID
	})
	return newSessionDeviceObservationInventory(owner, evaluatedAtMS, devices), nil
}

func canonicalPersistedInventoryObservationState(
	value inventorypersistence.PersistedInventoryState,
	evaluationOwner inventorysnapshot.SnapshotOwner,
	evaluatedAtMS uint64,
) (inventorypersistence.PersistedInventoryState, error) {
	canonical, err := inventorypersistence.RestorePersistedInventory(value.Revision, value.Device, value.Runner)
	if err != nil {
		return inventorypersistence.PersistedInventoryState{}, err
	}
	if canonical.Device.Owner != evaluationOwner {
		return inventorypersistence.PersistedInventoryState{}, inventorypersistence.ErrInventoryOwnerMismatch
	}
	if canonical.Device.ReservationState != "none" || len(canonical.Runner.Capabilities.GPUs) != 0 {
		return inventorypersistence.PersistedInventoryState{}, ErrUnsupportedPersistedInventoryObservation
	}
	if canonical.Runner.ServerObservedAtMS > uint64(maxSafeIntegerMS) ||
		canonical.Runner.CapabilityLeaseExpiresAtMS > uint64(maxSafeIntegerMS) ||
		canonical.Runner.Capabilities.AvailableMemoryBytes > uint64(maxSafeIntegerMS) ||
		canonical.Runner.Capabilities.AvailableStorageBytes > uint64(maxSafeIntegerMS) {
		return inventorypersistence.PersistedInventoryState{}, ErrInvalidPersistedInventoryObservation
	}
	if _, err := inventorypersistence.ProjectPersistedInventory(
		canonical,
		evaluationOwner,
		evaluatedAtMS,
		inventorystatus.DefaultStaleAfterMS,
	); err != nil {
		return inventorypersistence.PersistedInventoryState{}, err
	}
	return canonical, nil
}

func persistedInventoryObservationCandidate(
	canonical inventorypersistence.PersistedInventoryState,
	owner placementowner.Owner,
) placementsession.SessionPlacementCandidate {
	capabilities := canonical.Runner.Capabilities
	return placementsession.SessionPlacementCandidate{
		InstanceID: canonical.Runner.InstanceID,
		Device: placementbase.Device{
			DeviceID:             canonical.Device.DeviceID,
			Owner:                owner,
			ApprovalState:        canonical.Device.ApprovalState,
			CordonState:          canonical.Device.CordonState,
			Liveness:             canonical.Runner.Liveness,
			SnapshotObservedAtMS: int64(canonical.Runner.ServerObservedAtMS),
			LeaseExpiresAtMS:     int64(canonical.Runner.CapabilityLeaseExpiresAtMS),
			OS:                   capabilities.OperatingSystem,
			Architecture:         capabilities.Architecture,
			AvailableCPUCores:    capabilities.AvailableCPUCores,
			AvailableMemoryBytes: capabilities.AvailableMemoryBytes,
			AvailableStorage:     capabilities.AvailableStorageBytes,
			Runtimes:             append([]string(nil), capabilities.Runtimes...),
			GPU:                  placementbase.GPUDeclaration{},
			DataResidencyZones:   []string{},
			TrustZone:            "unknown",
			SandboxLevels:        []string{},
			ConcurrencyLimit:     0,
			ActiveConcurrency:    0,
		},
	}
}

func newSessionDeviceObservationInventory(
	owner placementowner.Owner,
	evaluatedAtMS uint64,
	devices []placementsession.SessionPlacementCandidate,
) placementsession.SessionDeviceObservationInventory {
	return placementsession.SessionDeviceObservationInventory{
		SchemaVersion:              "forge.device-inventory-observation/v1",
		EvaluationMode:             placementbase.EvaluationMode,
		EvaluatedAtMS:              int64(evaluatedAtMS),
		Owner:                      owner,
		OwnerDeclarationUnverified: true,
		InventoryUnverified:        true,
		Notice:                     placementsession.SessionDeviceObservationInventoryNotice,
		Devices:                    devices,
		ExecutionAuthorized:        false,
		ReservationCreated:         false,
		DispatchPerformed:          false,
	}
}
