package planningownergraphsnapshot

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// Decode accepts only the unique canonical envelope that fully reconstructs
// from both embedded exact upstream productions.
func Decode(raw []byte) (*Production, error) {
	if err := validateJSONShape(raw, maxEnvelopeBytes); err != nil {
		return nil, fmt.Errorf("owner graph envelope shape: %w", err)
	}
	value, err := decodeEnvelopeValue(raw)
	if err != nil {
		return nil, err
	}
	if value.APIVersion != envelopeVersion || value.Canonicalization != canonicalization ||
		value.Request.APIVersion != requestVersion ||
		value.Request.ProjectorProfileID != profileID || value.Snapshot.APIVersion != snapshotVersion ||
		value.Snapshot.ProfileID != profileID {
		return nil, fmt.Errorf("unsupported_profile: owner graph version or profile is unsupported")
	}
	production, err := Project(value.Request)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(production.JSON(), raw) {
		return nil, fmt.Errorf("owner graph envelope does not exactly reconstruct")
	}
	return production, nil
}

// Validate rechecks an opaque production through the exact decoder.
func Validate(value *Production) error {
	if value == nil || len(value.envelopeJSON) == 0 {
		return fmt.Errorf("owner graph production is absent")
	}
	decoded, err := Decode(value.envelopeJSON)
	if err != nil || !bytes.Equal(decoded.JSON(), value.envelopeJSON) {
		return fmt.Errorf("owner graph production integrity rejected")
	}
	return nil
}

func decodeEnvelopeValue(raw []byte) (Envelope, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var value Envelope
	if err := decoder.Decode(&value); err != nil {
		return Envelope{}, fmt.Errorf("decode owner graph envelope: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return Envelope{}, fmt.Errorf("owner graph envelope has trailing data")
	}
	encoded, err := canonicalJSON(value, maxEnvelopeBytes)
	if err != nil || !bytes.Equal(encoded, raw) {
		return Envelope{}, fmt.Errorf("owner graph envelope is not exact canonical JSON")
	}
	return value, nil
}
