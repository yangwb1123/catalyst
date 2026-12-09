package authorizedtransactionspeccontract

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

func TestStrictClosureDecodeRejectsWireDrift(t *testing.T) {
	_, physical := golden(t)
	raw := physical[:len(physical)-1]
	created := []byte(`"created_at_unix_ms":1795000000000`)
	tests := map[string][]byte{
		"unknown":                 append([]byte(`{"unknown":null,`), raw[1:]...),
		"duplicate":               append([]byte(`{"api_version":"duplicate",`), raw[1:]...),
		"trailing":                append(append([]byte(nil), raw...), []byte(` null`)...),
		"noncanonical whitespace": bytes.Replace(raw, []byte(`":"`), []byte(`": "`), 1),
		"float":                   bytes.Replace(raw, created, []byte(`"created_at_unix_ms":1.5`), 1),
		"control": bytes.Replace(raw, []byte("fixture-repository-reader"),
			[]byte("fixture-repository-reader\\u0000"), 1),
	}
	for name, changed := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeProjectionClosure(changed); err == nil {
				t.Fatal("non-canonical or malformed closure was accepted")
			}
		})
	}
}

func TestCanonicalCodecRejectsDepthWidthAndHostileProgrammaticValues(t *testing.T) {
	depth18 := any("leaf")
	for range maxDepth - 1 {
		depth18 = []any{depth18}
	}
	if _, err := CanonicalJSON(depth18); err != nil {
		t.Fatalf("depth %d value was rejected: %v", maxDepth, err)
	}
	depth19 := []any{depth18}
	if _, err := CanonicalJSON(depth19); err == nil {
		t.Fatal("N+1 JSON depth was accepted")
	}
	wide := make([]any, maxArrayItems+1)
	if _, err := CanonicalJSON(wide); err == nil {
		t.Fatal("N+1 array width was accepted")
	}
	cyclic := map[string]any{}
	cyclic["cycle"] = cyclic
	if _, err := CanonicalJSON(cyclic); err == nil {
		t.Fatal("cyclic programmatic JSON was accepted")
	}
	if _, err := CanonicalJSON(map[string]any{"bad": 1.5}); err == nil {
		t.Fatal("floating-point programmatic JSON was accepted")
	}
	if _, err := CanonicalJSON(map[string]any{"overflow": uint64(math.MaxInt64) + 1}); err == nil {
		t.Fatal("integer above signed int64 was accepted")
	}
	for _, hostile := range []string{"\u0000", "\u202e", "\u2066"} {
		if _, err := CanonicalJSON(map[string]any{"hostile": hostile}); err == nil {
			t.Fatalf("hostile Unicode %U was accepted", []rune(hostile)[0])
		}
	}
	object65 := make(map[string]any, maxObjectFields+1)
	for index := range maxObjectFields + 1 {
		object65[fmt.Sprintf("field_%02d", index)] = nil
	}
	if _, err := CanonicalJSON(object65); err == nil {
		t.Fatal("65-field object was accepted")
	}
	if _, err := CanonicalJSON(strings.Repeat("x", maxStringBytes+1)); err == nil {
		t.Fatal("16385-byte string was accepted")
	}
}

func stringArrayWithJSONSize(target int) []any {
	remaining := target - 1
	fullContribution := maxStringBytes + 3
	fullCount, tail := remaining/fullContribution, remaining%fullContribution
	if tail > 0 && tail < 3 {
		fullCount--
		tail += fullContribution
	}
	full := strings.Repeat("x", maxStringBytes)
	result := make([]any, 0, fullCount+1)
	for range fullCount {
		result = append(result, full)
	}
	if tail > 0 {
		result = append(result, strings.Repeat("y", tail-3))
	}
	return result
}

func closureValueWithJSONSize(target int) []any {
	fullGroupSize := 1 + maxArrayItems*(maxStringBytes+3)
	fullGroup := stringArrayWithJSONSize(fullGroupSize)
	lastSize := target - 2 - 9*(fullGroupSize+1)
	closure := make([]any, 10)
	for index := range 9 {
		closure[index] = fullGroup
	}
	closure[9] = stringArrayWithJSONSize(lastSize)
	return closure
}

func assertExactByteBoundary(t *testing.T, label string, maximum int, value, over any) {
	t.Helper()
	raw, err := canonicalBytes(value, maximum)
	if err != nil || len(raw) != maximum {
		t.Fatalf("%s byte N encode = %d, %v", label, len(raw), err)
	}
	if size, err := measureTypedJSON(over, maximum+1); err != nil || size != maximum+1 {
		t.Fatalf("%s N+1 fixture size = %d, %v", label, size, err)
	}
	if _, err := canonicalBytes(over, maximum); err == nil {
		t.Fatalf("%s byte N+1 was accepted", label)
	}
}

func TestProjectionRequestedActionAndClosureExactByteBoundaries(t *testing.T) {
	for _, boundary := range []struct {
		label   string
		maximum int
	}{
		{"projection", maxProjectionBytes},
		{"requested action", maxRequestedActionBytes},
	} {
		assertExactByteBoundary(t, boundary.label, boundary.maximum,
			stringArrayWithJSONSize(boundary.maximum),
			stringArrayWithJSONSize(boundary.maximum+1))
	}
	assertExactByteBoundary(t, "closure", maxClosureBytes,
		closureValueWithJSONSize(maxClosureBytes),
		closureValueWithJSONSize(maxClosureBytes+1))
}

