package inventory

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	inventorystatus "forgeos/forge-core/internal/deviceinventory/status"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"reflect"
	"testing"
)

func TestBuildPersistedInventoryObservationCanonicalizesAndSorts(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	first := persistedInventoryObservationState(t, owner, "device-b", "runner-b")
	second := persistedInventoryObservationState(t, owner, "device-a", "runner-a")
	original := append([]inventorypersistence.PersistedInventoryState(nil), first, second)
	actual, err := BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{first, second}, owner, 200_000)
	if err != nil {
		t.Fatal(err)
	}
	if err := placementsession.ValidateSessionDeviceObservationInventory(actual); err != nil {
		t.Fatalf("observation validation: %v", err)
	}
	if actual.Owner != (placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}) ||
		actual.EvaluatedAtMS != 200_000 || len(actual.Devices) != 2 ||
		actual.Devices[0].Device.DeviceID != "device-a" || actual.Devices[1].Device.DeviceID != "device-b" ||
		actual.Devices[0].Device.OS != "linux" || actual.Devices[0].Device.Architecture != "amd64" ||
		actual.Devices[0].Device.Runtimes[0] != "go" || !actual.OwnerDeclarationUnverified || !actual.InventoryUnverified ||
		actual.ExecutionAuthorized || actual.ReservationCreated || actual.DispatchPerformed {
		t.Fatalf("observation = %#v", actual)
	}
	if !reflect.DeepEqual([]inventorypersistence.PersistedInventoryState{first, second}, original) {
		t.Fatal("input inventory was mutated")
	}
}

func TestBuildPersistedInventoryObservationRetainsDeclaredStates(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	cases := []struct {
		name       string
		approval   string
		liveness   string
		observedAt uint64
		expiresAt  uint64
		wantStatus string
	}{
		{name: "pending", approval: "pending", liveness: "online", observedAt: 120_000, expiresAt: 300_000, wantStatus: inventorystatus.StatusPending},
		{name: "offline", approval: "approved", liveness: "offline", observedAt: 120_000, expiresAt: 300_000, wantStatus: inventorystatus.StatusOffline},
		{name: "stale", approval: "approved", liveness: "online", observedAt: 1_000, expiresAt: 200_000, wantStatus: inventorystatus.StatusStale},
		{name: "expired", approval: "approved", liveness: "online", observedAt: 100_000, expiresAt: 199_000, wantStatus: inventorystatus.StatusStale},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			state := persistedInventoryObservationState(t, owner, "device-"+test.name, "runner-"+test.name)
			state.Device.ApprovalState = test.approval
			state.Runner.Liveness = test.liveness
			state.Runner.ServerObservedAtMS = test.observedAt
			state.Runner.CapabilityLeaseExpiresAtMS = test.expiresAt
			actual, err := BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{state}, owner, 200_000)
			if err != nil {
				t.Fatal(err)
			}
			projection, err := inventorypersistence.ProjectPersistedInventory(state, owner, 200_000, inventorystatus.DefaultStaleAfterMS)
			if err != nil || projection.Status != test.wantStatus {
				t.Fatalf("projection=%#v err=%v want status=%q", projection, err, test.wantStatus)
			}
			device := actual.Devices[0].Device
			if device.ApprovalState != test.approval || device.Liveness != test.liveness ||
				uint64(device.SnapshotObservedAtMS) != test.observedAt || uint64(device.LeaseExpiresAtMS) != test.expiresAt {
				t.Fatalf("device = %#v", device)
			}
		})
	}
}

func TestBuildPersistedInventoryObservationRejectsUnsafeAndUnsupportedValues(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	base := persistedInventoryObservationState(t, owner, "device-a", "runner-a")
	assertPersistedInventoryObservationRejections(t, owner, base)
	assertPersistedInventoryObservationUnsupportedValues(t, owner, base)
}

type persistedInventoryObservationRejectionCase struct {
	name   string
	mutate func(*inventorypersistence.PersistedInventoryState)
	want   error
}

