//go:build unix && !aix && !solaris

package adrdecisionheadauthority

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	approval "forgeos/forge-core/internal/authenticatedadrapprovalauthority"
	lifecycle "forgeos/forge-core/internal/authenticatedadrlifecycleauthority"
	"forgeos/forge-core/internal/canonicaljson"
)

type (
	Config                 = lifecycle.Config
	EncodedTransitionInput = lifecycle.EncodedTransitionInput
	ExternalTrust          = lifecycle.ExternalTrust
	StoredTransition       = lifecycle.StoredTransition
	Code                   = error
)

const (
	canonicalization    = "forgeos.canonical-json/v1"
	profileID           = "authenticated_architecture_decision_lifecycle_v1"
	signatureProfile    = "forgeos.ed25519-domain-sha256/v1"
	profileSHA256       = "b4a3662880bddc7e49682d264f89ededa31804c9795cba447dd63ce591a8bf1b"
	prerequisiteAPI     = "forgeos.architecture-decision-acceptance-prerequisite/v1"
	requestAPI          = "forgeos.architecture-decision-lifecycle-transition-request/v1"
	requestUsage        = "architecture_decision_lifecycle_request_auth"
	stateUsage          = "architecture_decision_lifecycle_state_sign"
	rootDomain          = "forgeos.authenticated-architecture-decision-lifecycle.trust-root.v1\x00"
	prerequisiteDomain  = "forgeos.authenticated-architecture-decision-lifecycle.acceptance-prerequisite.v1\x00"
	requestDigestDomain = "forgeos.authenticated-architecture-decision-lifecycle.request.v1\x00"
	requestSignDomain   = "forgeos.authenticated-architecture-decision-lifecycle.request.signature.v1\x00"
	headDomain          = "forgeos.authenticated-architecture-decision-lifecycle.head-set.v1\x00"
	stateFile           = "architecture-decision-lifecycle-state.v1.json"
	lockFile            = "architecture-decision-lifecycle.lock"
	privateMode         = 0o600
	privateDir          = 0o700
	maxBundle           = maxDecisionState
)

func cloneValue(value any) any {
	switch item := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(item))
		for key, child := range item {
			result[key] = cloneValue(child)
		}
		return result
	case []any:
		result := make([]any, len(item))
		for index, child := range item {
			result[index] = cloneValue(child)
		}
		return result
	default:
		return value
	}
}

func cloneBytes(value []byte) []byte { return bytes.Clone(value) }

func stringsToAny(values []string) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = value
	}
	return result
}

func canonicalJSON(value any, maximum int, label string) ([]byte, error) {
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	raw := canonicaljson.UnescapeLineSeparators(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}))
	if len(raw) > maximum {
		return nil, fmt.Errorf("%s too large", label)
	}
	return raw, nil
}

func parseCanonicalJSON(raw []byte, maximum int, label string) (any, error) {
	node, err := decodeObject(raw, maximum)
	if err != nil {
		return nil, err
	}
	wire, err := canonicalJSON(node, maximum, label)
	if err != nil || !bytes.Equal(wire, raw) {
		return nil, fmt.Errorf("%s is not fixture canonical JSON", label)
	}
	return fixtureIntegers(node), nil
}

func fixtureIntegers(value any) any {
	switch node := value.(type) {
	case map[string]any:
		for key, child := range node {
			node[key] = fixtureIntegers(child)
		}
	case []any:
		for index, child := range node {
			node[index] = fixtureIntegers(child)
		}
	case json.Number:
		if n, err := node.Int64(); err == nil {
			return n
		}
	}
	return value
}

func domainDigest(domain string, raw []byte) string {
	return sha256Bytes(append([]byte(domain), raw...))
}

func signatureNode(keyID, proof string) map[string]any {
	return map[string]any{"key_id": keyID, "profile_id": signatureProfile,
		"profile_sha256": profileSHA256, "signature_base64url": proof}
}

