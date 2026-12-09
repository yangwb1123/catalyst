package grantrequestsetcontract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func RequestSetDigest(value *GrantRequestSet) (string, error) {
	if value == nil {
		return "", fmt.Errorf("GrantRequestSet is nil")
	}
	blank := *value
	blank.RequestSetID, blank.RequestSetSHA256 = "", ""
	if err := validateSetLocal(&blank, true); err != nil {
		return "", err
	}
	raw, err := canonicalBytes(&blank, maxSetBytes)
	if err != nil {
		return "", err
	}
	digest := sha256.New()
	_, _ = digest.Write(setDomain)
	_, _ = digest.Write(raw)
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func ValidateRequestSet(value *GrantRequestSet) error {
	if err := validateSetLocal(value, false); err != nil {
		return err
	}
	digest, err := RequestSetDigest(value)
	if err != nil {
		return err
	}
	if value.RequestSetSHA256 != digest {
		return fmt.Errorf("request_set_sha256 does not match the canonical preimage")
	}
	_, err = canonicalBytes(value, maxSetBytes)
	return err
}

func SealRequestSet(value *GrantRequestSet) (*GrantRequestSet, error) {
	if value == nil || value.RequestSetID != "" || value.RequestSetSHA256 != "" {
		return nil, fmt.Errorf("sealing a request set requires blank identity fields")
	}
	sealed, err := cloneValue(value, maxSetBytes)
	if err != nil {
		return nil, err
	}
	digest, err := RequestSetDigest(sealed)
	if err != nil {
		return nil, err
	}
	sealed.RequestSetID, sealed.RequestSetSHA256 = setPrefix+digest, digest
	return sealed, ValidateRequestSet(sealed)
}

func DecodeRequestSet(raw []byte) (*GrantRequestSet, error) {
	value, err := decodeExact[GrantRequestSet](raw, maxSetBytes)
	if err != nil {
		return nil, err
	}
	return value, ValidateRequestSet(value)
}
