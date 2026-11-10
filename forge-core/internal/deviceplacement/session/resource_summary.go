package session

import (
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"sort"
)

// DeviceResourceSummarySchemaVersion identifies a pure, read-only aggregate
// of caller-supplied inventory and session-placement declarations. It does
// not establish inventory authority or select a target.
const DeviceResourceSummarySchemaVersion = "forge.device-resource-summary/v1"

const deviceResourceSummaryNotice = "Every owner, instance, resource, placement, and eligibility value is an unverified caller declaration. This read-only summary aggregates declarations, selects no target, and grants no execution authority."

// DeviceResourceSummaryRequest combines one inventory declaration set with its
// already observed session-placement declaration. Both inputs are values; the
// observer has no clock, storage, transport, or execution capability.
type DeviceResourceSummaryRequest struct {
	Owner     placementowner.Owner
	Inventory []SessionPlacementCandidate
	Placement SessionPlacementObservation
}

// DeviceResourceSummary is a deterministic aggregate across declared devices
// and Runner instances. Resource totals are sums of available declarations;
// eligible counts come from placement decisions and are not target selection.
type DeviceResourceSummary struct {
	SchemaVersion                   string                    `json:"schema_version"`
	EvaluationMode                  string                    `json:"evaluation_mode"`
	Owner                           placementowner.Owner      `json:"owner"`
	ConversationID                  string                    `json:"conversation_id"`
	RunID                           string                    `json:"run_id"`
	EvaluatedAtMS                   int64                     `json:"evaluated_at_ms"`
	OwnerDeclarationUnverified      bool                      `json:"owner_declaration_unverified"`
	InventoryDeclarationsUnverified bool                      `json:"inventory_declarations_unverified"`
	PlacementDeclarationUnverified  bool                      `json:"placement_declaration_unverified"`
	Notice                          string                    `json:"notice"`
	DeviceCount                     int                       `json:"device_count"`
	RunnerInstanceCount             int                       `json:"runner_instance_count"`
	AvailableCPUCores               uint64                    `json:"available_cpu_cores"`
	AvailableMemoryBytes            uint64                    `json:"available_memory_bytes"`
	AvailableStorageBytes           uint64                    `json:"available_storage_bytes"`
	AvailableGPUCount               int                       `json:"available_gpu_count"`
	AvailableGPUMemoryBytes         uint64                    `json:"available_gpu_memory_bytes"`
	EligibleDeviceCount             int                       `json:"eligible_device_count"`
	EligibleInstanceCount           int                       `json:"eligible_instance_count"`
	SelectedDeviceID                *string                   `json:"selected_device_id"`
	SelectedInstanceID              *string                   `json:"selected_instance_id"`
	Authority                       SessionPlacementAuthority `json:"authority"`
}

// ObserveDeviceResourceSummary aggregates one complete inventory declaration
// set with the matching session-placement observation. It sorts declarations
// before folding them and never selects, reserves, authorizes, or dispatches.
func ObserveDeviceResourceSummary(input DeviceResourceSummaryRequest) (DeviceResourceSummary, error) {
	if !(input.Owner).Valid() || len(input.Inventory) > maxDevices ||
		!validSummaryPlacement(input.Placement, input.Owner) ||
		input.Placement.EvaluatedAtMS > maxSafeIntegerMS {
		return DeviceResourceSummary{}, placementerror.ErrInvalidRequest
	}

	byDevice, err := resourceSummaryInventoryIndex(input)
	if err != nil {
		return DeviceResourceSummary{}, err
	}
	if len(input.Placement.Decisions) != len(input.Inventory) {
		return DeviceResourceSummary{}, placementerror.ErrInvalidRequest
	}

	eligibleDevices, eligibleInstances, err := resourceSummaryEligibility(input.Placement.Decisions, byDevice)
	if err != nil {
		return DeviceResourceSummary{}, err
	}
	totals, err := resourceSummaryTotalsFor(input.Inventory)
	if err != nil {
		return DeviceResourceSummary{}, err
	}
	return newDeviceResourceSummary(input, eligibleDevices, eligibleInstances, totals), nil
}

func resourceSummaryInventoryIndex(input DeviceResourceSummaryRequest) (map[string]SessionPlacementCandidate, error) {
	byDevice := make(map[string]SessionPlacementCandidate, len(input.Inventory))
	byInstance := make(map[string]struct{}, len(input.Inventory))
	for _, candidate := range input.Inventory {
		if !validSessionIdentifier(candidate.InstanceID) || !validDeviceDeclaration(candidate.Device) ||
			candidate.Device.Owner != input.Owner {
			return nil, placementerror.ErrInvalidRequest
		}
		if _, exists := byDevice[candidate.Device.DeviceID]; exists {
			return nil, placementerror.ErrInvalidRequest
		}
		if _, exists := byInstance[candidate.InstanceID]; exists {
			return nil, placementerror.ErrInvalidRequest
		}
		byDevice[candidate.Device.DeviceID] = candidate
		byInstance[candidate.InstanceID] = struct{}{}
	}
	return byDevice, nil
}

