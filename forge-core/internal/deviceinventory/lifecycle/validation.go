package lifecycle

import (
	"forgeos/forge-core/internal/deviceheartbeat"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func validSnapshotOwner(value inventorysnapshot.SnapshotOwner) bool {
	return validSnapshotOwnerPart(value.Issuer) && validSnapshotOwnerPart(value.Subject) && validSnapshotOwnerPart(value.TenantID)
}

func validSnapshotOwnerPart(value string) bool {
	return utf8.ValidString(value) && value != "" && len(value) <= inventorysnapshot.MaxSnapshotOwnerBytes &&
		strings.TrimSpace(value) == value && !strings.ContainsFunc(value, unicode.IsControl)
}

func validSnapshotIdentifier(value string) bool {
	if len(value) == 0 || len(value) > inventorysnapshot.MaxSnapshotIdentifier {
		return false
	}
	for index, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' ||
			index > 0 && (char == '.' || char == '_' || char == ':' || char == '-')) {
			return false
		}
	}
	return true
}

func capabilitySnapshotsEqual(left, right deviceheartbeat.CapabilitySnapshot) bool {
	if left.OperatingSystem != right.OperatingSystem || left.Architecture != right.Architecture ||
		left.CPUCores != right.CPUCores || left.AvailableCPUCores != right.AvailableCPUCores ||
		left.MemoryBytes != right.MemoryBytes || left.AvailableMemoryBytes != right.AvailableMemoryBytes ||
		left.StorageBytes != right.StorageBytes || left.AvailableStorageBytes != right.AvailableStorageBytes ||
		len(left.GPUs) != len(right.GPUs) || len(left.Runtimes) != len(right.Runtimes) {
		return false
	}
	for index := range left.GPUs {
		if left.GPUs[index] != right.GPUs[index] {
			return false
		}
	}
	for index := range left.Runtimes {
		if left.Runtimes[index] != right.Runtimes[index] {
			return false
		}
	}
	return true
}
