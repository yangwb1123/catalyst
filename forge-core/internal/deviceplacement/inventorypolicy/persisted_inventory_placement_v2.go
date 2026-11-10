package inventorypolicy

import (
	"errors"
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"sort"
)

const (
	PersistedInventoryPlacementV2SchemaVersion  = "forge.device-inventory-placement-evaluation/v2"
	PersistedInventoryPlacementV2EvaluationMode = "offline_static_only"
	PersistedInventoryPlacementV2Notice         = "Every owner, state, timestamp, resource, GPU, reservation, residency, trust, sandbox, and concurrency value is an unverified caller declaration. This read-only comparison selects no target and grants no execution authority."
)

// PersistedInventoryPlacementV2Evaluation is a deterministic comparison over
// the lossless v2 inventory observation. It never selects, reserves, or
// dispatches a device.
type PersistedInventoryPlacementV2Evaluation struct {
	SchemaVersion          string                                                       `json:"schema_version"`
	EvaluationMode         string                                                       `json:"evaluation_mode"`
	SourceSchemaVersion    string                                                       `json:"source_schema_version"`
	Owner                  placementowner.Owner                                         `json:"evaluation_owner"`
	EvaluatedAtMS          int64                                                        `json:"evaluated_at_ms"`
	Notice                 string                                                       `json:"notice"`
	Decisions              []PersistedInventoryPlacementV2Decision                      `json:"decisions"`
	EligibleCandidateCount int                                                          `json:"eligible_candidate_count"`
	SelectedDeviceID       *string                                                      `json:"selected_device_id"`
	SelectedInstanceID     *string                                                      `json:"selected_instance_id"`
	Authority              placementinventory.PersistedInventoryPlacementBatchAuthority `json:"authority"`
}

// PersistedInventoryPlacementV2Decision keeps the source counters,
// reservation declaration, and aggregate GPU capacity beside the comparison
// result so a future authorized scheduler cannot accidentally lose identity.
type PersistedInventoryPlacementV2Decision struct {
	Revision                   uint64   `json:"revision"`
	Generation                 uint64   `json:"generation"`
	HeartbeatSequence          uint64   `json:"heartbeat_sequence"`
	DeviceID                   string   `json:"device_id"`
	InstanceID                 string   `json:"instance_id"`
	ReservationState           string   `json:"reservation_state"`
	GPUCount                   int      `json:"gpu_count"`
	AvailableGPUMemoryBytes    uint64   `json:"available_gpu_memory_bytes"`
	MatchesRequirements        bool     `json:"matches_requirements"`
	ExclusionReasons           []string `json:"exclusion_reasons"`
	OwnerDeclarationUnverified bool     `json:"owner_declaration_unverified"`
	DeviceAttributesUnverified bool     `json:"device_attributes_unverified"`
}

// EvaluatePersistedInventoryObservationV2 compares every v2 candidate at the
// caller-supplied fixed time. The v2 observation remains unverified input;
// reservation is an exclusion declaration, not a mutation or authority.
func EvaluatePersistedInventoryObservationV2(
	observation placementinventory.SessionDeviceObservationInventoryV2,
	owner placementowner.Owner,
	requirements placementbase.Requirements,
	evaluatedAtMS int64,
) (PersistedInventoryPlacementV2Evaluation, error) {
	if err := validatePersistedInventoryV2ObservationInput(observation, owner, evaluatedAtMS); err != nil {
		return PersistedInventoryPlacementV2Evaluation{}, err
	}
	if validateRequirements(requirements) != nil {
		return PersistedInventoryPlacementV2Evaluation{}, placementerror.ErrInvalidRequest
	}
	// v2 preserves GPU identity and memory, but deliberately does not claim a
	// GPU runtime. A runtime-specific accelerator request therefore fails closed.
	if requirements.GPU.Runtime != "" {
		return PersistedInventoryPlacementV2Evaluation{}, errors.New("unsupported_persisted_placement_gpu_runtime")
	}

	decisions := make([]PersistedInventoryPlacementV2Decision, 0, len(observation.Devices))
	for _, candidate := range observation.Devices {
		decision := evaluatePersistedInventoryV2Candidate(candidate, requirements, evaluatedAtMS)
		decisions = append(decisions, decision)
	}
	return newPersistedInventoryPlacementV2Evaluation(owner, evaluatedAtMS, decisions), nil
}

