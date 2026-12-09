package planningownergraphsnapshot

func sealEnvelope(
	request Request, snapshot Snapshot, requestJSON, snapshotJSON []byte,
) (*Production, error) {
	value := Envelope{
		APIVersion: envelopeVersion, Canonicalization: canonicalization,
		Request: request, Snapshot: snapshot,
	}
	digest, err := digestValueWithin(envelopeDomain, value, maxEnvelopeBytes)
	if err != nil {
		return nil, err
	}
	value.EnvelopeSHA256 = digest
	encoded, err := canonicalJSON(value, maxEnvelopeBytes)
	if err != nil {
		return nil, err
	}
	return &Production{
		envelope: value, envelopeJSON: encoded,
		requestJSON:  append([]byte(nil), requestJSON...),
		snapshotJSON: append([]byte(nil), snapshotJSON...),
	}, nil
}
