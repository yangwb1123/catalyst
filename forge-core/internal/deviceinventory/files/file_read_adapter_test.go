package files

import (
	"bytes"
	"encoding/json"
	"fmt"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	inventorystatus "forgeos/forge-core/internal/deviceinventory/status"
	"forgeos/forge-core/internal/statefs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	fileReadAdapterChildEnv = "FORGE_DEVICE_INVENTORY_FILE_READ_CHILD"
	fileReadAdapterPathEnv  = "FORGE_DEVICE_INVENTORY_FILE_READ_PATH"
)

// childFixtureOutput drops the Go test framework's coverage summary line. The
// child re-executes this same test binary, and a binary built with coverage
// prints `coverage: ... of statements ...` on every invocation
// (testing.coverReport), which is unrelated to the fixture's projection.
func childFixtureOutput(output []byte) string {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "coverage: ") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func TestPersistedInventoryFileReadAdapterProjectsOwnerScopedState(t *testing.T) {
	state := validPersistedInventory(t, 3)
	path := writePersistedInventoryPreviewFile(t, state)

	adapter, err := NewPersistedInventoryFileReadAdapter(
		path, state.Device.Owner, 1_500, inventorystatus.DefaultStaleAfterMS,
	)
	if err != nil {
		t.Fatalf("construct file read adapter: %v", err)
	}
	projection, err := adapter.Read()
	if err != nil {
		t.Fatalf("read persisted inventory: %v", err)
	}
	want := inventorypersistence.PersistedInventoryProjection{
		Revision:         3,
		DeviceID:         "device-a",
		InstanceID:       "runner-a",
		Status:           inventorystatus.StatusOnline,
		Fresh:            true,
		DeclaredEligible: true,
	}
	if projection != want {
		t.Fatalf("projection=%#v, want %#v", projection, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat persisted inventory: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode=%#o, want 0600", got)
	}
}

func TestPersistedInventoryFileReadAdapterRejectsForeignOwnerAndMissingState(t *testing.T) {
	state := validPersistedInventory(t, 1)
	path := writePersistedInventoryPreviewFile(t, state)
	foreign := state.Device.Owner
	foreign.Subject = "other-user"
	adapter, err := NewPersistedInventoryFileReadAdapter(path, foreign, 1_500, inventorystatus.DefaultStaleAfterMS)
	if err != nil {
		t.Fatalf("construct foreign adapter: %v", err)
	}
	if _, err := adapter.Read(); err != inventorypersistence.ErrInventoryOwnerMismatch {
		t.Fatalf("foreign owner error=%v, want %v", err, inventorypersistence.ErrInventoryOwnerMismatch)
	}

	missingPath := filepath.Join(t.TempDir(), "missing.json")
	missingAdapter, err := NewPersistedInventoryFileReadAdapter(missingPath, state.Device.Owner, 1_500, inventorystatus.DefaultStaleAfterMS)
	if err != nil {
		t.Fatalf("construct missing adapter: %v", err)
	}
	if _, err := missingAdapter.Read(); err != ErrPersistedInventoryFileMissing {
		t.Fatalf("missing state error=%v, want %v", err, ErrPersistedInventoryFileMissing)
	}
}

func TestPersistedInventoryFileReadAdapterSurvivesProcessRestartAndRevisionReplacement(t *testing.T) {
	if os.Getenv(fileReadAdapterChildEnv) == "1" {
		path := os.Getenv(fileReadAdapterPathEnv)
		owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
		adapter, err := NewPersistedInventoryFileReadAdapter(path, owner, 2_500, inventorystatus.DefaultStaleAfterMS)
		if err != nil {
			fmt.Printf("construct: %v", err)
			return
		}
		projection, err := adapter.Read()
		if err != nil {
			fmt.Printf("read: %v", err)
			return
		}
		fmt.Printf("%d %s %s %t", projection.Revision, projection.DeviceID, projection.InstanceID, projection.Fresh)
		return
	}

	state := validPersistedInventory(t, 1)
	nextRunner := state.Runner
	nextRunner.HeartbeatSequence = 2
	nextRunner.ServerObservedAtMS = 2_000
	nextRunner.CapabilityLeaseExpiresAtMS = 6_000
	next, err := inventorypersistence.CommitPersistedInventory(&state, 1, state.Device, nextRunner)
	if err != nil {
		t.Fatalf("commit replacement: %v", err)
	}
	if _, err := inventorypersistence.CommitPersistedInventory(&next, 1, next.Device, next.Runner); err != inventorypersistence.ErrRevisionConflict {
		t.Fatalf("replayed revision error=%v, want %v", err, inventorypersistence.ErrRevisionConflict)
	}
	path := writePersistedInventoryPreviewFile(t, next)

	command := exec.Command(os.Args[0], "-test.run=^TestPersistedInventoryFileReadAdapterSurvivesProcessRestartAndRevisionReplacement$")
	command.Env = append(os.Environ(), fileReadAdapterChildEnv+"=1", fileReadAdapterPathEnv+"="+path)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("restart reader: %v output=%q", err, output)
	}
	if got, want := childFixtureOutput(output), "2 device-a runner-a true"; got != want && got != want+"PASS" {
		t.Fatalf("restart projection=%q, want %q (with optional test PASS suffix)", got, want)
	}
}