func persistedInventoryObservationRejectionCases() []persistedInventoryObservationRejectionCase {
	return []persistedInventoryObservationRejectionCase{
		{name: "foreign owner", mutate: func(value *inventorypersistence.PersistedInventoryState) { value.Device.Owner.Subject = "foreign" }, want: inventorypersistence.ErrInventoryOwnerMismatch},
		{name: "future snapshot", mutate: func(value *inventorypersistence.PersistedInventoryState) {
			value.Runner.ServerObservedAtMS, value.Runner.CapabilityLeaseExpiresAtMS = 300_000, 400_000
		}, want: inventorystatus.ErrSnapshotFromFuture},
		{name: "unsafe observation", mutate: func(value *inventorypersistence.PersistedInventoryState) {
			value.Runner.ServerObservedAtMS, value.Runner.CapabilityLeaseExpiresAtMS = uint64(maxSafeIntegerMS)+1, uint64(maxSafeIntegerMS)+1+deviceheartbeat.MinLeaseTTLMS
		}, want: ErrInvalidPersistedInventoryObservation},
		{name: "reservation declaration", mutate: func(value *inventorypersistence.PersistedInventoryState) { value.Device.ReservationState = "reserved" }, want: ErrUnsupportedPersistedInventoryObservation},
		{name: "duplicate device", mutate: func(value *inventorypersistence.PersistedInventoryState) { value.Runner.InstanceID = "runner-b" }, want: ErrDuplicatePersistedInventoryDevice},
		{name: "duplicate instance", mutate: func(value *inventorypersistence.PersistedInventoryState) {
			value.Device.DeviceID, value.Runner.DeviceID = "device-b", "device-b"
		}, want: ErrDuplicatePersistedInventoryInstance},
	}
}

func assertPersistedInventoryObservationRejections(
	t *testing.T,
	owner inventorysnapshot.SnapshotOwner,
	base inventorypersistence.PersistedInventoryState,
) {
	t.Helper()
	for _, test := range persistedInventoryObservationRejectionCases() {
		t.Run(test.name, func(t *testing.T) {
			left := base
			right := base
			test.mutate(&right)
			values := []inventorypersistence.PersistedInventoryState{left, right}
			if test.name == "foreign owner" || test.name == "future snapshot" || test.name == "unsafe observation" || test.name == "reservation declaration" {
				values = []inventorypersistence.PersistedInventoryState{right}
			}
			_, err := BuildPersistedInventoryObservation(values, owner, 200_000)
			if err == nil || err.Error() != test.want.Error() {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
		})
	}
}

func persistedInventoryObservationUnsafeCapabilityCases() []persistedInventoryObservationRejectionCase {
	return []persistedInventoryObservationRejectionCase{
		{name: "unsafe available memory", mutate: func(value *inventorypersistence.PersistedInventoryState) {
			value.Runner.Capabilities.MemoryBytes = uint64(maxSafeIntegerMS) + 1
			value.Runner.Capabilities.AvailableMemoryBytes = uint64(maxSafeIntegerMS) + 1
		}},
		{name: "unsafe available storage", mutate: func(value *inventorypersistence.PersistedInventoryState) {
			value.Runner.Capabilities.StorageBytes = uint64(maxSafeIntegerMS) + 1
			value.Runner.Capabilities.AvailableStorageBytes = uint64(maxSafeIntegerMS) + 1
		}},
	}
}

func assertPersistedInventoryObservationUnsupportedValues(
	t *testing.T,
	owner inventorysnapshot.SnapshotOwner,
	base inventorypersistence.PersistedInventoryState,
) {
	t.Helper()
	if _, err := BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{base}, owner, uint64(maxSafeIntegerMS)+1); err != ErrInvalidPersistedInventoryObservation {
		t.Fatalf("unsafe evaluation time error = %v", err)
	}
	withGPU := base
	withGPU.Runner.Capabilities.GPUs = []deviceheartbeat.GPUCapability{{ID: "gpu-a", Vendor: "vendor", MemoryBytes: 1, AvailableMemoryBytes: 1}}
	if _, err := BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{withGPU}, owner, 200_000); err != ErrUnsupportedPersistedInventoryObservation {
		t.Fatalf("GPU error = %v", err)
	}
	for _, test := range persistedInventoryObservationUnsafeCapabilityCases() {
		t.Run(test.name, func(t *testing.T) {
			value := base
			test.mutate(&value)
			if _, err := BuildPersistedInventoryObservation([]inventorypersistence.PersistedInventoryState{value}, owner, 200_000); err != ErrInvalidPersistedInventoryObservation {
				t.Fatalf("unsafe capability error = %v", err)
			}
		})
	}
}

func persistedInventoryObservationState(t *testing.T, owner inventorysnapshot.SnapshotOwner, deviceID, instanceID string) inventorypersistence.PersistedInventoryState {
	t.Helper()
	capabilities, err := deviceheartbeat.NewCapabilitySnapshot(
		"Linux", "AMD64", 8, 7, 16<<30, 8<<30, 100<<30, 50<<30,
		nil, []string{"Go", "Rust"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return inventorypersistence.PersistedInventoryState{
		Revision: 1,
		Device: inventorypersistence.DeviceRecord{
			DeviceID: deviceID, Owner: owner, ApprovalState: "approved", CordonState: "clear", ReservationState: "none",
		},
		Runner: inventorypersistence.RunnerInstanceRecord{
			DeviceID: deviceID, InstanceID: instanceID, Generation: 1, HeartbeatSequence: 1,
			ServerObservedAtMS: 100_000, CapabilityLeaseExpiresAtMS: 200_000, Liveness: "online", Capabilities: capabilities,
		},
	}
}
