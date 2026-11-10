package attempt

import (
	"sort"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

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

func samePreflightStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func validDispatchAttemptState(value string) bool {
	switch value {
	case "requested", "accepted", "starting", "running", "interrupted", "completed", "failed", "uncertain":
		return true
	default:
		return false
	}
}

func dispatchableAttemptState(value string) bool {
	switch value {
	case "accepted", "starting", "running":
		return true
	default:
		return false
	}
}

func sortedUniqueStrings(values []string) []string {
	copy := append([]string{}, values...)
	sort.Strings(copy)
	if len(copy) < 2 {
		return copy
	}
	result := copy[:1]
	for _, value := range copy[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}
	return result
}