func TestPersistedInventoryFileReadAdapterRejectsAmbiguousOrAliasedFiles(t *testing.T) {
	state := validPersistedInventory(t, 1)
	canonical, err := json.Marshal(persistedInventoryFileEnvelope{
		SchemaVersion: persistedInventoryFileSchema,
		State:         state,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "inventory.json")
	if err := os.WriteFile(path, append([]byte(`{"schema_version":"forge.device-inventory-file/v1","schema_version":"forge.device-inventory-file/v1","state":`), append(canonical[strings.IndexByte(string(canonical), '{')+1:], '}')...), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedInventoryFileReadAdapter(path, state.Device.Owner, 1_500, inventorystatus.DefaultStaleAfterMS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Read(); err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
		t.Fatalf("duplicate file error=%v, want invalid file", err)
	}

	validPath := writePersistedInventoryPreviewFile(t, state)
	aliasPath := filepath.Join(t.TempDir(), "alias.json")
	if err := os.Symlink(validPath, aliasPath); err != nil {
		t.Fatal(err)
	}
	aliasAdapter, err := NewPersistedInventoryFileReadAdapter(aliasPath, state.Device.Owner, 1_500, inventorystatus.DefaultStaleAfterMS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aliasAdapter.Read(); err == nil {
		t.Fatal("symlink inventory file was accepted")
	}

	permissivePath := writePersistedInventoryPreviewFile(t, state)
	if err := os.Chmod(permissivePath, 0o640); err != nil {
		t.Fatal(err)
	}
	permissiveAdapter, err := NewPersistedInventoryFileReadAdapter(permissivePath, state.Device.Owner, 1_500, inventorystatus.DefaultStaleAfterMS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := permissiveAdapter.Read(); err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
		t.Fatalf("permissive file error=%v, want invalid file", err)
	}
}

func TestPersistedInventoryFileSetReadAdapterReadsAllStatesAndAtomicReplacement(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	first := validPersistedInventory(t, 1)
	second := validPersistedInventory(t, 2)
	second.Device.DeviceID = "device-b"
	second.Runner.DeviceID = "device-b"
	second.Runner.InstanceID = "runner-b"
	path := writePersistedInventoryFileSetPreviewFile(t, owner, []inventorypersistence.PersistedInventoryState{second, first})
	adapter, err := NewPersistedInventoryFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatalf("construct file-set read adapter: %v", err)
	}
	states, err := adapter.ReadStates()
	if err != nil {
		t.Fatalf("read initial file-set: %v", err)
	}
	if len(states) != 2 || states[0].Device.DeviceID != "device-a" || states[0].Runner.InstanceID != "runner-a" ||
		states[1].Device.DeviceID != "device-b" || states[1].Runner.InstanceID != "runner-b" {
		t.Fatalf("initial states=%#v, want deterministic device/instance order", states)
	}

	nextRunner := first.Runner
	nextRunner.HeartbeatSequence = 2
	nextRunner.ServerObservedAtMS = 2_000
	nextRunner.CapabilityLeaseExpiresAtMS = 6_000
	nextFirst, err := inventorypersistence.CommitPersistedInventory(&first, first.Revision, first.Device, nextRunner)
	if err != nil {
		t.Fatalf("commit replacement state: %v", err)
	}
	if err := writePersistedInventoryFileSetPreview(path, owner, []inventorypersistence.PersistedInventoryState{second, nextFirst}); err != nil {
		t.Fatalf("atomically replace file-set: %v", err)
	}
	updated, err := adapter.ReadStates()
	if err != nil {
		t.Fatalf("read replaced file-set: %v", err)
	}
	if len(updated) != 2 || updated[0].Revision != nextFirst.Revision || updated[0].Runner.HeartbeatSequence != 2 ||
		updated[1].Revision != second.Revision || updated[1].Runner.HeartbeatSequence != second.Runner.HeartbeatSequence {
		t.Fatalf("updated states=%#v, want atomic replacement with both instances", updated)
	}
}

func TestPersistedInventoryFileSetReadAdapterRejectsForeignDuplicateAndOversizedImages(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	first := validPersistedInventory(t, 1)
	second := first
	second.Device.DeviceID = "device-b"
	second.Runner.DeviceID = "device-b"
	second.Runner.InstanceID = "runner-b"
	for _, test := range persistedInventoryFileSetRejectionCases(owner, first, second) {
		t.Run(test.name, func(t *testing.T) {
			path := writePersistedInventoryFileSetPreviewFile(t, test.owner, test.states)
			adapter, err := NewPersistedInventoryFileSetReadAdapter(path, owner)
			if err != nil {
				t.Fatalf("construct adapter: %v", err)
			}
			_, err = adapter.ReadStates()
			assertPersistedInventoryFileSetRejection(t, test.want, err)
		})
	}

	oversized := oversizedPersistedInventoryStates(first, maxPersistedInventoryFileSetStates+1)
	path := writePersistedInventoryFileSetPreviewFile(t, owner, oversized)
	adapter, err := NewPersistedInventoryFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatalf("construct oversized adapter: %v", err)
	}
	if _, err := adapter.ReadStates(); err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
		t.Fatalf("oversized error=%v, want invalid file-set image", err)
	}
}

