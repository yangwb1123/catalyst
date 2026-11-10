package registry

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	"testing"
)

// Existing fixture builders retained locally after the capability split.

func lifecyclePersistenceInput(t *testing.T, generation, sequence uint64) inventorylifecycle.EnrollmentHeartbeatLifecycleInput {
	t.Helper()
	owner := deviceidentity.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
	device := deviceidentity.DeviceBinding{
		DeviceID: "device-a", Owner: owner, KeyID: "key-a",
		PublicKeySHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ApprovalState:   "approved", CredentialState: "active",
	}
	challenge := deviceidentity.Challenge{
		ChallengeID: "challenge-a", ChallengeSHA256: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		IssuedAtMS: 100_000, ExpiresAtMS: 160_000,
	}
	proof := deviceidentity.Proof{
		DeviceID: "device-a", KeyID: "key-a", PublicKeySHA256: device.PublicKeySHA256, Owner: owner,
		ChallengeID: challenge.ChallengeID, ChallengeSHA256: challenge.ChallengeSHA256,
		ProofSHA256: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		IssuedAtMS:  110_000, ExpiresAtMS: 150_000,
	}
	capabilities, err := deviceheartbeat.NewCapabilitySnapshot(
		"linux", "amd64", 8, 7, 16<<30, 8<<30, 100<<30, 50<<30,
		[]deviceheartbeat.GPUCapability{{ID: "gpu-a", Vendor: "NVIDIA", MemoryBytes: 8 << 30, AvailableMemoryBytes: 4 << 30}},
		[]string{"oci", "python"},
	)
	if err != nil {
		t.Fatalf("capabilities: %v", err)
	}
	return inventorylifecycle.EnrollmentHeartbeatLifecycleInput{
		Owner: owner, Device: device, Challenge: challenge, Proof: proof,
		Heartbeat: deviceheartbeat.Heartbeat{
			DeviceID: "device-a", InstanceID: "runner-a", Generation: generation,
			Sequence: sequence, Capabilities: capabilities,
		},
		CordonState: "clear", ReservationState: "none",
		ServerObservedAtMS: 110_000 + sequence*1_000, LeaseTTLMS: 60_000,
		IdentityNowMS: 120_000, EvaluatedAtMS: 120_000, StaleAfterMS: 60_000,
	}
}

func lifecycleRegistryState(t *testing.T, deviceID, instanceID string) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	t.Helper()
	input := lifecyclePersistenceInput(t, 1, 1)
	input.Device.DeviceID = deviceID
	input.Device.KeyID = "key-" + deviceID
	input.Proof.DeviceID = deviceID
	input.Proof.KeyID = input.Device.KeyID
	input.Heartbeat.DeviceID = deviceID
	input.Heartbeat.InstanceID = instanceID
	state, _, err := inventorylifecycle.CommitPersistedEnrollmentHeartbeatLifecycle(nil, 0, input)
	if err != nil {
		t.Fatalf("build lifecycle state %s: %v", deviceID, err)
	}
	return state
}

func stateForOwner(t *testing.T, owner deviceidentity.Owner, deviceID, instanceID string) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	t.Helper()
	state := lifecycleRegistryState(t, deviceID, instanceID)
	state.Owner = owner
	state.Device.Owner = owner
	state.Inventory.Device.Owner = lifecycleSnapshotOwner(owner)
	return state
}
