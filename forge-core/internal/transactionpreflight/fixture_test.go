package transactionpreflight

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"forgeos/forge-core/internal/approvalrecordcontract"
	ats "forgeos/forge-core/internal/authorizedtransactionspeccontract"
	grant "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

type fixture struct {
	upstream []byte
	plan     Plan
	world    World
	proofs   ProofSet
	txn      *kd.DecisionTransaction
	eval     int64
}

func baseClosure(t *testing.T) *pb.Closure {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/proposal-bound-grant-request-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	return must(pb.DecodeClosure(bytes.TrimSuffix(raw, []byte{'\n'})))(t)
}

func must[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func makeFixture(t *testing.T, mode string) fixture {
	t.Helper()
	base := baseClosure(t)
	txn := base.ATSProjectionClosure.Transaction
	txn.DecisionTransactionID, txn.DecisionTransactionSHA256 = "", ""
	txn.ReadArtifactReceiptRefs = []op.ArtifactReceiptRef{}
	txn.WriteSlots, txn.WritePreconditions = []string{}, []kd.WritePrecondition{}
	txn.ProofObligations = append(txn.ProofObligations, kd.ProofObligation{
		ObligationID: "selected-resources", PredicateSHA256: strings.Repeat("b", 64),
		RequiredEvidenceKinds: []string{"artifact_receipt"},
	})
	plan := Plan{APIVersion: PlanAPI, ExpectedWorldVersion: 17, Mode: mode, Writes: []CASWrite{}}
	paths := []string{"docs/README.md", "docs/spec.md"}
	for i, path := range paths {
		addReadAndWrite(t, &plan, &txn, i, path)
	}
	sort.Slice(txn.ReadArtifactReceiptRefs, func(i, j int) bool {
		return txn.ReadArtifactReceiptRefs[i].ArtifactReceiptID < txn.ReadArtifactReceiptRefs[j].ArtifactReceiptID
	})
	action, scope := actionAndScope(t, base, mode, paths)
	txn.Options[0].RequestedActionSHA256 = must(grant.RequestedActionSHA256(action))(t)
	sealed := must(kd.SealDecisionTransaction(&txn))(t)
	closure := newUpstream(t, base, sealed, action, scope)
	plan.ClosureSHA256 = closure.ClosureSHA256
	value := fixture{upstream: must(pb.CanonicalJSON(closure))(t), plan: plan, txn: sealed, eval: sealed.CreatedAtUnixMS + 3000}
	value.world = World{APIVersion: WorldAPI, ObservedAtUnixMS: sealed.CreatedAtUnixMS + 2000,
		Version: plan.ExpectedWorldVersion, PlanSHA256: must(PlanSHA256(must(CanonicalPlanJSON(plan))(t)))(t)}
	for _, item := range plan.Reads {
		value.world.Resources = append(value.world.Resources, item.Resource)
	}
	value.proofs = fixtureProofs(t, value)
	return value
}

func addReadAndWrite(t *testing.T, plan *Plan, txn *kd.DecisionTransaction, index int, path string) {
	t.Helper()
	old := strings.Repeat(string(rune('1'+index)), 64)
	slot := "slot-" + string(rune('a'+index))
	read := ResourceVersion{ContentSHA256: old, Path: path, Version: int64(index + 7)}
	artifact := op.ArtifactRef{ArtifactKind: "repo_path", ArtifactRef: path, ArtifactSHA256: old}
	receipt := fixtureReceipt(t, txn, txn.Actor, txn.CreatedAtUnixMS-1, slot, artifact, 117)
	plan.Reads = append(plan.Reads, ReadVersion{Resource: read, Receipt: must(op.CanonicalJSON(receipt))(t)})
	txn.ReadArtifactReceiptRefs = append(txn.ReadArtifactReceiptRefs, op.ArtifactReceiptRef{
		ArtifactReceiptID: receipt.ArtifactReceiptID, ArtifactReceiptSHA256: receipt.ArtifactReceiptSHA256,
	})
	if plan.Mode == ReplaceMode {
		id := "cas-" + string(rune('a'+index))
		plan.Writes = append(plan.Writes, CASWrite{ExpectedSHA256: old, ExpectedVersion: read.Version,
			NextSHA256: strings.Repeat("3", 64), Path: path, PreconditionID: id, Slot: slot})
		txn.WriteSlots = append(txn.WriteSlots, slot)
		txn.WritePreconditions = append(txn.WritePreconditions,
			kd.WritePrecondition{ExpectedSHA256: old, PreconditionID: id, ResourceRef: path})
	}
}

func fixtureReceipt(t *testing.T, txn *kd.DecisionTransaction, producer op.Principal,
	when int64, slot string, artifact op.ArtifactRef, bytes int64) *op.ArtifactReceipt {
	t.Helper()
	return must(op.SealArtifactReceipt(&op.ArtifactReceipt{
		APIVersion: "forgeos.artifact-receipt/v1", Artifact: artifact, Bindings: txn.Bindings,
		Canonicalization: "forgeos.canonical-json/v1", ContentBytes: bytes, CreatedAtUnixMS: when,
		Kind: "ArtifactReceipt", Producer: producer, ReceiptRole: "declared_input", Slot: slot,
		TaskBinding: txn.TaskBinding,
	}))(t)
}

func actionAndScope(t *testing.T, base *pb.Closure, mode string, paths []string) (map[string]any, map[string]any) {
	t.Helper()
	action := must(grant.DecodeCanonicalRequestedAction(base.ATSProjectionClosure.RequestedAction))(t)
	if mode == ReplaceMode {
		action["effect_id"] = "repo.write"
	}
	resources := make([]any, 0, len(paths))
	for _, path := range paths {
		resources = append(resources, map[string]any{"scope_kind": "repo_path", "match": "exact", "path": path})
	}
	action["resources"] = resources
	return action, map[string]any{"effect_id": action["effect_id"], "deny": []any{},
		"allow": []any{map[string]any{"resources": resources}}}
}

func newUpstream(t *testing.T, base *pb.Closure, txn *kd.DecisionTransaction,
	action, scope map[string]any) *pb.Closure {
	t.Helper()
	grantObj := must(grant.DecodeCanonicalGrant(base.ATSProjectionClosure.CapabilityGrant))(t)
	record, ref := fixtureApproval(t, base.ATSProjectionClosure.ApprovalRecords[0], txn, action["effect_id"])
	grantObj["scope"], grantObj["approval_refs"] = scope, []any{ref}
	args := ats.DeclaredInputs{Transaction: txn, RequestedAction: must(grant.CanonicalRequestedActionJSON(action))(t),
		CapabilityGrant: fixtureGrant(t, grantObj), ApprovalRecords: [][]byte{record}}
	placeholder := must(ats.DeriveProjectionClosure(args))(t)
	request := base.ProposalBoundGrantRequest
	projected := must(pb.DeriveRequest(placeholder, pb.RequestMetadata{
		RequestedAtUnixMS: request.RequestedAtUnixMS, ExpiresAtUnixMS: request.ExpiresAtUnixMS,
		RequestedTTLMS: request.RequestedTTLMS, IdempotencyKey: request.IdempotencyKey,
	}))(t)
	grantObj["bindings"].(map[string]any)["grant_request_sha256"] = projected.RequestSHA256
	args.CapabilityGrant = fixtureGrant(t, grantObj)
	bound := must(ats.DeriveProjectionClosure(args))(t)
	return must(pb.DeriveClosure(bound, projected))(t)
}

func fixtureGrant(t *testing.T, obj map[string]any) []byte {
	t.Helper()
	obj["grant_sha256"], obj["grant_id"] = "", ""
	proof := obj["authority_proof"].(map[string]any)
	opaque := proof["proof_base64url"].(string)
	proof["proof_base64url"] = ""
	prepared, _, err := grant.PrepareGrantForSigning(obj)
	if err != nil {
		t.Fatal(err)
	}
	proof["proof_base64url"] = opaque
	// This is the copied fixture envelope proof, not a signature made by this test.
	return must(grant.CanonicalGrantJSON(must(grant.FinalizeSignedGrant(prepared, opaque))(t)))(t)
}

func fixtureApproval(t *testing.T, raw []byte, txn *kd.DecisionTransaction, effect any) ([]byte, map[string]any) {
	t.Helper()
	record := must(approvalrecordcontract.DecodeCanonicalRecord(raw))(t)
	bindings := record["bindings"].(map[string]any)
	artifact := bindings["artifacts"].([]any)[0].(map[string]any)
	artifact["artifact_ref"], artifact["artifact_sha256"] = txn.DecisionTransactionID, txn.DecisionTransactionSHA256
	record["scope"].(map[string]any)["effect_id"] = effect
	encoded := sealFixtureApproval(t, record)
	return encoded, must(approvalrecordcontract.ApprovalRef(record))(t)
}

func sealFixtureApproval(t *testing.T, record map[string]any) []byte {
	t.Helper()
	record["approval_id"], record["approval_sha256"] = "", ""
	digest := must(approvalrecordcontract.ApprovalRecordSHA256(record))(t)
	record["approval_id"], record["approval_sha256"] = "approval-record-"+digest, digest
	return must(approvalrecordcontract.CanonicalRecordJSON(record))(t)
}

func fixtureProofs(t *testing.T, value fixture) ProofSet {
	t.Helper()
	plan := must(CanonicalPlanJSON(value.plan))(t)
	world := must(CanonicalWorldJSON(value.world))(t)
	basis := must(ProofBasisSHA256(plan, world))(t)
	proofs := ProofSet{APIVersion: ProofAPI, BasisSHA256: basis}
	for _, obligation := range value.txn.ProofObligations {
		row := ProofComparison{ObligationID: obligation.ObligationID, PredicateSHA256: obligation.PredicateSHA256,
			Result: "pass_declared"}
		assertion := must(CanonicalProofAssertionJSON(basis, row.ObligationID, row.PredicateSHA256))(t)
		sum := sha256.Sum256(assertion)
		artifact := op.ArtifactRef{ArtifactKind: "transaction_proof",
			ArtifactRef: "proof/" + basis + "/" + row.ObligationID, ArtifactSHA256: hex.EncodeToString(sum[:])}
		receipt := fixtureReceipt(t, value.txn, value.txn.Verifier.Principal, value.world.ObservedAtUnixMS+1,
			row.ObligationID, artifact, int64(len(assertion)))
		row.Evidence = []ProofEvidence{{Kind: "artifact_receipt", Receipt: must(op.CanonicalJSON(receipt))(t)}}
		proofs.Proofs = append(proofs.Proofs, row)
	}
	return proofs
}

func (value fixture) clone() fixture {
	value.plan.Reads = slices.Clone(value.plan.Reads)
	value.plan.Writes = slices.Clone(value.plan.Writes)
	value.world.Resources = slices.Clone(value.world.Resources)
	value.proofs.Proofs = slices.Clone(value.proofs.Proofs)
	for i := range value.proofs.Proofs {
		value.proofs.Proofs[i].Evidence = slices.Clone(value.proofs.Proofs[i].Evidence)
	}
	// RawMessage data and the validated transaction are not modified in place.
	return value
}

func (value fixture) inputs(t *testing.T) Inputs {
	t.Helper()
	return Inputs{Upstream: value.upstream, Plan: must(CanonicalPlanJSON(value.plan))(t),
		World: must(CanonicalWorldJSON(value.world))(t), Proofs: must(CanonicalProofsJSON(value.proofs))(t),
		EvaluatedAtUnixMS: value.eval}
}

func (value fixture) rawInputs(t *testing.T) Inputs {
	t.Helper()
	return Inputs{Upstream: value.upstream, Plan: must(op.CanonicalJSON(value.plan))(t),
		World: must(op.CanonicalJSON(value.world))(t), Proofs: must(op.CanonicalJSON(value.proofs))(t),
		EvaluatedAtUnixMS: value.eval}
}

func parseReport(t *testing.T, raw []byte) report {
	t.Helper()
	var result report
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
