package lifecyclefiles

import (
	"errors"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	inventoryregistry "forgeos/forge-core/internal/deviceinventory/registry"
	"forgeos/forge-core/internal/statefs"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapterCreatesAndRestoresCanonicalImage(t *testing.T) {
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	path := filepath.Join(t.TempDir(), "lifecycle-registry.json")
	if err := statefs.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatalf("read initial snapshot: %v", err)
	}
	if initial.Present() || len(initial.States()) != 0 {
		t.Fatalf("initial snapshot=%#v", initial)
	}

	second := lifecycleRegistryState(t, "device-z", "runner-z")
	first := lifecycleRegistryState(t, "device-a", "runner-a")
	published, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{second, first})
	if err != nil {
		t.Fatalf("create registry image: %v", err)
	}
	if !published.Present() || len(published.States()) != 2 {
		t.Fatalf("published snapshot=%#v", published)
	}
	assertLifecycleRegistryFileMode(t, path)

	reader, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	states, err := reader.ReadStates()
	if err != nil {
		t.Fatalf("restore published image: %v", err)
	}
	if len(states) != 2 || states[0].Device.DeviceID != "device-a" || states[1].Device.DeviceID != "device-z" {
		t.Fatalf("states=%#v, want deterministic device order", states)
	}
	assertLifecycleRegistrySnapshotIsIndependent(t, published)
}

func assertLifecycleRegistryFileMode(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode=%#o, want 0600", info.Mode().Perm())
	}
}

func assertLifecycleRegistrySnapshotIsIndependent(t *testing.T, published PersistedEnrollmentHeartbeatLifecycleFileSetSnapshot) {
	t.Helper()
	statesCopy := published.States()
	statesCopy[0].Heartbeat.Instance.Capabilities.Runtimes[0] = "mutated"
	if published.States()[0].Heartbeat.Instance.Capabilities.Runtimes[0] == "mutated" {
		t.Fatal("snapshot exposed capability aliases")
	}
}

func TestPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapterRejectsStaleTokenAndPreservesCurrentImage(t *testing.T) {
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	path := filepath.Join(t.TempDir(), "lifecycle-registry.json")
	if err := statefs.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	first := lifecycleRegistryState(t, "device-a", "runner-a")
	published, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{first})
	if err != nil {
		t.Fatal(err)
	}
	second := lifecycleRegistryState(t, "device-b", "runner-b")
	if _, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{second}); !errors.Is(err, ErrPersistedLifecycleRegistryFileCASConflict) {
		t.Fatalf("stale create error=%v, want %v", err, ErrPersistedLifecycleRegistryFileCASConflict)
	}
	assertLifecycleRegistryImageUnchanged(t, path, owner, published)

	current, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	updated := lifecycleRegistryState(t, "device-a", "runner-a")
	updated = advanceLifecycleRegistryImageToRevisionTwo(updated)
	updatedAgain, err := adapter.ReplaceStatesIfUnchanged(current, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{updated})
	if err != nil {
		t.Fatalf("replace current token: %v", err)
	}
	if updatedAgain.States()[0].Revision != 2 {
		t.Fatalf("updated revision=%d, want 2", updatedAgain.States()[0].Revision)
	}
}

// assertLifecycleRegistryImageUnchanged verifies that a rejected CAS left the
// published image byte-for-byte restorable.
func assertLifecycleRegistryImageUnchanged(
	t *testing.T,
	path string,
	owner deviceidentity.Owner,
	published PersistedEnrollmentHeartbeatLifecycleFileSetSnapshot,
) {
	t.Helper()
	reader, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reader.ReadStates()
	if err != nil {
		t.Fatal(err)
	}
	if want := published.States(); !reflect.DeepEqual(got, want) {
		t.Fatalf("stale CAS changed image: got=%#v want=%#v", got, want)
	}
}

// advanceLifecycleRegistryImageToRevisionTwo applies the one-step heartbeat and
// inventory advance shared by the file-CAS tests.
func advanceLifecycleRegistryImageToRevisionTwo(
	state inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	state.Revision = 2
	state.Heartbeat.Revision = 2
	state.Inventory.Revision = 2
	state.Heartbeat.Instance.HeartbeatSequence = 2
	state.Inventory.Runner.HeartbeatSequence = 2
	state.Heartbeat.Instance.ServerObservedAtMS = 112_000
	state.Inventory.Runner.ServerObservedAtMS = 112_000
	state.Heartbeat.Instance.CapabilityLeaseExpiresAtMS = 172_000
	state.Inventory.Runner.CapabilityLeaseExpiresAtMS = 172_000
	return state
}

func TestPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapterRejectsOwnerInvalidAndFilesystemDrift(t *testing.T) {
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	foreign := owner
	foreign.Subject = "user-foreign"
	path := filepath.Join(t.TempDir(), "lifecycle-registry.json")
	if err := statefs.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	state := lifecycleRegistryState(t, "device-a", "runner-a")
	state.Owner = foreign
	if _, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{state}); !errors.Is(err, inventoryregistry.ErrLifecycleRegistryOwnerMismatch) {
		t.Fatalf("foreign next image error=%v, want %v", err, inventoryregistry.ErrLifecycleRegistryOwnerMismatch)
	}
	if _, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{lifecycleRegistryState(t, "device-a", "runner-a"), lifecycleRegistryState(t, "device-a", "runner-b")}); !errors.Is(err, inventoryregistry.ErrLifecycleRegistryDuplicateDevice) {
		t.Fatalf("duplicate device error=%v, want %v", err, inventoryregistry.ErrLifecycleRegistryDuplicateDevice)
	}

	if err := statefs.AtomicWrite(path, lifecycleRegistryJSON(t, owner, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{stateForOwner(t, owner, "device-a", "runner-a")}), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{stateForOwner(t, owner, "device-a", "runner-a")}); !errors.Is(err, ErrPersistedLifecycleRegistryFileCASConflict) {
		t.Fatalf("filesystem drift error=%v, want %v", err, ErrPersistedLifecycleRegistryFileCASConflict)
	}

	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ReadSnapshot(); !errors.Is(err, ErrPersistedLifecycleRegistryFileCASInvalid) {
		t.Fatalf("broad mode error=%v, want %v", err, ErrPersistedLifecycleRegistryFileCASInvalid)
	}
}

func TestPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapterSerializesConcurrentCASWriters(t *testing.T) {
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	path := filepath.Join(t.TempDir(), "lifecycle-registry.json")
	if err := statefs.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := lifecycleRegistryState(t, "device-a", "runner-a")
	if _, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{base}); err != nil {
		t.Fatalf("create base image: %v", err)
	}
	current, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}

	const writers = 8
	results := make(chan error, writers)
	var group sync.WaitGroup
	group.Add(writers)
	for index := 0; index < writers; index++ {
		go func() {
			defer group.Done()
			next := current.States()
			next[0] = advanceLifecycleRegistryImageToRevisionTwo(next[0])
			_, replaceErr := adapter.ReplaceStatesIfUnchanged(current, next)
			results <- replaceErr
		}()
	}
	group.Wait()
	close(results)
	assertSingleLifecycleRegistryCASWinner(t, results)
	assertLifecycleRegistryPostConcurrencyImage(t, path, owner)
}

func assertSingleLifecycleRegistryCASWinner(t *testing.T, results <-chan error) {
	t.Helper()
	successes := 0
	for replaceErr := range results {
		if replaceErr == nil {
			successes++
			continue
		}
		if !errors.Is(replaceErr, ErrPersistedLifecycleRegistryFileCASConflict) {
			t.Fatalf("concurrent CAS error=%v, want conflict after winner", replaceErr)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent CAS successes=%d, want exactly one", successes)
	}
}

func assertLifecycleRegistryPostConcurrencyImage(t *testing.T, path string, owner deviceidentity.Owner) {
	t.Helper()
	restarted, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	states, err := restarted.ReadStates()
	if err != nil {
		t.Fatalf("read post-concurrency image: %v", err)
	}
	if len(states) != 1 || states[0].Revision != 2 || states[0].Heartbeat.Instance.HeartbeatSequence != 2 {
		t.Fatalf("post-concurrency image=%#v, want the single committed revision", states)
	}
	lockInfo, err := os.Stat(path + ".lock")
	if err != nil {
		t.Fatalf("stat CAS lock: %v", err)
	}
	if lockInfo.Mode().Perm() != 0o600 {
		t.Fatalf("CAS lock mode=%#o, want 0600", lockInfo.Mode().Perm())
	}
}

func TestPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapterRejectsRollbackAndDeletion(t *testing.T) {
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	path := filepath.Join(t.TempDir(), "lifecycle-registry.json")
	if err := statefs.EnsurePrivateDir(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetWriteAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := adapter.ReadSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	base := lifecycleRegistryState(t, "device-a", "runner-a")
	first, err := adapter.ReplaceStatesIfUnchanged(initial, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{base})
	if err != nil {
		t.Fatal(err)
	}
	advanced := first.States()
	advanced[0] = advanceLifecycleRegistryImageToRevisionTwo(advanced[0])
	second, err := adapter.ReplaceStatesIfUnchanged(first, advanced)
	if err != nil {
		t.Fatal(err)
	}

	rollback := base
	if _, err := adapter.ReplaceStatesIfUnchanged(second, []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{rollback}); !errors.Is(err, ErrPersistedLifecycleRegistryFileCASRollback) || !errors.Is(err, ErrPersistedLifecycleRegistryFileCASConflict) {
		t.Fatalf("rollback error=%v, want rollback and conflict classifications", err)
	}
	if _, err := adapter.ReplaceStatesIfUnchanged(second, nil); !errors.Is(err, ErrPersistedLifecycleRegistryFileCASRollback) {
		t.Fatalf("deletion error=%v, want rollback classification", err)
	}

	restarted, err := NewPersistedEnrollmentHeartbeatLifecycleFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	states, err := restarted.ReadStates()
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].Revision != 2 || states[0].Heartbeat.Instance.HeartbeatSequence != 2 {
		t.Fatalf("rollback changed current image=%#v", states)
	}
}

func stateForOwner(t *testing.T, owner deviceidentity.Owner, deviceID, instanceID string) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	t.Helper()
	state := lifecycleRegistryState(t, deviceID, instanceID)
	state.Owner = owner
	state.Device.Owner = owner
	state.Inventory.Device.Owner = lifecycleSnapshotOwner(owner)
	return state
}
