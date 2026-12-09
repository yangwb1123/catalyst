package proposalboundgrantrequestcontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"reflect"
	"strings"
	"testing"
)

const goldenPath = "../../../docs/contracts/fixtures/proposal-bound-grant-request-v1.json"

func golden(t *testing.T) (*Closure, []byte) {
	t.Helper()
	physical, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(physical) == 0 || physical[len(physical)-1] == '\n' {
		t.Fatal("golden must be exact compact JSON without a trailing LF")
	}
	value, err := DecodeClosure(physical)
	if err != nil {
		t.Fatal(err)
	}
	return value, physical
}

func TestGoldenPhysicalSemanticAndCanonicalPins(t *testing.T) {
	value, physical := golden(t)
	digest := sha256.Sum256(physical)
	if got := hex.EncodeToString(digest[:]); got !=
		"75c3f28c91ea30d6f988bdc4576dddb3d9a99c42a718f1343fd1075bc8b73074" {
		t.Fatalf("physical golden SHA-256 = %s", got)
	}
	if value.ProposalBoundGrantRequest.RequestSHA256 !=
		"d296fce4a48d648215a24abee45bfb7a04d73f509a0825ff8a9083d7de1278ac" {
		t.Fatalf("request SHA-256 = %s", value.ProposalBoundGrantRequest.RequestSHA256)
	}
	if value.ClosureSHA256 != "367427204e6198ac9b47900432055d85cfe2b0a9820420f140a88ae3c9d90b14" {
		t.Fatalf("closure SHA-256 = %s", value.ClosureSHA256)
	}
	if value.GrantEnvelopeSHA256 !=
		"3b7ecf4c87697400a860a61595e9404fdfa487b61ad1843155b39468615c67f9" {
		t.Fatalf("Grant envelope SHA-256 = %s", value.GrantEnvelopeSHA256)
	}
	if !reflect.DeepEqual(value.ApprovalEnvelopeSHA256s,
		[]string{"3e302cddb2bbf27b16a6f7aa26f6bd5579d4e71ddde7aac1afa9b1f2b240e721"}) {
		t.Fatalf("Approval envelope SHA-256s = %v", value.ApprovalEnvelopeSHA256s)
	}
	raw, err := CanonicalJSON(value)
	if err != nil || !bytes.Equal(raw, physical) {
		t.Fatalf("canonical closure differs from golden: %v", err)
	}
}

func TestGoldenDeriveSealAndDecodeRoundTrips(t *testing.T) {
	value, physical := golden(t)
	request := &value.ProposalBoundGrantRequest
	metadata := metadataFromRequest(request)
	derivedRequest, err := DeriveRequest(&value.ATSProjectionClosure, metadata)
	if err != nil || !reflect.DeepEqual(derivedRequest, request) {
		t.Fatalf("derive request mismatch: %v", err)
	}
	derivedClosure, err := DeriveClosure(&value.ATSProjectionClosure, request)
	if err != nil || !reflect.DeepEqual(derivedClosure, value) {
		t.Fatalf("derive closure mismatch: %v", err)
	}
	blankRequest := *request
	blankRequest.RequestID, blankRequest.RequestSHA256 = "", ""
	sealedRequest, err := SealRequest(&blankRequest)
	if err != nil || !reflect.DeepEqual(sealedRequest, request) {
		t.Fatalf("seal request mismatch: %v", err)
	}
	blankClosure := *value
	blankClosure.ClosureID, blankClosure.ClosureSHA256 = "", ""
	sealedClosure, err := SealClosure(&blankClosure)
	if err != nil || !reflect.DeepEqual(sealedClosure, value) {
		t.Fatalf("seal closure mismatch: %v", err)
	}
	decoded, err := DecodeClosure(physical)
	if err != nil || !reflect.DeepEqual(decoded, value) {
		t.Fatalf("decode closure mismatch: %v", err)
	}
}

func TestClosureFixedVocabularyAndAttestationsFailClosed(t *testing.T) {
	value, _ := golden(t)
	tests := []struct {
		name   string
		mutate func(*Closure)
	}{
		{"result", func(v *Closure) { v.Result = "AUTHORIZED" }},
		{"Grant envelope", func(v *Closure) { v.GrantEnvelopeSHA256 = value.ClosureSHA256 }},
		{"Approval envelope", func(v *Closure) { v.ApprovalEnvelopeSHA256s[0] = value.ClosureSHA256 }},
		{"attestation", func(v *Closure) { v.Attestations.Authorization = true }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed, err := cloneValue(value, maxClosureBytes)
			if err != nil {
				t.Fatal(err)
			}
			test.mutate(changed)
			if err := ValidateClosure(changed); err == nil {
				t.Fatal("mutated closure was accepted")
			}
		})
	}
}

func TestStrictClosureDecoderRejectsNonCanonicalJSON(t *testing.T) {
	_, raw := golden(t)
	cases := map[string][]byte{
		"leading whitespace":  append([]byte(" "), raw...),
		"trailing whitespace": append(append([]byte(nil), raw...), '\n'),
		"duplicate key":       append([]byte(`{"api_version":"duplicate",`), raw[1:]...),
		"unknown key":         append([]byte(`{"unexpected":true,`), raw[1:]...),
	}
	for name, candidate := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeClosure(candidate); err == nil {
				t.Fatal("non-canonical closure was accepted")
			}
		})
	}
}

func TestClosureDecoderRejectsAggregateNodeBombBeforeMaterialization(t *testing.T) {
	leaf := []byte(`{}`)
	for range 3 {
		children := make([][]byte, 101)
		for index := range children {
			children[index] = leaf
		}
		leaf = append(append([]byte{'['}, bytes.Join(children, []byte{','})...), ']')
	}
	bomb := append(append([]byte(`{"a":`), leaf...), '}')
	if _, err := DecodeClosure(bomb); err == nil || !strings.Contains(err.Error(), "aggregate nodes") {
		t.Fatalf("aggregate-node bomb error = %v", err)
	}
}