// EvaluatePolicyCompleteInventoryObservationV2 evaluates the lifecycle
// observation after joining the explicitly supplied policy registry. The
// lifecycle image still supplies owner, approval, liveness, freshness,
// capacity, GPU, and runtime observations; the policy registry supplies only
// residency, trust, sandbox, and concurrency values that the lifecycle image
// intentionally leaves unknown. Every join is bound by device/Runner IDs and
// revision, generation, and heartbeat counters.
func EvaluatePolicyCompleteInventoryObservationV2(
	observation placementinventory.SessionDeviceObservationInventoryV2,
	policy placementpolicy.PlacementPolicyRegistry,
	owner placementowner.Owner,
	requirements placementbase.Requirements,
	evaluatedAtMS int64,
) (PersistedInventoryPlacementV2Evaluation, error) {
	if err := validatePersistedInventoryV2ObservationInput(observation, owner, evaluatedAtMS); err != nil {
		return PersistedInventoryPlacementV2Evaluation{}, err
	}
	if err := placementpolicy.ValidatePlacementPolicyRegistry(policy); err != nil || policy.Owner != owner {
		return PersistedInventoryPlacementV2Evaluation{}, placementerror.ErrInvalidRequest
	}
	if validateRequirements(requirements) != nil {
		return PersistedInventoryPlacementV2Evaluation{}, placementerror.ErrInvalidRequest
	}
	if requirements.GPU.Runtime != "" {
		return PersistedInventoryPlacementV2Evaluation{}, errors.New("unsupported_policy_placement_gpu_runtime")
	}
	decisions, err := persistedInventoryV2PolicyDecisions(observation, policy, requirements, evaluatedAtMS)
	if err != nil {
		return PersistedInventoryPlacementV2Evaluation{}, err
	}
	return newPersistedInventoryPlacementV2Evaluation(owner, evaluatedAtMS, decisions), nil
}

