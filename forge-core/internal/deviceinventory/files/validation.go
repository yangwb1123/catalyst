package files

import (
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
