package authorizedtransactionspeccontract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"forgeos/forge-core/internal/capabilitygrantcontract"
)

const goldenPath = "../../../docs/contracts/fixtures/authorized-transaction-spec-unsigned-projection-v1.json"

func golden(t *testing.T) (*ProjectionClosure, []byte) {
	t.Helper()
	physical, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(physical) < 2 || physical[len(physical)-1] != '\n' ||
		physical[len(physical)-2] == '\n' {
		t.Fatal("golden must have exactly one physical trailing LF")
	}
	value, err := DecodeProjectionClosure(physical[:len(physical)-1])
	if err != nil {
		t.Fatal(err)
	}
	return value, physical
}

func TestGoldenPhysicalSemanticAndCanonicalPins(t *testing.T) {
	value, physical := golden(t)
	digest := sha256.Sum256(physical)
	if got := hex.EncodeToString(digest[:]); got !=
		"c7bf09f50ba8ef07a55dc92d94f794e62ebcda29ca4391e0be81a52a82cfa4e2" {
		t.Fatalf("physical golden SHA-256 = %s", got)
	}
	if value.UnsignedSpec.SpecSHA256 !=
		"8977b1faecc1f80428ec30ca7e540c2fc11965fa4a486a73fc679412905499ac" {
		t.Fatalf("spec SHA-256 = %s", value.UnsignedSpec.SpecSHA256)
	}
	if value.ClosureSHA256 !=
		"526567860a2cf8880c3dfd97e6f1c0b38e952b0ddd9dd9e6831f6f8d24cc4f49" {
		t.Fatalf("closure SHA-256 = %s", value.ClosureSHA256)
	}
	raw, err := CanonicalJSON(value)
	if err != nil || !bytes.Equal(raw, physical[:len(physical)-1]) {
		t.Fatalf("canonical closure differs from golden: %v", err)
	}
}

func TestGoldenDeriveSealDecodeRoundTrips(t *testing.T) {
	value, physical := golden(t)
	derived, err := DeriveProjectionClosure(inputsFromClosure(value))
	if err != nil || !reflect.DeepEqual(derived, value) {
		t.Fatalf("derive closure mismatch: %v", err)
	}
	blank := *value
	blank.ClosureID, blank.ClosureSHA256 = "", ""
	sealed, err := SealProjectionClosure(&blank)
	if err != nil || !reflect.DeepEqual(sealed, value) {
		t.Fatalf("seal closure mismatch: %v", err)
	}
	decoded, err := DecodeProjectionClosure(physical[:len(physical)-1])
	if err != nil || !reflect.DeepEqual(decoded, value) {
		t.Fatalf("decode closure mismatch: %v", err)
	}
	projection, err := DeriveUnsignedProjection(projectionInputsFromClosure(value))
	if err != nil || !reflect.DeepEqual(projection, &value.UnsignedSpec) {
		t.Fatalf("derive projection mismatch: %v", err)
	}
	projectionRaw, err := CanonicalJSON(projection)
	if err != nil {
		t.Fatal(err)
	}
	projectionInputs := projectionInputsFromClosure(value)
	decodedProjection, err := DecodeUnsignedProjection(projectionRaw, projectionInputs)
	if err != nil || !reflect.DeepEqual(decodedProjection, projection) {
		t.Fatalf("decode projection mismatch: %v", err)
	}
	blankProjection := *projection
	blankProjection.SpecSHA256 = ""
	sealedProjection, err := SealUnsignedProjection(&blankProjection, projectionInputs)
	if err != nil || !reflect.DeepEqual(sealedProjection, projection) {
		t.Fatalf("seal projection mismatch: %v", err)
	}
}

func TestDigestAPIsExcludeOnlyTheirOwnIdentityFields(t *testing.T) {
	value, _ := golden(t)
	projection := value.UnsignedSpec
	projection.SpecSHA256 = ""
	digest, err := UnsignedProjectionDigest(&projection)
	if err != nil || digest != value.UnsignedSpec.SpecSHA256 {
		t.Fatalf("projection digest = %s, %v", digest, err)
	}
	changed := *value
	changed.ClosureID, changed.ClosureSHA256 = "ignored-by-digest", "ignored-by-digest"
	digest, err = ProjectionClosureDigest(&changed)
	if err != nil || digest != value.ClosureSHA256 {
		t.Fatalf("closure digest = %s, %v", digest, err)
	}
}

func TestAuthorityPromotionAndProjectionDriftFailClosed(t *testing.T) {
	value, _ := golden(t)
	cases := []struct {
		name   string
		mutate func(*ProjectionClosure)
	}{
		{"authorization decision", func(v *ProjectionClosure) {
			v.UnsignedSpec.AuthorizationDecision = "allow"
		}},
		{"receipt id", func(v *ProjectionClosure) {
			text := "authorization-receipt-fixture"
			v.UnsignedSpec.AuthorizationReceiptID = &text
		}},
		{"attestation", func(v *ProjectionClosure) {
			v.UnsignedSpec.Attestations.Authorization = true
		}},
		{"proposal", func(v *ProjectionClosure) {
			v.UnsignedSpec.ProposalSHA256 = strings.Repeat("0", 64)
		}},
		{"approval policy", func(v *ProjectionClosure) {
			threshold := int64(1)
			v.UnsignedSpec.ApprovalPolicy.RequiredThreshold = &threshold
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			changed, err := cloneValue(value, maxClosureBytes)
			if err != nil {
				t.Fatal(err)
			}
			test.mutate(changed)
			if err := ValidateProjectionClosure(changed); err == nil {
				t.Fatal("mutated closure was accepted")
			}
		})
	}
}

func TestGrantActionAndApprovalRelationsFailClosed(t *testing.T) {
	value, _ := golden(t)
	t.Run("missing approval", func(t *testing.T) {
		changed, _ := cloneValue(value, maxClosureBytes)
		changed.ApprovalRecords = []json.RawMessage{}
		if err := ValidateProjectionClosure(changed); err == nil {
			t.Fatal("missing ApprovalRecord was accepted")
		}
	})
	t.Run("action drift", func(t *testing.T) {
		changed, _ := cloneValue(value, maxClosureBytes)
		action, err := decodeRequestedAction(changed.RequestedAction)
		if err != nil {
			t.Fatal(err)
		}
		object(action, "usage")["call_count"] = int64(2)
		changed.RequestedAction, _ = capabilitygrantcontract.CanonicalRequestedActionJSON(action)
		if err := ValidateProjectionClosure(changed); err == nil {
			t.Fatal("requested action drift was accepted")
		}
	})
}
