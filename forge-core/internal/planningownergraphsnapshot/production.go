package planningownergraphsnapshot

import "encoding/json"

// JSON returns a defensive copy of the exact compact canonical envelope.
func (value *Production) JSON() []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value.envelopeJSON...)
}

// RequestJSON returns a defensive copy of the embedded canonical request.
func (value *Production) RequestJSON() []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value.requestJSON...)
}

// SnapshotJSON returns a defensive copy of the embedded canonical snapshot.
func (value *Production) SnapshotJSON() []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value.snapshotJSON...)
}

// Envelope returns a fully defensive structured copy.
func (value *Production) Envelope() Envelope {
	if value == nil {
		return Envelope{}
	}
	encoded, err := canonicalJSON(value.envelope, maxEnvelopeBytes)
	if err != nil {
		return Envelope{}
	}
	var result Envelope
	if err := json.Unmarshal(encoded, &result); err != nil {
		return Envelope{}
	}
	return result
}
