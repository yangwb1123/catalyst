package session

import (
	"bytes"
	"encoding/json"
	placementbase "forgeos/forge-core/internal/deviceplacement"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
	"strings"
)

// Frozen pure validation predicates mirrored at this capability boundary.
// Value types and wire vocabularies retain a single owning package.

func requiredRequestObjectShape(root map[string]json.RawMessage) bool {
	if root == nil || !hasFields(root,
		"schema_version", "evaluated_at_ms", "owner", "max_snapshot_age_ms", "requirements", "devices") {
		return false
	}
	owner, okOwner := objectField(root, "owner")
	requirements, okRequirements := objectField(root, "requirements")
	devices, okDevices := arrayField(root, "devices")
	return okOwner && hasFields(owner, "issuer", "subject", "tenant_id") && okRequirements &&
		requiredRequirementsShape(requirements) && okDevices && requiredDeviceShapes(devices)
}

func requiredRequirementsShape(raw map[string]json.RawMessage) bool {
	if !hasFields(raw, "os", "architecture", "min_cpu_cores", "min_memory_bytes", "min_storage_bytes",
		"runtime", "gpu", "data_residency_zones", "minimum_trust_zone", "sandbox_floor", "concurrency_slots") {
		return false
	}
	gpu, ok := objectField(raw, "gpu")
	return ok && hasFields(gpu, "required", "min_memory_bytes", "runtime")
}

func validDeviceDeclaration(value placementbase.Device) bool {
	return validDeviceID(value.DeviceID) && (value.Owner).Valid() && validApproval(value.ApprovalState) &&
		validCordonState(value.CordonState) && validLiveness(value.Liveness) && value.SnapshotObservedAtMS >= 0 &&
		value.SnapshotObservedAtMS <= maxSafeIntegerMS && value.LeaseExpiresAtMS >= 0 &&
		value.LeaseExpiresAtMS <= maxSafeIntegerMS && validToken(value.OS) && validToken(value.Architecture) &&
		value.AvailableMemoryBytes <= uint64(maxSafeIntegerMS) && value.AvailableStorage <= uint64(maxSafeIntegerMS) &&
		validUniqueTokens(value.Runtimes, maxArrayItems, validToken) && validGPUDeclaration(value.GPU) &&
		validUniqueTokens(value.DataResidencyZones, maxArrayItems, validZone) &&
		validDeviceTrustZone(value.TrustZone) && validUniqueTokens(value.SandboxLevels, maxArrayItems, validSandboxLevel)
}

func requiredDeviceShapes(devices []json.RawMessage) bool {
	for _, encoded := range devices {
		var device map[string]json.RawMessage
		if json.Unmarshal(encoded, &device) != nil || !requiredDeviceObjectShape(device) {
			return false
		}
	}
	return true
}

func requiredDeviceObjectShape(device map[string]json.RawMessage) bool {
	if device == nil || !hasFields(device,
		"device_id", "owner", "approval_state", "cordon_state", "liveness", "snapshot_observed_at_ms",
		"lease_expires_at_ms", "os", "architecture", "available_cpu_cores", "available_memory_bytes",
		"available_storage_bytes", "runtimes", "gpu", "data_residency_zones", "trust_zone", "sandbox_levels",
		"concurrency_limit", "active_concurrency") {
		return false
	}
	owner, okOwner := objectField(device, "owner")
	gpu, okGPU := objectField(device, "gpu")
	return okOwner && hasFields(owner, "issuer", "subject", "tenant_id") &&
		okGPU && hasFields(gpu, "present", "memory_bytes", "runtime")
}

func validGPUDeclaration(value placementbase.GPUDeclaration) bool {
	if value.Present {
		return value.MemoryBytes <= uint64(maxSafeIntegerMS) && (value.Runtime == "" || validToken(value.Runtime))
	}
	return value.MemoryBytes == 0 && value.Runtime == ""
}

