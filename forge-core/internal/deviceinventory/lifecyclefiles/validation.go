package lifecyclefiles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"forgeos/forge-core/internal/deviceapproval"
	"forgeos/forge-core/internal/devicecredential"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	inventoryregistry "forgeos/forge-core/internal/deviceinventory/registry"
	inventorysnapshot "forgeos/forge-core/internal/deviceinventory/snapshot"
	"io"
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

func validateLifecycleRegistryMembers(
	states []inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
	owner deviceidentity.Owner,
) error {
	if len(states) > maxPersistedLifecycleRegistryStates {
		return inventoryregistry.ErrLifecycleRegistryCapacityExceeded
	}
	seenDevices := make(map[string]struct{}, len(states))
	seenRunners := make(map[string]struct{}, len(states))
	for index := range states {
		state := states[index]
		if state.Owner != owner {
			return inventoryregistry.ErrLifecycleRegistryOwnerMismatch
		}
		canonical, err := inventorylifecycle.RestorePersistedEnrollmentHeartbeatLifecycle(
			state.Revision,
			state.Owner,
			state.Device,
			state.Heartbeat,
			state.Inventory,
		)
		if err != nil {
			return fmt.Errorf("%w: state %d: %v", inventoryregistry.ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateApprovalCandidate(state.ApprovalCandidate, state.Owner, state.Device); err != nil {
			return fmt.Errorf("%w: state %d: approval candidate: %v", inventoryregistry.ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateCredentialCandidate(state.CredentialCandidate, state.Owner, state.Device); err != nil {
			return fmt.Errorf("%w: state %d: credential candidate: %v", inventoryregistry.ErrLifecycleRegistryInvalidState, index, err)
		}
		if err := validateChallengeCandidate(state.ChallengeCandidate); err != nil {
			return fmt.Errorf("%w: state %d: challenge candidate: %v", inventoryregistry.ErrLifecycleRegistryInvalidState, index, err)
		}
		canonical.ApprovalCandidate = cloneApprovalCandidate(state.ApprovalCandidate)
		canonical.CredentialCandidate = cloneCredentialCandidate(state.CredentialCandidate)
		canonical.ChallengeCandidate = cloneChallengeCandidate(state.ChallengeCandidate)
		states[index] = canonical
		deviceID := canonical.Device.DeviceID
		if _, exists := seenDevices[deviceID]; exists {
			return fmt.Errorf("%w: %s", inventoryregistry.ErrLifecycleRegistryDuplicateDevice, deviceID)
		}
		seenDevices[deviceID] = struct{}{}
		runnerID := canonical.Heartbeat.Instance.InstanceID
		if _, exists := seenRunners[runnerID]; exists {
			return fmt.Errorf("%w: %s", inventoryregistry.ErrLifecycleRegistryDuplicateRunner, runnerID)
		}
		seenRunners[runnerID] = struct{}{}
	}
	return nil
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

// rejectDuplicateJSONKeys catches duplicate keys recursively because
// encoding/json otherwise keeps the last occurrence.  Persisted state must
// have one unambiguous image across process restarts.
func rejectDuplicateJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := walkJSONValue(decoder); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func lifecycleSnapshotOwner(owner deviceidentity.Owner) inventorysnapshot.SnapshotOwner {
	return inventorysnapshot.SnapshotOwner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}
}

func walkJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	switch delimiter := token.(type) {
	case json.Delim:
		switch delimiter {
		case '{':
			seen := map[string]struct{}{}
			for decoder.More() {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				keyString, ok := key.(string)
				if !ok {
					return errors.New("object key is not a string")
				}
				if _, exists := seen[keyString]; exists {
					return fmt.Errorf("duplicate object key %q", keyString)
				}
				seen[keyString] = struct{}{}
				if err := walkJSONValue(decoder); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		case '[':
			for decoder.More() {
				if err := walkJSONValue(decoder); err != nil {
					return err
				}
			}
			_, err := decoder.Token()
			return err
		default:
			return fmt.Errorf("unexpected delimiter %q", delimiter)
		}
	default:
		return nil
	}
}
