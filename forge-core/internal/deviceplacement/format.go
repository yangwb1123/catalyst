package deviceplacement

import (
	"bytes"
	"encoding/json"
	placementerror "forgeos/forge-core/internal/deviceplacement/validationerror"
	"io"
)

// Marshal emits deterministic compact JSON with stable field order and no LF.
func Marshal(result Result) ([]byte, error) {
	if result.SchemaVersion != ResultSchemaVersion || result.EvaluationMode != EvaluationMode ||
		!result.OwnerDeclarationUnverified || !result.DeviceAttributesUnverified ||
		result.ExecutionAuthorized || result.ReservationCreated || result.DispatchPerformed ||
		result.EvaluatedAtMS <= 0 || result.EvaluatedAtMS > MaxSafeIntegerMS || result.Notice != resultNotice || !(result.Owner).Valid() ||
		len(result.DeviceResults) > MaxDevices {
		return nil, placementerror.ErrInvalidRequest
	}
	if !validOutputDevices(result.DeviceResults) {
		return nil, placementerror.ErrInvalidRequest
	}
	var buffer bytes.Buffer
	encoder := jsonEncoder(&buffer)
	if err := encoder.Encode(result); err != nil || buffer.Len() == 0 || buffer.Len() > MaxRequestBytes {
		return nil, placementerror.ErrInvalidRequest
	}
	encoded := buffer.Bytes()
	if encoded[len(encoded)-1] != '\n' {
		return nil, placementerror.ErrInvalidRequest
	}
	return append([]byte(nil), encoded[:len(encoded)-1]...), nil
}

func jsonEncoder(writer io.Writer) *json.Encoder {
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	return encoder
}

func validOutputDevices(devices []DeviceResult) bool {
	lastID := ""
	for index, device := range devices {
		if !validDeviceID(device.DeviceID) || !device.AttributesUnverified ||
			device.MatchesRequirements != (len(device.ExclusionReasons) == 0) {
			return false
		}
		if index > 0 && device.DeviceID <= lastID {
			return false
		}
		lastID = device.DeviceID
		for reasonIndex, reason := range device.ExclusionReasons {
			if !validToken(reason) || reasonIndex > 0 && device.ExclusionReasons[reasonIndex-1] >= reason {
				return false
			}
		}
	}
	return true
}
