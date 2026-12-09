package proposalboundgrantrequestcontract

import "fmt"

// RequestDigest returns the domain-separated identity after blanking only the request identity.
func RequestDigest(value *Request) (string, error) {
	if value == nil {
		return "", fmt.Errorf("proposal-bound request is nil")
	}
	blank := *value
	blank.RequestID, blank.RequestSHA256 = "", ""
	if err := validateRequestLocal(&blank, true); err != nil {
		return "", err
	}
	raw, err := canonicalBytes(&blank, maxRequestBytes)
	if err != nil {
		return "", err
	}
	return domainDigest(requestDomain, raw), nil
}

// ValidateRequest validates the exact request shape and its canonical identity.
func ValidateRequest(value *Request) error {
	if err := validateRequestLocal(value, false); err != nil {
		return err
	}
	digest, err := RequestDigest(value)
	if err != nil {
		return err
	}
	if value.RequestSHA256 != digest {
		return fmt.Errorf("request_sha256 does not match the canonical preimage")
	}
	return nil
}

// SealRequest derives identity for an exact candidate whose identity fields are blank.
func SealRequest(value *Request) (*Request, error) {
	if value == nil || value.RequestID != "" || value.RequestSHA256 != "" {
		return nil, fmt.Errorf("sealing a request requires blank identity fields")
	}
	sealed, err := cloneValue(value, maxRequestBytes)
	if err != nil {
		return nil, err
	}
	digest, err := RequestDigest(sealed)
	if err != nil {
		return nil, err
	}
	sealed.RequestID, sealed.RequestSHA256 = requestPrefix+digest, digest
	return sealed, ValidateRequest(sealed)
}

// DecodeRequest strictly decodes one exact compact canonical request.
func DecodeRequest(raw []byte) (*Request, error) {
	value, err := decodeExact[Request](raw, maxRequestBytes)
	if err != nil {
		return nil, err
	}
	return value, ValidateRequest(value)
}