func resourceSummaryEligibility(
	placementDecisions []SessionPlacementDecision,
	byDevice map[string]SessionPlacementCandidate,
) (int, int, error) {
	decisions := append([]SessionPlacementDecision(nil), placementDecisions...)
	sort.Slice(decisions, func(left, right int) bool {
		if decisions[left].DeviceID != decisions[right].DeviceID {
			return decisions[left].DeviceID < decisions[right].DeviceID
		}
		return decisions[left].InstanceID < decisions[right].InstanceID
	})
	seenDevices := make(map[string]struct{}, len(decisions))
	seenInstances := make(map[string]struct{}, len(decisions))
	eligibleDevices := 0
	eligibleInstances := 0
	for _, decision := range decisions {
		if !validSessionIdentifier(decision.DeviceID) || !validSessionIdentifier(decision.InstanceID) {
			return 0, 0, placementerror.ErrInvalidRequest
		}
		if _, exists := seenDevices[decision.DeviceID]; exists {
			return 0, 0, placementerror.ErrInvalidRequest
		}
		if _, exists := seenInstances[decision.InstanceID]; exists {
			return 0, 0, placementerror.ErrInvalidRequest
		}
		candidate, exists := byDevice[decision.DeviceID]
		if !exists || candidate.InstanceID != decision.InstanceID {
			return 0, 0, placementerror.ErrInvalidRequest
		}
		seenDevices[decision.DeviceID] = struct{}{}
		seenInstances[decision.InstanceID] = struct{}{}
		if decision.MatchesRequirements {
			eligibleDevices++
			eligibleInstances++
		}
	}
	return eligibleDevices, eligibleInstances, nil
}

type resourceSummaryTotals struct {
	cpuCores       uint64
	memoryBytes    uint64
	storageBytes   uint64
	gpuCount       int
	gpuMemoryBytes uint64
}

func resourceSummaryTotalsFor(inventory []SessionPlacementCandidate) (resourceSummaryTotals, error) {
	totals := resourceSummaryTotals{}
	for _, candidate := range inventory {
		device := candidate.Device
		var ok bool
		if totals.cpuCores, ok = addUint64(totals.cpuCores, uint64(device.AvailableCPUCores)); !ok {
			return resourceSummaryTotals{}, placementerror.ErrInvalidRequest
		}
		if totals.memoryBytes, ok = addUint64(totals.memoryBytes, device.AvailableMemoryBytes); !ok {
			return resourceSummaryTotals{}, placementerror.ErrInvalidRequest
		}
		if totals.storageBytes, ok = addUint64(totals.storageBytes, device.AvailableStorage); !ok {
			return resourceSummaryTotals{}, placementerror.ErrInvalidRequest
		}
		if device.GPU.Present {
			totals.gpuCount++
			if totals.gpuMemoryBytes, ok = addUint64(totals.gpuMemoryBytes, device.GPU.MemoryBytes); !ok {
				return resourceSummaryTotals{}, placementerror.ErrInvalidRequest
			}
		}
	}
	return totals, nil
}

func newDeviceResourceSummary(
	input DeviceResourceSummaryRequest,
	eligibleDevices int,
	eligibleInstances int,
	totals resourceSummaryTotals,
) DeviceResourceSummary {
	count := len(input.Inventory)
	return DeviceResourceSummary{
		SchemaVersion:                   DeviceResourceSummarySchemaVersion,
		EvaluationMode:                  placementbase.EvaluationMode,
		Owner:                           input.Owner,
		ConversationID:                  input.Placement.ConversationID,
		RunID:                           input.Placement.RunID,
		EvaluatedAtMS:                   input.Placement.EvaluatedAtMS,
		OwnerDeclarationUnverified:      true,
		InventoryDeclarationsUnverified: true,
		PlacementDeclarationUnverified:  true,
		Notice:                          deviceResourceSummaryNotice,
		DeviceCount:                     count,
		RunnerInstanceCount:             count,
		AvailableCPUCores:               totals.cpuCores,
		AvailableMemoryBytes:            totals.memoryBytes,
		AvailableStorageBytes:           totals.storageBytes,
		AvailableGPUCount:               totals.gpuCount,
		AvailableGPUMemoryBytes:         totals.gpuMemoryBytes,
		EligibleDeviceCount:             eligibleDevices,
		EligibleInstanceCount:           eligibleInstances,
		SelectedDeviceID:                nil,
		SelectedInstanceID:              nil,
		Authority:                       SessionPlacementAuthority{},
	}
}

func validSummaryPlacement(observation SessionPlacementObservation, owner placementowner.Owner) bool {
	return observation.SchemaVersion == SessionPlacementObservationSchemaVersion &&
		observation.EvaluationMode == placementbase.EvaluationMode && observation.Owner == owner &&
		validSessionIdentifier(observation.ConversationID) && validSessionIdentifier(observation.RunID) &&
		observation.EvaluatedAtMS > 0 && observation.EvaluatedAtMS <= maxSafeIntegerMS &&
		observation.OwnerDeclarationUnverified && observation.DeviceAttributesUnverified &&
		observation.SelectedDeviceID == nil && observation.SelectedInstanceID == nil &&
		observation.Authority == (SessionPlacementAuthority{})
}

func addUint64(left, right uint64) (uint64, bool) {
	max := uint64(maxSafeIntegerMS)
	if left > max || right > max-left {
		return 0, false
	}
	return left + right, true
}
