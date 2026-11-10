package files

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	inventorypersistence "forgeos/forge-core/internal/deviceinventory/persistence"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"testing"
)

// Existing fixture builders retained locally after the capability split.

func validPersistedInventory(t *testing.T, revision uint64) inventorypersistence.PersistedInventoryState {
	t.Helper()
	capabilities, err := deviceheartbeat.NewCapabilitySnapshot(
		"Linux", "AMD64", 8, 7,
		16<<30, 8<<30,
		100<<30, 50<<30,
		nil, []string{"Go", "Rust"},
	)
	if err != nil {
		t.Fatalf("build capabilities: %v", err)
	}
	return inventorypersistence.PersistedInventoryState{
		Revision: revision,
		Device: inventorypersistence.DeviceRecord{
			DeviceID:         "device-a",
			Owner:            inventorysnapshot.SnapshotOwner{Issuer: "issuer", Subject: "user", TenantID: "tenant"},
			ApprovalState:    "approved",
			CordonState:      "clear",
			ReservationState: "none",
		},
		Runner: inventorypersistence.RunnerInstanceRecord{
			DeviceID:                   "device-a",
			InstanceID:                 "runner-a",
			Generation:                 1,
			HeartbeatSequence:          1,
			ServerObservedAtMS:         1_000,
			CapabilityLeaseExpiresAtMS: 5_000,
			Liveness:                   "online",
			Capabilities:               capabilities,
		},
	}
}
