package session

import (
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
)

// Existing fixture builders retained locally after the capability split.

type placementParityFixture struct {
	SchemaVersion    string                     `json:"schema_version"`
	EvaluatedAtMS    int64                      `json:"evaluated_at_ms"`
	MaxSnapshotAgeMS int64                      `json:"max_snapshot_age_ms"`
	Owner            placementowner.Owner       `json:"owner"`
	Requirements     placementbase.Requirements `json:"requirements"`
	Candidates       []placementParityCandidate `json:"candidates"`
	Expected         []placementParityExpected  `json:"expected"`
}

type placementParityCandidate struct {
	InstanceID string               `json:"instance_id"`
	Device     placementbase.Device `json:"device"`
}

type placementParityExpected struct {
	DeviceID            string   `json:"device_id"`
	MatchesRequirements bool     `json:"matches_requirements"`
	ExclusionReasons    []string `json:"exclusion_reasons"`
}

func validRequest() placementbase.Request {
	return placementbase.Request{
		SchemaVersion: placementbase.RequestSchemaVersion, EvaluatedAtMS: 1800000000000,
		Owner: validOwnerTuple(), MaxSnapshotAgeMS: 60000,
		Requirements: placementbase.Requirements{
			OS: "linux", Architecture: "amd64", MinCPUCores: 4,
			MinMemoryBytes: 8 << 30, MinStorageBytes: 20 << 30, Runtime: "oci",
			GPU: placementbase.GPURequirement{}, DataResidencyZones: []string{"us-west"},
			MinimumTrustZone: "standard", SandboxFloor: "container", ConcurrencySlots: 1,
		},
		Devices: []placementbase.Device{validDevice("device-1")},
	}
}

func validDevice(id string) placementbase.Device {
	return placementbase.Device{
		DeviceID: id, Owner: validOwnerTuple(), ApprovalState: "approved", CordonState: "clear",
		Liveness: "online", SnapshotObservedAtMS: 1799999999000, LeaseExpiresAtMS: 1800000060000,
		OS: "linux", Architecture: "amd64", AvailableCPUCores: 8,
		AvailableMemoryBytes: 16 << 30, AvailableStorage: 100 << 30, Runtimes: []string{"oci"},
		GPU: placementbase.GPUDeclaration{}, DataResidencyZones: []string{"us-west"}, TrustZone: "standard",
		SandboxLevels: []string{"container", "microvm"}, ConcurrencyLimit: 4, ActiveConcurrency: 1,
	}
}

func validOwnerTuple() placementowner.Owner {
	return placementowner.Owner{Issuer: "https://id.example", Subject: "user-1", TenantID: "tenant-1"}
}