func TestProjectedProposalFieldsCannotDrift(t *testing.T) {
	value, _ := golden(t)
	input := projectionInputsFromClosure(value)
	tests := []struct {
		name   string
		mutate func(*UnsignedProjection)
	}{
		{"owner", func(v *UnsignedProjection) { v.AccountableOwner.PrincipalID += "-drift" }},
		{"actor", func(v *UnsignedProjection) { v.Actor.PrincipalID += "-drift" }},
		{"bindings", func(v *UnsignedProjection) { v.Bindings.ContextSHA256 = strings.Repeat("0", 64) }},
		{"budget", func(v *UnsignedProjection) { v.Budget.MaxCalls++ }},
		{"completion", func(v *UnsignedProjection) { v.CompletionCondition.ConditionRef += "-drift" }},
		{"created", func(v *UnsignedProjection) { v.CreatedAtUnixMS++ }},
		{"transaction id", func(v *UnsignedProjection) {
			v.DecisionTransactionID = "decision-transaction-" + strings.Repeat("0", 64)
		}},
		{"goal", func(v *UnsignedProjection) { v.GoalAtomRef.AtomSHA256 = strings.Repeat("0", 64) }},
		{"guards", func(v *UnsignedProjection) {
			digest := strings.Repeat("0", 64)
			v.GuardAtomRefs = []kd.AtomRef{{AtomID: "cognitive-atom-" + digest, AtomSHA256: digest}}
		}},
		{"idempotency", func(v *UnsignedProjection) { v.IdempotencyKey += "-drift" }},
		{"option", func(v *UnsignedProjection) { v.Options[0].OptionID += "-drift" }},
		{"proof", func(v *UnsignedProjection) { v.ProofObligations[0].PredicateSHA256 = strings.Repeat("0", 64) }},
		{"selected", func(v *UnsignedProjection) { v.SelectedOptionID += "-drift" }},
		{"selection", func(v *UnsignedProjection) { v.SelectionBasisSHA256 = strings.Repeat("0", 64) }},
		{"task", func(v *UnsignedProjection) { v.TaskBinding.TaskID += "-drift" }},
		{"read", func(v *UnsignedProjection) {
			v.ReadArtifactReceiptRefs[0].ArtifactReceiptSHA256 = strings.Repeat("0", 64)
		}},
		{"trigger", func(v *UnsignedProjection) {
			digest := strings.Repeat("0", 64)
			v.TriggerAtomRefs = []kd.AtomRef{{AtomID: "cognitive-atom-" + digest, AtomSHA256: digest}}
		}},
		{"verifier", func(v *UnsignedProjection) { v.Verifier.TimeoutMS++ }},
		{"write slots", func(v *UnsignedProjection) { v.WriteSlots = []string{"unexpected"} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed, err := cloneValue(&value.UnsignedSpec, maxProjectionBytes)
			if err != nil {
				t.Fatal(err)
			}
			test.mutate(changed)
			if err := ValidateUnsignedProjection(changed, input); err == nil {
				t.Fatal("projection drift was accepted")
			}
		})
	}
}

func TestDerivationDoesNotAliasCallerInputs(t *testing.T) {
	value, _ := golden(t)
	input := inputsFromClosure(value)
	derived, err := DeriveProjectionClosure(input)
	if err != nil {
		t.Fatal(err)
	}
	before, err := CanonicalJSON(derived)
	if err != nil {
		t.Fatal(err)
	}
	input.Transaction.Actor.PrincipalID += "-mutated"
	input.CapabilityGrant[0] = '['
	input.RequestedAction[0] = '['
	input.ApprovalRecords[0][0] = '['
	after, err := CanonicalJSON(derived)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("derived closure aliases caller data: %v", err)
	}
}

func TestStandaloneProjectionCannotResealInvalidLocalShapes(t *testing.T) {
	value, _ := golden(t)
	input := projectionInputsFromClosure(value)
	tests := []struct {
		name   string
		mutate func(*UnsignedProjection)
	}{
		{"empty actor", func(v *UnsignedProjection) { v.Actor.PrincipalID = "" }},
		{"bad option", func(v *UnsignedProjection) { v.Options[0].OptionID = "bad option" }},
		{"bad Grant ref", func(v *UnsignedProjection) { v.CapabilityGrantRef.GrantID = "wrong" }},
		{"attacker Grant authority", func(v *UnsignedProjection) {
			v.CapabilityGrantRef.AuthorityDomain = "attacker.example"
		}},
		{"bad Approval ref", func(v *UnsignedProjection) {
			v.ApprovalPolicy.RecordRefs[0].ApprovalID = "wrong"
		}},
		{"domain projection", func(v *UnsignedProjection) {
			v.ApprovalPolicy.AuthorityDomains = []string{"forgeos.other"}
		}},
		{"nil refs", func(v *UnsignedProjection) { v.ApprovalPolicy.RecordRefs = nil }},
		{"duplicate refs", func(v *UnsignedProjection) {
			v.ApprovalPolicy.RecordRefs = append(v.ApprovalPolicy.RecordRefs,
				v.ApprovalPolicy.RecordRefs[0])
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			changed, err := cloneValue(&value.UnsignedSpec, maxProjectionBytes)
			if err != nil {
				t.Fatal(err)
			}
			changed.SpecSHA256 = ""
			test.mutate(changed)
			if _, err := SealUnsignedProjection(changed, input); err == nil {
				t.Fatal("invalid standalone projection was resealed")
			}
		})
	}
}
