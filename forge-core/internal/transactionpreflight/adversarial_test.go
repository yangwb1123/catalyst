package transactionpreflight

import (
	"math"
	"strings"
	"testing"

	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func TestTypedPlanAndObservationFailClosed(t *testing.T) {
	base := makeFixture(t, ReplaceMode)
	cases := []struct {
		name, diagnostic string
		mutate           func(*fixture)
	}{
		{"no version", "reads must be valid", func(v *fixture) { v.plan.Reads[0].Resource.Version = 0 }},
		{"missing CAS", "CAS cardinality", func(v *fixture) { v.plan.Writes = v.plan.Writes[:1] }},
		{"CAS version differs", "CAS must be sorted", func(v *fixture) { v.plan.Writes[0].ExpectedVersion++ }},
		{"CAS resource differs", "CAS must be sorted", func(v *fixture) { v.plan.Writes[0].Path = "../other" }},
		{"CAS noop", "CAS must be sorted", func(v *fixture) {
			v.plan.Writes[0].NextSHA256 = v.plan.Writes[0].ExpectedSHA256
		}},
		{"CAS repeated slot", "detached", func(v *fixture) { v.plan.Writes[1].Slot = v.plan.Writes[0].Slot }},
		{"CAS swapped precondition", "detached", func(v *fixture) {
			v.plan.Writes[0].PreconditionID = v.plan.Writes[1].PreconditionID
		}},
		{"read outside Grant action", "selected exact paths", func(v *fixture) {
			v.plan.Reads[0].Resource.Path = "docs/OTHER.md"
			v.plan.Writes[0].Path = "docs/OTHER.md"
		}},
		{"exhausted world", "exhausted world version", func(v *fixture) { v.plan.ExpectedWorldVersion = math.MaxInt64 }},
		{"world version changed", "declared world version", func(v *fixture) { v.world.Version++ }},
		{"resource version changed", "world read version", func(v *fixture) { v.world.Resources[0].Version++ }},
		{"world missing a read", "resource cardinality", func(v *fixture) { v.world.Resources = v.world.Resources[1:] }},
		{"world content changed", "world read version", func(v *fixture) {
			v.world.Resources[0].ContentSHA256 = strings.Repeat("f", 64)
		}},
		{"stale world", "freshness", func(v *fixture) { v.eval = v.world.ObservedAtUnixMS + maxAgeMS + 1 }},
		{"future world", "freshness", func(v *fixture) { v.world.ObservedAtUnixMS = v.eval + 1 }},
		{"world predates proposal", "freshness", func(v *fixture) { v.world.ObservedAtUnixMS = v.txn.CreatedAtUnixMS - 1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			value := base.clone()
			tc.mutate(&value)
			reject(t, value.rawInputs(t), tc.diagnostic)
		})
	}
}

func TestProofStateTotalityAndSplicesFailClosed(t *testing.T) {
	base := makeFixture(t, ReplaceMode)
	for _, tc := range []struct {
		name, diagnostic string
		mutate           func(*ProofSet)
	}{
		{"only one proof", "cover all obligations", func(v *ProofSet) { v.Proofs = v.Proofs[:1] }},
		{"unknown", "declared-pass", func(v *ProofSet) { v.Proofs[0].Result = "unknown" }},
		{"predicate drift", "detached proof", func(v *ProofSet) { v.Proofs[0].PredicateSHA256 = strings.Repeat("6", 64) }},
		{"unsupported evidence kind", "declared-pass", func(v *ProofSet) { v.Proofs[0].Evidence[0].Kind = "other" }},
		{"detached receipt", "exact declared verifier", func(v *ProofSet) {
			v.Proofs[0].Evidence[0].Receipt = v.Proofs[1].Evidence[0].Receipt
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := base.clone()
			tc.mutate(&value.proofs)
			reject(t, value.rawInputs(t), tc.diagnostic)
		})
	}
}

func TestSealValidButWrongProofReceiptRejected(t *testing.T) {
	base := makeFixture(t, ReplaceMode)
	for _, tc := range []struct {
		name   string
		mutate func(*op.ArtifactReceipt, fixture)
	}{
		{"wrong principal", func(r *op.ArtifactReceipt, v fixture) { r.Producer = v.txn.Actor }},
		{"frozen assertion bytes differ", func(r *op.ArtifactReceipt, _ fixture) { r.ContentBytes++ }},
		{"different policy", func(r *op.ArtifactReceipt, _ fixture) { r.Bindings.PolicySHA256 = strings.Repeat("f", 64) }},
		{"wrong result digest", func(r *op.ArtifactReceipt, _ fixture) { r.Artifact.ArtifactSHA256 = strings.Repeat("f", 64) }},
		{"predates world", func(r *op.ArtifactReceipt, v fixture) { r.CreatedAtUnixMS = v.world.ObservedAtUnixMS - 1 }},
		{"future proof", func(r *op.ArtifactReceipt, v fixture) { r.CreatedAtUnixMS = v.eval + 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := base.clone()
			field := &value.proofs.Proofs[0].Evidence[0].Receipt
			receipt := must(op.DecodeArtifactReceipt(*field))(t)
			receipt.ArtifactReceiptID, receipt.ArtifactReceiptSHA256 = "", ""
			tc.mutate(receipt, value)
			*field = must(op.CanonicalJSON(must(op.SealArtifactReceipt(receipt))(t)))(t)
			reject(t, value.inputs(t), "proof receipt must bind")
		})
	}
}

func TestResealedReadReceiptCannotMoveBetweenTasks(t *testing.T) {
	value := makeFixture(t, ReplaceMode)
	field := &value.plan.Reads[0].Receipt
	receipt := must(op.DecodeArtifactReceipt(*field))(t)
	receipt.ArtifactReceiptID, receipt.ArtifactReceiptSHA256 = "", ""
	receipt.TaskBinding.TaskID = "detached-task"
	*field = must(op.CanonicalJSON(must(op.SealArtifactReceipt(receipt))(t)))(t)
	reject(t, value.inputs(t), "read receipt must exactly resolve")
}
