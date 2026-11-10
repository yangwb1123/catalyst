package appserver

import (
	"context"
	"fmt"
	"forgeos/forge-core/internal/deviceheartbeat"
	inventoryfiles "forgeos/forge-core/internal/deviceinventory/files"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	inventorystatus "forgeos/forge-core/internal/deviceinventory/status"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
)

// persistedInventoryReadSource is a test-injected bridge from already
// restored value-level inventory to the private read candidate. It is not
// wired into production routes and has no storage, listener, credential, or
// clock dependency.
type persistedInventoryReadSource struct {
	values        []inventorypersistence.PersistedInventoryState
	evaluatedAtMS uint64
}

func newPersistedInventoryReadSource(
	values []inventorypersistence.PersistedInventoryState,
	evaluatedAtMS uint64,
) deviceInventoryReadSource {
	copyValues := make([]inventorypersistence.PersistedInventoryState, len(values))
	for index, value := range values {
		copyValues[index] = value
		copyValues[index].Runner.Capabilities.GPUs = append([]deviceheartbeat.GPUCapability(nil), value.Runner.Capabilities.GPUs...)
		copyValues[index].Runner.Capabilities.Runtimes = append([]string(nil), value.Runner.Capabilities.Runtimes...)
	}
	return persistedInventoryReadSource{values: copyValues, evaluatedAtMS: evaluatedAtMS}
}

// persistedInventoryReadV2Source is the lossless companion to
// persistedInventoryReadSource. Both adapters consume already restored state
// and remain test-injected; neither reads storage, listens for heartbeats, or
// grants inventory authority.
type persistedInventoryReadV2Source struct {
	values        []inventorypersistence.PersistedInventoryState
	evaluatedAtMS uint64
}

// persistedInventoryFileReadSource is an explicitly injected bridge from the
// read-only filesystem adapter to the private candidate routes.  It is not
// constructed by production route wiring; its only purpose is to exercise the
// owner-bound restart boundary with the same HTTP projection used by fixture
// sources.  It never writes the file, accepts a heartbeat, or grants authority.
type persistedInventoryFileReadSource struct {
	path          string
	evaluatedAtMS uint64
}

// persistedInventoryFileSetReadSource is the aggregate companion to the
// single-state file source. It remains explicitly injected and read-only; the
// aggregate file is an atomically replaced observation image, not a heartbeat
// listener or authoritative device registry.
type persistedInventoryFileSetReadSource struct {
	path          string
	evaluatedAtMS uint64
}

// persistedPlacementPolicyFileSource is the explicit policy-complete join
// source used by scheduler selection preview and the fenced scheduler lease
// route. It is separate from the lifecycle inventory source because the
// latter intentionally contains unknown residency, trust, sandbox, and
// concurrency attributes.
type persistedPlacementPolicyFileSource struct {
	path string
}

func newPersistedInventoryFileReadSource(path string, evaluatedAtMS uint64) persistedInventoryFileReadSource {
	return persistedInventoryFileReadSource{path: path, evaluatedAtMS: evaluatedAtMS}
}

func newPersistedInventoryFileSetReadSource(path string, evaluatedAtMS uint64) persistedInventoryFileSetReadSource {
	return persistedInventoryFileSetReadSource{path: path, evaluatedAtMS: evaluatedAtMS}
}

func newPersistedPlacementPolicyFileSource(path string) persistedPlacementPolicyFileSource {
	return persistedPlacementPolicyFileSource{path: path}
}