func validatePersistedInventoryV2ObservationInput(
	observation placementinventory.SessionDeviceObservationInventoryV2,
	owner placementowner.Owner,
	evaluatedAtMS int64,
) error {
	if err := placementinventory.ValidateSessionDeviceObservationInventoryV2(observation); err != nil {
		return err
	}
	if observation.Owner != owner || !(owner).Valid() || evaluatedAtMS <= 0 || evaluatedAtMS > maxSafeIntegerMS {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func persistedInventoryV2PolicyDecisions(
	observation placementinventory.SessionDeviceObservationInventoryV2,
	policy placementpolicy.PlacementPolicyRegistry,
	requirements placementbase.Requirements,
	evaluatedAtMS int64,
) ([]PersistedInventoryPlacementV2Decision, error) {
	byInstance := make(map[string]placementpolicy.PlacementPolicy, len(policy.Policies))
	for _, value := range policy.Policies {
		byInstance[value.InstanceID] = value
	}
	decisions := make([]PersistedInventoryPlacementV2Decision, 0, len(observation.Devices))
	for _, candidate := range observation.Devices {
		value, present := byInstance[candidate.InstanceID]
		if !present || value.DeviceID != candidate.Device.DeviceID ||
			value.Revision != candidate.Revision || value.Generation != candidate.Generation ||
			value.HeartbeatSequence != candidate.HeartbeatSequence {
			return nil, placementpolicy.ErrPlacementPolicyRegistryBinding
		}
		decision := evaluatePersistedInventoryV2CandidateWithPolicy(candidate, requirements, evaluatedAtMS, value)
		decisions = append(decisions, decision)
	}
	if len(byInstance) != len(observation.Devices) {
		return nil, placementpolicy.ErrPlacementPolicyRegistryBinding
	}
	return decisions, nil
}

func newPersistedInventoryPlacementV2Evaluation(
	owner placementowner.Owner,
	evaluatedAtMS int64,
	decisions []PersistedInventoryPlacementV2Decision,
) PersistedInventoryPlacementV2Evaluation {
	sortPersistedInventoryV2Decisions(decisions)
	return PersistedInventoryPlacementV2Evaluation{
		SchemaVersion:          PersistedInventoryPlacementV2SchemaVersion,
		EvaluationMode:         PersistedInventoryPlacementV2EvaluationMode,
		SourceSchemaVersion:    placementinventory.SessionDeviceObservationInventoryV2SchemaVersion,
		Owner:                  owner,
		EvaluatedAtMS:          evaluatedAtMS,
		Notice:                 PersistedInventoryPlacementV2Notice,
		Decisions:              decisions,
		EligibleCandidateCount: eligiblePersistedInventoryV2Count(decisions),
		SelectedDeviceID:       nil,
		SelectedInstanceID:     nil,
		Authority:              placementinventory.PersistedInventoryPlacementBatchAuthority{},
	}
}

func sortPersistedInventoryV2Decisions(decisions []PersistedInventoryPlacementV2Decision) {
	sort.Slice(decisions, func(left, right int) bool {
		if decisions[left].DeviceID == decisions[right].DeviceID {
			return decisions[left].InstanceID < decisions[right].InstanceID
		}
		return decisions[left].DeviceID < decisions[right].DeviceID
	})
}

func eligiblePersistedInventoryV2Count(decisions []PersistedInventoryPlacementV2Decision) int {
	eligible := 0
	for _, decision := range decisions {
		if decision.MatchesRequirements {
			eligible++
		}
	}
	return eligible
}

func evaluatePersistedInventoryV2Candidate(
	candidate placementinventory.SessionPlacementCandidateV2,
	requirements placementbase.Requirements,
	evaluatedAtMS int64,
) PersistedInventoryPlacementV2Decision {
	device := candidate.Device
	return evaluatePersistedInventoryV2CandidateWithPolicy(candidate, requirements, evaluatedAtMS, placementpolicy.PlacementPolicy{
		DeviceID: candidate.Device.DeviceID, InstanceID: candidate.InstanceID,
		DataResidencyZones: device.DataResidencyZones, TrustZone: device.TrustZone,
		SandboxLevels: device.SandboxLevels, ConcurrencyLimit: device.ConcurrencyLimit,
		ActiveConcurrency: device.ActiveConcurrency,
	})
}

func evaluatePersistedInventoryV2CandidateWithPolicy(
	candidate placementinventory.SessionPlacementCandidateV2,
	requirements placementbase.Requirements,
	evaluatedAtMS int64,
	policy placementpolicy.PlacementPolicy,
) PersistedInventoryPlacementV2Decision {
	device := candidate.Device
	reasons := persistedInventoryV2ExclusionReasons(device, requirements, policy, evaluatedAtMS)
	sort.Strings(reasons)
	availableGPUMemoryBytes := uint64(0)
	for _, gpu := range device.GPUs {
		// ValidateSessionDeviceObservationInventoryV2 already guarantees this
		// checked sum. Keep the evaluator defensive so a future caller cannot
		// silently wrap the cross-client JSON-safe aggregate.
		availableGPUMemoryBytes, _ = addSafeGPUBytes(availableGPUMemoryBytes, gpu.AvailableMemoryBytes)
	}
	return PersistedInventoryPlacementV2Decision{
		Revision:                   candidate.Revision,
		Generation:                 candidate.Generation,
		HeartbeatSequence:          candidate.HeartbeatSequence,
		DeviceID:                   device.DeviceID,
		InstanceID:                 candidate.InstanceID,
		ReservationState:           device.ReservationState,
		GPUCount:                   len(device.GPUs),
		AvailableGPUMemoryBytes:    availableGPUMemoryBytes,
		MatchesRequirements:        len(reasons) == 0,
		ExclusionReasons:           reasons,
		OwnerDeclarationUnverified: true,
		DeviceAttributesUnverified: true,
	}
}

func persistedInventoryV2ExclusionReasons(
	device placementinventory.DeviceV2,
	requirements placementbase.Requirements,
	policy placementpolicy.PlacementPolicy,
	evaluatedAtMS int64,
) []string {
	reasons := make([]string, 0, 12)
	reasons = appendPersistedInventoryV2DeviceReasons(reasons, device, evaluatedAtMS)
	reasons = appendPersistedInventoryV2RequirementReasons(reasons, device, requirements)
	return appendPersistedInventoryV2PolicyReasons(reasons, policy, requirements)
}

func appendPersistedInventoryV2DeviceReasons(reasons []string, device placementinventory.DeviceV2, evaluatedAtMS int64) []string {
	if device.ApprovalState == "pending" {
		reasons = append(reasons, "approval_pending")
	} else if device.ApprovalState == "revoked" {
		reasons = append(reasons, "device_revoked")
	}
	if device.CordonState == "cordoned" {
		reasons = append(reasons, "device_cordoned")
	}
	if device.Liveness == "offline" {
		reasons = append(reasons, "declared_offline")
	}
	if device.SnapshotObservedAtMS > evaluatedAtMS {
		reasons = append(reasons, "snapshot_declared_from_future")
	} else if evaluatedAtMS-device.SnapshotObservedAtMS > placementinventory.PersistedInventoryPlacementStaleAfterMS {
		reasons = append(reasons, "snapshot_stale")
	}
	if device.LeaseExpiresAtMS <= evaluatedAtMS {
		reasons = append(reasons, "declared_lease_expired")
	}
	if device.ReservationState == "reserved" {
		reasons = append(reasons, "device_reserved")
	}
	return reasons
}

func appendPersistedInventoryV2RequirementReasons(reasons []string, device placementinventory.DeviceV2, requirements placementbase.Requirements) []string {
	if device.OS != requirements.OS {
		reasons = append(reasons, "os_mismatch")
	}
	if device.Architecture != requirements.Architecture {
		reasons = append(reasons, "architecture_mismatch")
	}
	if device.AvailableCPUCores < requirements.MinCPUCores {
		reasons = append(reasons, "cpu_cores_insufficient")
	}
	if device.AvailableMemoryBytes < requirements.MinMemoryBytes {
		reasons = append(reasons, "memory_insufficient")
	}
	if device.AvailableStorage < requirements.MinStorageBytes {
		reasons = append(reasons, "storage_insufficient")
	}
	if !contains(device.Runtimes, requirements.Runtime) {
		reasons = append(reasons, "runtime_missing")
	}
	if requirements.GPU.Required {
		if len(device.GPUs) == 0 {
			reasons = append(reasons, "gpu_missing")
		} else if !persistedInventoryV2GPUMemorySufficient(device.GPUs, requirements.GPU.MinMemoryBytes) {
			reasons = append(reasons, "gpu_memory_insufficient")
		}
	}
	return reasons
}

func persistedInventoryV2GPUMemorySufficient(gpus []placementinventory.GPUDeclarationV2, minMemoryBytes uint64) bool {
	for _, gpu := range gpus {
		if gpu.AvailableMemoryBytes >= minMemoryBytes {
			return true
		}
	}
	return false
}

func appendPersistedInventoryV2PolicyReasons(reasons []string, policy placementpolicy.PlacementPolicy, requirements placementbase.Requirements) []string {
	if !intersects(requirements.DataResidencyZones, policy.DataResidencyZones) {
		reasons = append(reasons, "data_residency_zone_mismatch")
	}
	if policy.TrustZone == "unknown" {
		reasons = append(reasons, "trust_zone_unconfirmed")
	} else if trustRankValue(policy.TrustZone) < trustRankValue(requirements.MinimumTrustZone) {
		reasons = append(reasons, "trust_zone_below_minimum")
	}
	if !sandboxFloorMet(requirements.SandboxFloor, policy.SandboxLevels) {
		reasons = append(reasons, "sandbox_floor_unmet")
	}
	if policy.ActiveConcurrency > policy.ConcurrencyLimit ||
		requirements.ConcurrencySlots > policy.ConcurrencyLimit-policy.ActiveConcurrency {
		reasons = append(reasons, "concurrency_capacity_insufficient")
	}
	return reasons
}

func trustRankValue(value string) int {
	switch value {
	case "untrusted":
		return 0
	case "low":
		return 1
	case "standard":
		return 2
	case "high":
		return 3
	case "restricted":
		return 4
	default:
		return -1
	}
}
