package registry

import (
	"forgeos/forge-core/internal/deviceapproval"
	"forgeos/forge-core/internal/devicecredential"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

const (
	persistedLifecycleRegistryFileSchema  = "forge.device-enrollment-heartbeat-lifecycle-file-set/v1"
	maxPersistedLifecycleRegistryFileSize = 2 << 20
	maxPersistedLifecycleRegistryStates   = 128
)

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

// validateApprovalCandidate keeps the owner/device binding of an approval
// plan explicit while leaving the live DeviceBinding immutable.  The pointer
// is intentionally optional so existing lifecycle v1 images remain byte and
// behavior compatible.  A candidate is a value plan only; it does not grant
// device, inventory, credential, or execution authority.
func validateApprovalCandidate(
	candidate *deviceapproval.State,
	owner deviceidentity.Owner,
	device deviceidentity.DeviceBinding,
) error {
	if candidate == nil {
		return nil
	}
	if err := candidate.Validate(); err != nil || candidate.Owner != owner || candidate.DeviceID != device.DeviceID {
		return inventorylifecycle.ErrLifecycleInvalidState
	}
	return nil
}

func cloneApprovalCandidate(candidate *deviceapproval.State) *deviceapproval.State {
	if candidate == nil {
		return nil
	}
	copy := *candidate
	return &copy
}

// validateCredentialCandidate keeps the owner/device binding of a credential
// metadata plan explicit. Credential material is absent from this value and
// the candidate never changes the live DeviceBinding.
func validateCredentialCandidate(
	candidate *devicecredential.State,
	owner deviceidentity.Owner,
	device deviceidentity.DeviceBinding,
) error {
	if candidate == nil {
		return nil
	}
	if err := candidate.Validate(); err != nil || candidate.Owner != owner || candidate.DeviceID != device.DeviceID {
		return inventorylifecycle.ErrLifecycleInvalidState
	}
	return nil
}

func cloneCredentialCandidate(candidate *devicecredential.State) *devicecredential.State {
	if candidate == nil {
		return nil
	}
	copy := *candidate
	return &copy
}

// validateChallengeCandidate keeps one issued challenge as a value-only
// candidate attached to the already owner/device-bound lifecycle image. The
// enclosing state supplies the owner and device scope; this value validates
// only the challenge shape and expiry window.
func validateChallengeCandidate(candidate *deviceidentity.Challenge) error {
	if candidate == nil {
		return nil
	}
	if err := candidate.Validate(); err != nil {
		return inventorylifecycle.ErrLifecycleInvalidState
	}
	return nil
}

func cloneChallengeCandidate(candidate *deviceidentity.Challenge) *deviceidentity.Challenge {
	if candidate == nil {
		return nil
	}
	copy := *candidate
	return &copy
}

func validLifecycleOwner(owner deviceidentity.Owner) bool {
	return validSnapshotOwner(lifecycleSnapshotOwner(owner))
}

func validLifecycleDevice(device deviceidentity.DeviceBinding, owner deviceidentity.Owner) bool {
	if device.DeviceID == "" || device.KeyID == "" ||
		device.PublicKeySHA256 == "" || device.Owner != owner ||
		!validSnapshotIdentifier(device.DeviceID) || !validSnapshotIdentifier(device.KeyID) ||
		!validLifecycleDigest(device.PublicKeySHA256) {
		return false
	}
	if device.ApprovalState != "pending" && device.ApprovalState != "approved" && device.ApprovalState != "revoked" {
		return false
	}
	return device.CredentialState == "active" || device.CredentialState == "expired" || device.CredentialState == "revoked"
}

func lifecycleSnapshotOwner(owner deviceidentity.Owner) inventorysnapshot.SnapshotOwner {
	return inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}
}

func validLifecycleDigest(value string) bool {
	return len(value) == deviceidentity.DigestHexBytes && strings.Trim(value, "0123456789abcdef") == ""
}

func sortLifecycleRegistryStates(states []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState) {
	sort.Slice(states, func(left, right int) bool {
		if states[left].Device.DeviceID != states[right].Device.DeviceID {
			return states[left].Device.DeviceID < states[right].Device.DeviceID
		}
		return states[left].Heartbeat.Instance.InstanceID < states[right].Heartbeat.Instance.InstanceID
	})
}
