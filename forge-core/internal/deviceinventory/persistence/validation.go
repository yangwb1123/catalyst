package persistence

import (
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func valid(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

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
