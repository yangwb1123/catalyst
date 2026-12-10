package pregrantintent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"forgeos/forge-core/internal/canonicaljson"
)

var (
	lowerDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)
	refGrammar  = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)
	pathPart    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// CanonicalPlanPayloadJSON validates and encodes the independently sealable
// read-only plan. All state and resource values are expectations only.
func CanonicalPlanPayloadJSON(plan PlanPayload) ([]byte, error) {
	if err := validatePlan(plan); err != nil {
		return nil, err
	}
	return encode(plan, maxPayload)
}

// PlanPayloadSHA256 returns the separate domain digest of exact plan bytes.
func PlanPayloadSHA256(raw []byte) (string, error) {
	if _, err := decodePlan(raw); err != nil {
		return "", err
	}
	return seal(planDomain, raw), nil
}

func decodePlan(raw []byte) (PlanPayload, error) {
	var plan PlanPayload
	if !within(raw, maxPayload) || !utf8.Valid(raw) || json.Unmarshal(raw, &plan) != nil {
		return PlanPayload{}, fmt.Errorf("invalid bounded plan payload")
	}
	canonical, err := CanonicalPlanPayloadJSON(plan)
	if err != nil {
		return PlanPayload{}, err
	}
	if !bytes.Equal(raw, canonical) {
		return PlanPayload{}, fmt.Errorf("plan payload is not the exact closed canonical form")
	}
	return plan, nil
}

func validatePlan(plan PlanPayload) error {
	if plan.APIVersion != PlanAPI || plan.Canonicalization != canonicalization || plan.Mode != ReadOnly ||
		!validVersion(plan.ExpectedWorldVersion) || !refGrammar.MatchString(plan.VersionSourceRef) {
		return fmt.Errorf("invalid plan profile or declared version-source identity")
	}
	if len(plan.Reads) != 1 || plan.Writes == nil || len(plan.Writes) != 0 ||
		plan.CAS.Applicability != NoCAS || plan.CAS.Preconditions == nil || len(plan.CAS.Preconditions) != 0 {
		return fmt.Errorf("exactly one read, explicit empty writes and explicit CAS N/A required")
	}
	read := plan.Reads[0]
	if !validVersion(read.ExpectedResourceVersion) || !validPath(read.Path) ||
		read.ContentBytes < 0 || read.ContentBytes > maxReadBytes || !lowerDigest.MatchString(read.ContentSHA256) ||
		!lowerDigest.MatchString(read.Receipt.ArtifactReceiptSHA256) ||
		read.Receipt.ArtifactReceiptID != "artifact-receipt-"+read.Receipt.ArtifactReceiptSHA256 {
		return fmt.Errorf("invalid expected resource or declared read-artifact reference")
	}
	return nil
}

func validVersion(value int64) bool { return value > 0 && value <= maxExpectedVersion }

func validPath(value string) bool {
	if len(value) == 0 || len(value) > 1024 {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) > 32 {
		return false
	}
	for _, part := range parts {
		if !pathPart.MatchString(part) || part == "." || part == ".." ||
			strings.EqualFold(part, ".git") || strings.EqualFold(part, ".forge") {
			return false
		}
	}
	return true
}

func within(raw []byte, maximum int) bool { return len(raw) > 0 && len(raw) <= maximum }

func encode(value any, maximum int) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	raw := canonicaljson.UnescapeLineSeparators(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}))
	if !within(raw, maximum) {
		return nil, fmt.Errorf("canonical intent bytes exceed their bound")
	}
	return raw, nil
}

func seal(domain string, raw []byte) string {
	digest := sha256.New()
	_, _ = digest.Write([]byte(domain + "\x00"))
	_, _ = digest.Write(raw)
	return hex.EncodeToString(digest.Sum(nil))
}
