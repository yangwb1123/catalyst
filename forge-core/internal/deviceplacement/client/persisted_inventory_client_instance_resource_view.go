package client

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
)

// BuildPersistedInventoryClientInstanceResourceView joins already restored,
// owner-bound inventory rows with caller-declared client instances. The
// result is a deterministic display observation; this function performs no
// storage, clock, discovery, reservation, scheduling, dispatch, or Runner
// operation.
func BuildPersistedInventoryClientInstanceResourceView(
	values []inventorypersistence.PersistedInventoryState,
	evaluationOwner inventorysnapshot.SnapshotOwner,
	instances []ClientInstanceSessionViewInstance,
) (ClientInstanceResourceViewObservation, error) {
	owner := ownerFromSnapshot(evaluationOwner)
	if !(owner).Valid() || len(values) > maxDevices {
		return ClientInstanceResourceViewObservation{}, placementinventory.ErrInvalidPersistedInventoryObservation
	}

	devices := make([]ClientInstanceResourceViewDevice, 0, len(values))
	seenDevices := make(map[string]struct{}, len(values))
	seenRunners := make(map[string]struct{}, len(values))
	for _, value := range values {
		canonical, err := inventorypersistence.RestorePersistedInventory(value.Revision, value.Device, value.Runner)
		if err != nil {
			return ClientInstanceResourceViewObservation{}, err
		}
		if canonical.Device.Owner != evaluationOwner {
			return ClientInstanceResourceViewObservation{}, inventorypersistence.ErrInventoryOwnerMismatch
		}
		device, ok := persistedInventoryClientResourceDevice(canonical, owner)
		if !ok {
			return ClientInstanceResourceViewObservation{}, placementinventory.ErrInvalidPersistedInventoryObservation
		}
		if _, exists := seenDevices[device.DeviceID]; exists {
			return ClientInstanceResourceViewObservation{}, placementinventory.ErrDuplicatePersistedInventoryDevice
		}
		if _, exists := seenRunners[device.RunnerInstanceID]; exists {
			return ClientInstanceResourceViewObservation{}, placementinventory.ErrDuplicatePersistedInventoryInstance
		}
		seenDevices[device.DeviceID] = struct{}{}
		seenRunners[device.RunnerInstanceID] = struct{}{}
		devices = append(devices, device)
	}

	return ObserveClientInstanceResourceView(ClientInstanceResourceViewRequest{
		Owner: owner, Instances: instances, Devices: devices,
	})
}

func persistedInventoryClientResourceDevice(
	canonical inventorypersistence.PersistedInventoryState,
	owner placementowner.Owner,
) (ClientInstanceResourceViewDevice, bool) {
	if !persistedInventoryClientResourceBoundsSafe(canonical) {
		return ClientInstanceResourceViewDevice{}, false
	}
	availableGPUMemory, ok := persistedInventoryClientResourceGPUMemory(canonical.Runner.Capabilities.GPUs)
	if !ok {
		return ClientInstanceResourceViewDevice{}, false
	}
	capabilities := canonical.Runner.Capabilities
	return ClientInstanceResourceViewDevice{
		DeviceID:                canonical.Device.DeviceID,
		RunnerInstanceID:        canonical.Runner.InstanceID,
		Owner:                   owner,
		Revision:                canonical.Revision,
		Generation:              canonical.Runner.Generation,
		HeartbeatSequence:       canonical.Runner.HeartbeatSequence,
		ObservedAtMS:            int64(canonical.Runner.ServerObservedAtMS),
		ApprovalState:           canonical.Device.ApprovalState,
		CordonState:             canonical.Device.CordonState,
		ReservationState:        canonical.Device.ReservationState,
		Liveness:                canonical.Runner.Liveness,
		OS:                      capabilities.OperatingSystem,
		Architecture:            capabilities.Architecture,
		CPUCores:                capabilities.CPUCores,
		AvailableCPUCores:       capabilities.AvailableCPUCores,
		MemoryBytes:             capabilities.MemoryBytes,
		AvailableMemoryBytes:    capabilities.AvailableMemoryBytes,
		StorageBytes:            capabilities.StorageBytes,
		AvailableStorageBytes:   capabilities.AvailableStorageBytes,
		GPUCount:                uint32(len(capabilities.GPUs)),
		AvailableGPUMemoryBytes: availableGPUMemory,
	}, true
}

func persistedInventoryClientResourceBoundsSafe(canonical inventorypersistence.PersistedInventoryState) bool {
	return canonical.Revision <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.Generation <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.HeartbeatSequence <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.ServerObservedAtMS != 0 &&
		canonical.Runner.ServerObservedAtMS <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.CapabilityLeaseExpiresAtMS <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.Capabilities.MemoryBytes <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.Capabilities.AvailableMemoryBytes <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.Capabilities.StorageBytes <= uint64(maxSafeIntegerMS) &&
		canonical.Runner.Capabilities.AvailableStorageBytes <= uint64(maxSafeIntegerMS)
}

func persistedInventoryClientResourceGPUMemory(gpus []deviceheartbeat.GPUCapability) (uint64, bool) {
	availableTotal := uint64(0)
	max := uint64(maxSafeIntegerMS)
	for _, gpu := range gpus {
		if gpu.MemoryBytes > max || gpu.AvailableMemoryBytes > max {
			return 0, false
		}
		var ok bool
		availableTotal, ok = addSafeGPUBytes(availableTotal, gpu.AvailableMemoryBytes)
		if !ok {
			return 0, false
		}
	}
	return availableTotal, true
}