func (source persistedPlacementPolicyFileSource) readOwnedDevicePlacementPolicy(
	ctx context.Context,
	owner sessionOwner,
) (placementpolicy.PlacementPolicyRegistry, error) {
	if ctx == nil {
		return placementpolicy.PlacementPolicyRegistry{}, fmt.Errorf("placement policy source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementpolicy.PlacementPolicyRegistry{}, err
	}
	adapter, err := placementpolicy.NewPlacementPolicyRegistryFileReadAdapter(source.path, owner.placementOwner())
	if err != nil {
		return placementpolicy.PlacementPolicyRegistry{}, err
	}
	return adapter.Read()
}

func newPersistedInventoryReadV2Source(
	values []inventorypersistence.PersistedInventoryState,
	evaluatedAtMS uint64,
) deviceInventoryReadV2Source {
	copyValues := make([]inventorypersistence.PersistedInventoryState, len(values))
	for index, value := range values {
		copyValues[index] = value
		copyValues[index].Runner.Capabilities.GPUs = append([]deviceheartbeat.GPUCapability(nil), value.Runner.Capabilities.GPUs...)
		copyValues[index].Runner.Capabilities.Runtimes = append([]string(nil), value.Runner.Capabilities.Runtimes...)
	}
	return persistedInventoryReadV2Source{values: copyValues, evaluatedAtMS: evaluatedAtMS}
}

func (source persistedInventoryReadV2Source) readOwnedDeviceInventoryV2(
	ctx context.Context,
	owner sessionOwner,
) (placementinventory.SessionDeviceObservationInventoryV2, error) {
	if ctx == nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, fmt.Errorf("persisted inventory v2 source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	return placementinventory.BuildPersistedInventoryObservationV2(source.values, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}

func (source persistedInventoryFileReadSource) readState(
	ctx context.Context,
	owner sessionOwner,
) (inventorypersistence.PersistedInventoryState, error) {
	if ctx == nil {
		return inventorypersistence.PersistedInventoryState{}, fmt.Errorf("persisted inventory file source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return inventorypersistence.PersistedInventoryState{}, err
	}
	adapter, err := inventoryfiles.NewPersistedInventoryFileReadAdapter(
		source.path,
		inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		source.evaluatedAtMS,
		inventorystatus.DefaultStaleAfterMS,
	)
	if err != nil {
		return inventorypersistence.PersistedInventoryState{}, err
	}
	return adapter.ReadState()
}

func (source persistedInventoryFileReadSource) readOwnedDeviceInventory(
	ctx context.Context,
	owner sessionOwner,
) (placementsession.SessionDeviceObservationInventory, error) {
	state, err := source.readState(ctx, owner)
	if err != nil {
		return placementsession.SessionDeviceObservationInventory{}, err
	}
	return placementinventory.BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{state}, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}

func (source persistedInventoryFileReadSource) readOwnedDeviceInventoryV2(
	ctx context.Context,
	owner sessionOwner,
) (placementinventory.SessionDeviceObservationInventoryV2, error) {
	state, err := source.readState(ctx, owner)
	if err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	return placementinventory.BuildPersistedInventoryObservationV2([]inventorypersistence.PersistedInventoryState{state}, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}

func (source persistedInventoryFileSetReadSource) readStates(
	ctx context.Context,
	owner sessionOwner,
) ([]inventorypersistence.PersistedInventoryState, error) {
	if ctx == nil {
		return nil, fmt.Errorf("persisted inventory file-set source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	adapter, err := inventoryfiles.NewPersistedInventoryFileSetReadAdapter(
		source.path,
		inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
	)
	if err != nil {
		return nil, err
	}
	return adapter.ReadStates()
}

func (source persistedInventoryFileSetReadSource) readOwnedDeviceInventory(
	ctx context.Context,
	owner sessionOwner,
) (placementsession.SessionDeviceObservationInventory, error) {
	states, err := source.readStates(ctx, owner)
	if err != nil {
		return placementsession.SessionDeviceObservationInventory{}, err
	}
	return placementinventory.BuildPersistedInventoryObservation(states, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}

func (source persistedInventoryFileSetReadSource) readOwnedDeviceInventoryV2(
	ctx context.Context,
	owner sessionOwner,
) (placementinventory.SessionDeviceObservationInventoryV2, error) {
	states, err := source.readStates(ctx, owner)
	if err != nil {
		return placementinventory.SessionDeviceObservationInventoryV2{}, err
	}
	return placementinventory.BuildPersistedInventoryObservationV2(states, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}

func (source persistedInventoryReadSource) readOwnedDeviceInventory(
	ctx context.Context,
	owner sessionOwner,
) (placementsession.SessionDeviceObservationInventory, error) {
	if ctx == nil {
		return placementsession.SessionDeviceObservationInventory{}, fmt.Errorf("persisted inventory source requires a context")
	}
	if err := ctx.Err(); err != nil {
		return placementsession.SessionDeviceObservationInventory{}, err
	}
	return placementinventory.BuildPersistedInventoryObservation(source.values, inventorysnapshot.SnapshotOwner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, source.evaluatedAtMS)
}
