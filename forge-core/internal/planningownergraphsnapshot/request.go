package planningownergraphsnapshot

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"unicode/utf8"
)

// BuildRequest validates both exact upstream productions and freezes their
// deterministic join. It performs no repository, clock, environment, or network read.
func BuildRequest(ownershipProjection, projectSnapshotProduction []byte) (Request, error) {
	inputs, err := decodeInputs(ownershipProjection, projectSnapshotProduction)
	if err != nil {
		return Request{}, err
	}
	value, _, err := buildRequest(inputs)
	return value, err
}

func buildRequest(inputs joinedInputs) (Request, []byte, error) {
	project := inputs.project.envelope
	value := Request{
		APIVersion: requestVersion, Canonicalization: canonicalization,
		OwnershipProjectionBase64URL:          base64.RawURLEncoding.EncodeToString(inputs.ownership.raw),
		OwnershipProjectionSHA256:             inputs.ownership.document.ProjectionSHA256,
		ProjectID:                             project.Request.ProjectID,
		ProjectSourceSnapshotEnvelopeSHA256:   project.EnvelopeSHA256,
		ProjectSourceSnapshotProductionBase64: base64.RawURLEncoding.EncodeToString(inputs.project.raw),
		ProjectorProfileID:                    profileID, RunID: project.Request.RunID,
	}
	if len(value.OwnershipProjectionBase64URL) > maxOwnershipBase64Bytes ||
		len(value.ProjectSourceSnapshotProductionBase64) > maxProjectBase64Bytes {
		return Request{}, nil, fmt.Errorf("embedded upstream Base64URL exceeds bounds")
	}
	digest, err := digestValueWithin(requestDomain, value, maxRequestBytes)
	if err != nil {
		return Request{}, nil, err
	}
	value.RequestSHA256 = digest
	encoded, err := canonicalJSON(value, maxRequestBytes)
	return value, encoded, err
}

func decodeRequestInputs(value Request) (joinedInputs, []byte, error) {
	encoded, err := canonicalJSON(value, maxRequestBytes)
	if err != nil {
		return joinedInputs{}, nil, err
	}
	if value.APIVersion != requestVersion || value.Canonicalization != canonicalization ||
		value.ProjectorProfileID != profileID || !validIdentifier(value.ProjectID) ||
		!validIdentifier(value.RunID) {
		return joinedInputs{}, nil, fmt.Errorf("projection request fixed fields are invalid")
	}
	ownership, err := decodeEmbeddedBase64(value.OwnershipProjectionBase64URL, maxOwnershipBytes)
	if err != nil {
		return joinedInputs{}, nil, fmt.Errorf("embedded ownership projection: %w", err)
	}
	project, err := decodeEmbeddedBase64(value.ProjectSourceSnapshotProductionBase64, maxProjectBytes)
	if err != nil {
		return joinedInputs{}, nil, fmt.Errorf("embedded project snapshot: %w", err)
	}
	inputs, err := decodeInputs(ownership, project)
	if err != nil {
		return joinedInputs{}, nil, err
	}
	expected, expectedJSON, err := buildRequest(inputs)
	if err != nil || !bytes.Equal(expectedJSON, encoded) || expected != value {
		return joinedInputs{}, nil, fmt.Errorf("projection request does not exactly reconstruct")
	}
	return inputs, encoded, nil
}

func decodeEmbeddedBase64(value string, maximum int) ([]byte, error) {
	if value == "" {
		return nil, fmt.Errorf("Base64URL is empty")
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) == 0 || len(raw) > maximum ||
		base64.RawURLEncoding.EncodeToString(raw) != value {
		return nil, fmt.Errorf("value is not exact unpadded Base64URL")
	}
	return raw, nil
}

func validIdentifier(value string) bool {
	return value != "" && len([]byte(value)) <= maxIdentifierBytes &&
		utf8.ValidString(value) && !containsForbiddenText(value)
}
