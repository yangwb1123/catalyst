package inventorypolicy

import (
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func validateRequirements(value placementbase.Requirements) error {
	if !validToken(value.OS) || !validToken(value.Architecture) || value.MinCPUCores == 0 ||
		value.MinMemoryBytes == 0 || value.MinMemoryBytes > uint64(maxSafeIntegerMS) ||
		value.MinStorageBytes == 0 || value.MinStorageBytes > uint64(maxSafeIntegerMS) ||
		!validToken(value.Runtime) ||
		!validTrustZone(value.MinimumTrustZone) || !validSandboxLevel(value.SandboxFloor) ||
		value.ConcurrencySlots == 0 || len(value.DataResidencyZones) == 0 ||
		!validUniqueTokens(value.DataResidencyZones, maxArrayItems, validZone) ||
		!validGPURequirement(value.GPU) {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func validGPURequirement(value placementbase.GPURequirement) bool {
	if value.Required {
		return value.MinMemoryBytes <= uint64(maxSafeIntegerMS) && (value.Runtime == "" || validToken(value.Runtime))
	}
	return value.MinMemoryBytes == 0 && value.Runtime == ""
}

func validToken(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._:+/-", char)) {
			return false
		}
	}
	return true
}

func validZone(value string) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._-", char)) {
			return false
		}
	}
	return true
}

func validUniqueTokens(values []string, maximum int, valid func(string) bool) bool {
	if len(values) > maximum {
		return false
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if !valid(value) {
			return false
		}
		if _, exists := seen[value]; exists {
			return false
		}
		seen[value] = struct{}{}
	}
	return true
}

func validTrustZone(value string) bool {
	switch value {
	case "untrusted", "low", "standard", "high", "restricted":
		return true
	default:
		return false
	}
}

func validSandboxLevel(value string) bool {
	switch value {
	case "process", "container", "microvm":
		return true
	default:
		return false
	}
}

func sandboxFloorMet(floor string, declared []string) bool {
	minimum, _ := sandboxRank(floor)
	for _, level := range declared {
		actual, _ := sandboxRank(level)
		if actual >= minimum {
			return true
		}
	}
	return false
}

func sandboxRank(value string) (int, bool) {
	switch value {
	case "process":
		return 1, true
	case "container":
		return 2, true
	case "microvm":
		return 3, true
	default:
		return 0, false
	}
}

func contains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func intersects(left, right []string) bool {
	for _, value := range left {
		if contains(right, value) {
			return true
		}
	}
	return false
}

func validSessionIdentifier(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
		return false
	}
	for index, char := range value {
		if index == 0 {
			if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9') {
				return false
			}
			continue
		}
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			strings.ContainsRune("._:+/-", char)) {
			return false
		}
	}
	return true
}

func addSafeGPUBytes(total, available uint64) (uint64, bool) {
	max := uint64(maxSafeIntegerMS)
	if available > max || total > max-available {
		return 0, false
	}
	return total + available, true
}