type persistedInventoryFileSetRejectionCase struct {
	name   string
	owner  inventorysnapshot.SnapshotOwner
	states []inventorypersistence.PersistedInventoryState
	want   error
}

func persistedInventoryFileSetRejectionCases(
	owner inventorysnapshot.SnapshotOwner,
	first inventorypersistence.PersistedInventoryState,
	second inventorypersistence.PersistedInventoryState,
) []persistedInventoryFileSetRejectionCase {
	foreignOwner := inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: "foreign", TenantID: owner.TenantID}
	foreignState := first
	foreignState.Device.Owner.Subject = "foreign"
	duplicateDevice := second
	duplicateDevice.Device.DeviceID = first.Device.DeviceID
	duplicateDevice.Runner.DeviceID = first.Runner.DeviceID
	duplicateInstance := second
	duplicateInstance.Runner.InstanceID = first.Runner.InstanceID
	return []persistedInventoryFileSetRejectionCase{
		{name: "foreign envelope owner", owner: foreignOwner, states: []inventorypersistence.PersistedInventoryState{first}, want: inventorypersistence.ErrInventoryOwnerMismatch},
		{name: "foreign state owner", owner: owner, states: []inventorypersistence.PersistedInventoryState{foreignState}, want: inventorypersistence.ErrInventoryOwnerMismatch},
		{name: "duplicate device", owner: owner, states: []inventorypersistence.PersistedInventoryState{first, duplicateDevice}},
		{name: "duplicate instance", owner: owner, states: []inventorypersistence.PersistedInventoryState{first, duplicateInstance}},
	}
}

func assertPersistedInventoryFileSetRejection(t *testing.T, want error, err error) {
	t.Helper()
	if want == inventorypersistence.ErrInventoryOwnerMismatch {
		if err != want {
			t.Fatalf("error=%v, want %v", err, want)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
		t.Fatalf("error=%v, want invalid file-set image", err)
	}
}

func oversizedPersistedInventoryStates(base inventorypersistence.PersistedInventoryState, count int) []inventorypersistence.PersistedInventoryState {
	oversized := make([]inventorypersistence.PersistedInventoryState, 0, count)
	for index := 0; index < count; index++ {
		value := base
		value.Device.DeviceID = fmt.Sprintf("device-%03d", index)
		value.Runner.DeviceID = value.Device.DeviceID
		value.Runner.InstanceID = fmt.Sprintf("runner-%03d", index)
		oversized = append(oversized, value)
	}
	return oversized
}

func TestPersistedInventoryFileSetReadAdapterRejectsAmbiguousUnknownTrailingAndNonPrivateFiles(t *testing.T) {
	owner := inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"}
	state := validPersistedInventory(t, 1)
	validPath := writePersistedInventoryFileSetPreviewFile(t, owner, []inventorypersistence.PersistedInventoryState{state})
	validBytes, err := os.ReadFile(validPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, check := range persistedInventoryFileSetCorruptionCases(validBytes) {
		t.Run(check.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "inventory-set.json")
			if err := statefs.AtomicWrite(path, check.data, 0o600); err != nil {
				t.Fatal(err)
			}
			adapter, err := NewPersistedInventoryFileSetReadAdapter(path, owner)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := adapter.ReadStates(); err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
				t.Fatalf("error=%v, want invalid file-set image", err)
			}
		})
	}

	assertPersistedInventoryFileSetModeRejected(t, owner, state, 0o640, "permissive file")
	assertPersistedInventoryFileSetModeRejected(t, owner, state, 0o400, "non-0600 file")
	assertPersistedInventoryFileSetSymlinkRejected(t, owner, validPath)
}