func hasFields(object map[string]json.RawMessage, names ...string) bool {
	for _, name := range names {
		if _, exists := object[name]; !exists {
			return false
		}
	}
	return true
}

func validDeviceID(value string) bool {
	if len(value) == 0 || len(value) > maxTokenBytes {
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

func objectField(object map[string]json.RawMessage, name string) (map[string]json.RawMessage, bool) {
	var value map[string]json.RawMessage
	err := json.Unmarshal(object[name], &value)
	return value, err == nil && value != nil
}

func arrayField(object map[string]json.RawMessage, name string) ([]json.RawMessage, bool) {
	var value []json.RawMessage
	err := json.Unmarshal(object[name], &value)
	return value, err == nil && value != nil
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

func rejectDuplicateFields(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := scanValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return placementerror.ErrInvalidRequest
	}
	return nil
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

func scanValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	if depth > maxJSONDepth {
		return placementerror.ErrInvalidRequest
	}
	if delimiter == '{' {
		return scanObject(decoder, depth)
	}
	if delimiter == '[' {
		return scanArray(decoder, depth)
	}
	return placementerror.ErrInvalidRequest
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

func rejectNullValues(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := scanNonNullValue(decoder, 1); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return placementerror.ErrInvalidRequest
	}
	return nil
}

func validTrustZone(value string) bool {
	switch value {
	case "untrusted", "low", "standard", "high", "restricted":
		return true
	default:
		return false
	}
}

func scanNonNullValue(decoder *json.Decoder, depth int) error {
	token, err := decoder.Token()
	if err != nil || token == nil {
		return placementerror.ErrInvalidRequest
	}
	delimiter, compound := token.(json.Delim)
	if !compound {
		return nil
	}
	if depth > maxJSONDepth {
		return placementerror.ErrInvalidRequest
	}
	switch delimiter {
	case '{':
		for decoder.More() {
			if _, err := decoder.Token(); err != nil {
				return placementerror.ErrInvalidRequest
			}
			if err := scanNonNullValue(decoder, depth+1); err != nil {
				return err
			}
		}
		return consumeClosingDelimiter(decoder, '}')
	case '[':
		for decoder.More() {
			if err := scanNonNullValue(decoder, depth+1); err != nil {
				return err
			}
		}
		return consumeClosingDelimiter(decoder, ']')
	default:
		return placementerror.ErrInvalidRequest
	}
}

func validDeviceTrustZone(value string) bool {
	return validTrustZone(value) || value == "unknown"
}

func validSandboxLevel(value string) bool {
	switch value {
	case "process", "container", "microvm":
		return true
	default:
		return false
	}
}

func validApproval(value string) bool {
	switch value {
	case "approved", "pending", "revoked", "unknown":
		return true
	default:
		return false
	}
}

func validCordonState(value string) bool {
	switch value {
	case "clear", "cordoned", "unknown":
		return true
	default:
		return false
	}
}

func validLiveness(value string) bool {
	switch value {
	case "online", "offline", "unknown":
		return true
	default:
		return false
	}
}

func scanObject(decoder *json.Decoder, depth int) error {
	seen := make(map[string]struct{})
	for decoder.More() {
		token, err := decoder.Token()
		key, valid := token.(string)
		if err != nil || !valid {
			return placementerror.ErrInvalidRequest
		}
		if _, exists := seen[key]; exists {
			return placementerror.ErrInvalidRequest
		}
		seen[key] = struct{}{}
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, '}')
}

func scanArray(decoder *json.Decoder, depth int) error {
	for decoder.More() {
		if err := scanValue(decoder, depth+1); err != nil {
			return err
		}
	}
	return consumeClosingDelimiter(decoder, ']')
}

func consumeClosingDelimiter(decoder *json.Decoder, expected json.Delim) error {
	token, err := decoder.Token()
	if err != nil || token != expected {
		return placementerror.ErrInvalidRequest
	}
	return nil
}
