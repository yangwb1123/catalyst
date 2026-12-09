package grantrequestsetcontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"reflect"
	"testing"
)

const goldenPath = "../../../docs/contracts/fixtures/grant-request-set-v1.json"

func golden(t *testing.T) (*GrantRequestSet, []byte) {
	t.Helper()
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != 29608 || raw[len(raw)-1] == '\n' {
		t.Fatalf("golden framing = %d bytes, trailing LF %t", len(raw), raw[len(raw)-1] == '\n')
	}
	value, err := DecodeRequestSet(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value, raw
}

func cloneSet(t *testing.T, value *GrantRequestSet) *GrantRequestSet {
	t.Helper()
	cloned, err := cloneValue(value, maxSetBytes)
	if err != nil {
		t.Fatal(err)
	}
	return cloned
}

func validateBlank(value *GrantRequestSet) error {
	value.RequestSetID, value.RequestSetSHA256 = "", ""
	return validateSetLocal(value, true)
}

func TestGoldenPhysicalSemanticAndCanonicalPins(t *testing.T) {
	value, raw := golden(t)
	physical := sha256.Sum256(raw)
	if got := hex.EncodeToString(physical[:]); got !=
		"2e92ba76e78767f1d96ff5ebded40349eea5d08838472791368ce7dfbf256886" {
		t.Fatalf("physical SHA-256 = %s", got)
	}
	if value.RequestSetSHA256 != "eed88e1d6a9abd92d8b65a9c5a281e667c6ddf06028caa822ecae7634dbb6f4d" {
		t.Fatalf("request-set SHA-256 = %s", value.RequestSetSHA256)
	}
	wantRequests := []string{
		"00265e5eae1515e79c91c4b38f1e097341b1af2f8bf4008e27770f0a75f1d3fb",
		"773d399503bf1b1048aec6825872b588c27b08dcba57152a999ad1d069526bac",
		"b347f7784d4febc0798c9066441c76eaf332eb7acf82ea238d1d225deccc74c4",
	}
	for index, want := range wantRequests {
		if got := value.Entries[index].ProposalBoundGrantRequest.RequestSHA256; got != want {
			t.Fatalf("entry %d request SHA-256 = %s", index, got)
		}
	}
	canonical, err := CanonicalJSON(value)
	if err != nil || !bytes.Equal(canonical, raw) {
		t.Fatalf("canonical golden mismatch: %v", err)
	}
}

func TestGoldenDigestSealAndDecodeRoundTrips(t *testing.T) {
	value, raw := golden(t)
	digest, err := RequestSetDigest(value)
	if err != nil || digest != value.RequestSetSHA256 {
		t.Fatalf("domain digest = %s, %v", digest, err)
	}
	blank := cloneSet(t, value)
	blank.RequestSetID, blank.RequestSetSHA256 = "", ""
	sealed, err := SealRequestSet(blank)
	if err != nil || !reflect.DeepEqual(sealed, value) {
		t.Fatalf("seal mismatch: %v", err)
	}
	decoded, err := DecodeRequestSet(raw)
	if err != nil || !reflect.DeepEqual(decoded, value) {
		t.Fatalf("decode mismatch: %v", err)
	}
}

func TestAllTwentyTwoAttestationsFailClosed(t *testing.T) {
	value, _ := golden(t)
	typeOf := reflect.TypeOf(value.Attestations)
	if typeOf.NumField() != 22 {
		t.Fatalf("attestation field count = %d", typeOf.NumField())
	}
	for index := 0; index < typeOf.NumField(); index++ {
		t.Run(typeOf.Field(index).Name, func(t *testing.T) {
			changed := cloneSet(t, value)
			reflect.ValueOf(&changed.Attestations).Elem().Field(index).SetBool(true)
			if err := validateBlank(changed); err == nil {
				t.Fatal("true attestation was accepted")
			}
		})
	}
}

func TestEveryFixedAuthorityStateFailsClosed(t *testing.T) {
	value, _ := golden(t)
	mutations := []struct {
		name string
		set  func(*GrantRequestSet)
	}{
		{"api", func(v *GrantRequestSet) { v.APIVersion = "forgeos.aadm.grant-request-set/v2" }},
		{"kind", func(v *GrantRequestSet) { v.Kind = "Grant" }},
		{"canonicalization", func(v *GrantRequestSet) { v.Canonicalization = "other" }},
		{"mode", func(v *GrantRequestSet) { v.RequestSetMode = "authorized" }},
		{"proposal binding", func(v *GrantRequestSet) { v.ProposalBindingState = "authenticated" }},
		{"requester auth", func(v *GrantRequestSet) { v.RequesterAuthenticationState = "passed" }},
		{"grant auth", func(v *GrantRequestSet) { v.GrantAuthenticationState = "passed" }},
		{"approval auth", func(v *GrantRequestSet) { v.ApprovalAuthenticationState = "passed" }},
		{"policy", func(v *GrantRequestSet) { v.PolicyEvaluationState = "passed" }},
		{"risk", func(v *GrantRequestSet) { v.FinalRiskEvaluationState = "passed" }},
		{"budget", func(v *GrantRequestSet) { v.BudgetEvaluationState = "passed" }},
		{"scope", func(v *GrantRequestSet) { v.ScopeEvaluationState = "passed" }},
		{"separation", func(v *GrantRequestSet) { v.SeparationOfDutyEvaluationState = "passed" }},
		{"authorization", func(v *GrantRequestSet) { v.AuthorizationDecision = "allow" }},
		{"issuance", func(v *GrantRequestSet) { v.GrantIssuanceState = "performed" }},
		{"phase", func(v *GrantRequestSet) { v.IssuancePhase = "execution" }},
		{"persistence", func(v *GrantRequestSet) { v.Persistence = "persisted" }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := cloneSet(t, value)
			mutation.set(changed)
			if err := validateBlank(changed); err == nil {
				t.Fatal("authority-state mutation was accepted")
			}
		})
	}
}