type persistedInventoryFileSetCorruptionCase struct {
	name string
	data []byte
}

func persistedInventoryFileSetCorruptionCases(validBytes []byte) []persistedInventoryFileSetCorruptionCase {
	trailing := append(append([]byte(nil), validBytes...), []byte("{}")...)
	base := bytes.TrimSpace(validBytes)
	unknownField := append(append([]byte(nil), base[:len(base)-1]...), []byte(`,"extra":true}`)...)
	duplicateRoot := []byte(`{"schema_version":"forge.device-inventory-file-set/v1","schema_version":"forge.device-inventory-file-set/v1","owner":{"issuer":"issuer","subject":"user","tenant_id":"tenant"},"states":[]}`)
	return []persistedInventoryFileSetCorruptionCase{
		{name: "trailing json", data: trailing},
		{name: "unknown field", data: unknownField},
		{name: "duplicate root key", data: duplicateRoot},
	}
}

func assertPersistedInventoryFileSetModeRejected(
	t *testing.T,
	owner inventorysnapshot.SnapshotOwner,
	state inventorypersistence.PersistedInventoryState,
	mode os.FileMode,
	label string,
) {
	t.Helper()
	path := writePersistedInventoryFileSetPreviewFile(t, owner, []inventorypersistence.PersistedInventoryState{state})
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewPersistedInventoryFileSetReadAdapter(path, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ReadStates(); err == nil || !strings.Contains(err.Error(), string(ErrPersistedInventoryFileInvalid)) {
		t.Fatalf("%s error=%v, want invalid file-set image", label, err)
	}
}

func assertPersistedInventoryFileSetSymlinkRejected(t *testing.T, owner inventorysnapshot.SnapshotOwner, target string) {
	t.Helper()
	aliasPath := filepath.Join(t.TempDir(), "alias.json")
	if err := os.Symlink(target, aliasPath); err != nil {
		t.Fatal(err)
	}
	aliasAdapter, err := NewPersistedInventoryFileSetReadAdapter(aliasPath, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aliasAdapter.ReadStates(); err == nil {
		t.Fatal("symlink file-set image was accepted")
	}
}

func writePersistedInventoryPreviewFile(t *testing.T, state inventorypersistence.PersistedInventoryState) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.json")
	data, err := json.Marshal(persistedInventoryFileEnvelope{
		SchemaVersion: persistedInventoryFileSchema,
		State:         state,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := statefs.AtomicWrite(path, append(data, '\n'), 0o600); err != nil {
		t.Fatalf("write preview inventory file: %v", err)
	}
	return path
}

func writePersistedInventoryFileSetPreviewFile(t *testing.T, owner inventorysnapshot.SnapshotOwner, states []inventorypersistence.PersistedInventoryState) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory-set.json")
	if err := writePersistedInventoryFileSetPreview(path, owner, states); err != nil {
		t.Fatalf("write preview inventory file-set: %v", err)
	}
	return path
}

func writePersistedInventoryFileSetPreview(path string, owner inventorysnapshot.SnapshotOwner, states []inventorypersistence.PersistedInventoryState) error {
	data, err := json.Marshal(persistedInventoryFileSetEnvelope{
		SchemaVersion: persistedInventoryFileSetSchema,
		Owner:         owner,
		States:        states,
	})
	if err != nil {
		return err
	}
	return statefs.AtomicWrite(path, append(data, '\n'), 0o600)
}
