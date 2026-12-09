// Package reflectioncase prepares exact R0 evidence-first findings and
// proposal-only routing receipts. It never invokes a model, executes a
// command or proposal, mutates lifecycle state, or authenticates evidence.
package reflectioncase

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	CaseAPI          = "forgeos.governance.declared-r0-reflection-case/v1"
	LockAPI          = "forgeos.governance.r0-reflection-first-pass/v1"
	RouteAPI         = "forgeos.governance.declared-reflection-proposal-routing/v1"
	ReportAPI        = "forgeos.governance.r0-reflection-report/v1"
	Canonicalization = "forgeos.canonical-json/v1"

	maxCaseBytes      = 32 << 10
	maxPreimageBytes  = 1 << 20
	maxRouteBytes     = 32 << 10
	maxResultBytes    = 128 << 10
	maxRationaleBytes = 32 << 10
	maxSelection      = 32
	maxFindings       = 2 * maxSelection
	domainCase        = "forgeos.governance.r0-reflection-case.v1"
	domainFinding     = "forgeos.governance.r0-reflection-finding.v1"
	domainFirst       = "forgeos.governance.r0-reflection-first-pass.v1"
	domainProposal    = "forgeos.governance.reflection-proposal-descriptor.v1"
	domainReceipt     = "forgeos.governance.declared-reflection-routing-receipt.v1"
	domainReport      = "forgeos.governance.r0-reflection-report.v1"
)

var identifierPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func identifier(value string) bool { return len(value) <= 120 && identifierPattern.MatchString(value) }
func digest(value string) bool     { return len(value) == 64 && digestPattern.MatchString(value) }

func encode(value any, limit int) ([]byte, error) {
	var raw bytes.Buffer
	encoder := json.NewEncoder(&raw)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	encoded := raw.Bytes()
	if len(encoded)-1 > limit {
		return nil, fmt.Errorf("reflection canonical bytes exceed their bound")
	}
	return encoded[:len(encoded)-1], nil
}

func decodeExact[T any](raw []byte, target *T, limit int, canonical func(T) ([]byte, error)) error {
	if len(raw) == 0 || len(raw) > limit || !utf8.Valid(raw) {
		return fmt.Errorf("reflection input violates exact UTF-8 byte bounds")
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("decode reflection declaration: %w", err)
	}
	encoded, err := canonical(*target)
	if err != nil {
		return err
	}
	if !bytes.Equal(encoded, raw) {
		return fmt.Errorf("reflection declaration is not the exact closed canonical shape")
	}
	return nil
}

func rawDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func sealedDigest(domain string, raw []byte) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte(domain + "\x00"))
	_, _ = hash.Write(raw)
	return hex.EncodeToString(hash.Sum(nil))
}