func digestFor(kind string, node map[string]any) (string, error) {
	preimage := cloneObject(node)
	var domain string
	switch kind {
	case "root":
		domain, preimage["root_sha256"] = rootDomain, ""
	case "prerequisite":
		domain, preimage["prerequisite_sha256"] = prerequisiteDomain, ""
	case "request":
		domain = requestDigestDomain
		preimage["request_id"], preimage["request_sha256"] = "", ""
		preimage["signature"].(map[string]any)["signature_base64url"] = ""
	default:
		return "", fmt.Errorf("unknown signed test preimage %q", kind)
	}
	raw, err := canonicalJSON(preimage, maxBundle, kind)
	if err != nil {
		return "", err
	}
	return domainDigest(domain, raw), nil
}

func prerequisiteFromSource(source approval.AcceptancePrerequisiteSource) (map[string]any, error) {
	binding, err := parseCanonicalJSON(source.ProposalBindingJSON, 64*1024, "proposal binding")
	if err != nil {
		return nil, err
	}
	receipt, err := parseCanonicalJSON(source.AuthorizationReceiptJSON, 256*1024, "approval receipt")
	if err != nil {
		return nil, err
	}
	proof, err := parseCanonicalJSON(source.AuthorizationLedgerSignatureJSON, 16*1024, "approval signature")
	if err != nil {
		return nil, err
	}
	value := map[string]any{
		"api_version": prerequisiteAPI, "approval_trust_epoch": source.ApprovalTrustEpoch,
		"approval_trust_root_sha256":                    source.ApprovalTrustRootSHA256,
		"authorization_ledger_clock_high_water_unix_ms": source.AuthorizationLedgerClockHighWaterUnixMS,
		"authorization_ledger_last_sequence":            source.AuthorizationLedgerLastSequence,
		"authorization_ledger_sha256":                   source.AuthorizationLedgerSHA256,
		"authorization_ledger_signature":                proof, "authorization_receipt": receipt,
		"authorization_receipt_physical_sha256": source.AuthorizationReceiptPhysicalSHA256,
		"canonicalization":                      canonicalization, "kind": "ArchitectureDecisionAcceptancePrerequisite",
		"observed_at_unix_ms": source.ObservedAtUnixMS, "prerequisite_sha256": "",
		"profile_id": profileID, "proposal_binding": binding,
		"revocation_high_water_sequence": source.RevocationHighWaterSequence,
		"revocation_high_water_sha256":   source.RevocationHighWaterSHA256,
	}
	digest, err := digestFor("prerequisite", value)
	if err != nil {
		return nil, err
	}
	value["prerequisite_sha256"] = digest
	return value, nil
}

func loadRawObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	value, err := parseCanonicalJSON(raw, maxBundle, "fixture object")
	if err != nil {
		t.Fatal(err)
	}
	return value.(map[string]any)
}

func resealLifecycleRequest(t *testing.T, request map[string]any, private ed25519.PrivateKey) {
	t.Helper()
	digest, err := digestFor("request", request)
	if err != nil {
		t.Fatal(err)
	}
	request["request_sha256"] = digest
	request["request_id"] = "architecture-decision-lifecycle-request-" + digest
	request["signature"].(map[string]any)["signature_base64url"] = signTestDigest(t, private, requestSignDomain, digest)
}

func assertLifecycleCode(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) && string(lifecycle.ErrorCode(err)) != want.Error() {
		t.Fatalf("want %s, got %v", want, err)
	}
}

type directoryView struct {
	entries  []string
	mode     os.FileMode
	modified int64
}

func lifecycleStateDir(fixture *authorityFixture) string {
	return filepath.Join(fixture.lifecycleConfig.AuthorityRoot, fixture.lifecycleConfig.StateDir)
}

func directorySnapshot(t *testing.T, path string) directoryView {
	t.Helper()
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(entries))
	for index, entry := range entries {
		names[index] = entry.Name()
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return directoryView{entries: names, mode: info.Mode(), modified: info.ModTime().UnixNano()}
}

func assertDirectoryUnchanged(t *testing.T, path string, before directoryView) {
	t.Helper()
	after := directorySnapshot(t, path)
	if !slices.Equal(before.entries, after.entries) || before.mode != after.mode ||
		before.modified != after.modified {
		t.Fatalf("replay changed state directory: before=%+v after=%+v", before, after)
	}
}
