package pregrantintent

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	grant "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

type fixture struct {
	transaction kd.DecisionTransaction
	action      map[string]any
	receipt     op.ArtifactReceipt
	plan        PlanPayload
}

func requireValue[T any](value T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func makeFixture(t *testing.T) fixture {
	t.Helper()
	raw := requireValue(os.ReadFile("../../../docs/contracts/fixtures/kernel-decision-reference-closure-v1.json"))(t)
	native := requireValue(kd.DecodeClosure(bytes.TrimSuffix(raw, []byte{'\n'})))(t)
	txn := native.DecisionTransaction
	txn.TaskBinding.EnvironmentClass, txn.TaskBinding.EnvironmentID = "local", "fixture-local"
	txn.WritePreconditions, txn.WriteSlots = []kd.WritePrecondition{}, []string{}
	txn.ProofObligations[0].RequiredEvidenceKinds = []string{"artifact_receipt"}
	path := "docs/README.md"
	digest := strings.Repeat("a", 64)
	item := fixture{
		transaction: txn,
		plan: PlanPayload{
			APIVersion: PlanAPI, Canonicalization: canonicalization, Mode: ReadOnly,
			CAS: CASDeclaration{Applicability: NoCAS, Preconditions: []string{}}, Writes: []string{},
			ExpectedWorldVersion: 17, VersionSourceRef: "store:repo-snapshot",
			Reads: []ReadExpectation{{ContentBytes: 72, ContentSHA256: digest, ExpectedResourceVersion: 7, Path: path}},
		},
		receipt: op.ArtifactReceipt{
			APIVersion: "forgeos.artifact-receipt/v1", Canonicalization: canonicalization, Kind: "ArtifactReceipt",
			Artifact:    op.ArtifactRef{ArtifactKind: "repo_path", ArtifactRef: path, ArtifactSHA256: digest},
			TaskBinding: txn.TaskBinding, Bindings: txn.Bindings, Producer: txn.Actor,
			ReceiptRole: "declared_input", Slot: "read-source", ContentBytes: 72, CreatedAtUnixMS: txn.CreatedAtUnixMS - 100,
		},
		action: readAction(path),
	}
	item.rebindAction(t)
	item.rebindReceipt(t)
	return item
}

func readAction(path string) map[string]any {
	return map[string]any{
		"effect_id": "repo.read",
		"resources": []any{map[string]any{"scope_kind": "repo_path", "match": "exact", "path": path}},
		"usage": map[string]any{
			"call_count": int64(1), "cost_usd_micros": int64(0), "input_tokens": int64(0),
			"network_bytes": int64(0), "output_bytes": int64(100), "output_tokens": int64(0), "timeout_ms": int64(500),
		},
	}
}

func (f *fixture) rebindAction(t *testing.T) {
	t.Helper()
	digest := requireValue(grant.RequestedActionSHA256(f.action))(t)
	for i := range f.transaction.Options {
		if f.transaction.Options[i].OptionID == f.transaction.SelectedOptionID {
			f.transaction.Options[i].RequestedActionSHA256 = digest
			return
		}
	}
	t.Fatal("fixture selected option absent")
}

func (f *fixture) rebindReceipt(t *testing.T) {
	t.Helper()
	f.receipt.ArtifactReceiptID, f.receipt.ArtifactReceiptSHA256 = "", ""
	f.receipt = *requireValue(op.SealArtifactReceipt(&f.receipt))(t)
	ref := op.ArtifactReceiptRef{ArtifactReceiptID: f.receipt.ArtifactReceiptID, ArtifactReceiptSHA256: f.receipt.ArtifactReceiptSHA256}
	f.transaction.ReadArtifactReceiptRefs, f.plan.Reads[0].Receipt = []op.ArtifactReceiptRef{ref}, ref
}

func (f fixture) encode(t *testing.T) Inputs {
	t.Helper()
	f.transaction.DecisionTransactionID, f.transaction.DecisionTransactionSHA256 = "", ""
	txn := requireValue(kd.SealDecisionTransaction(&f.transaction))(t)
	return Inputs{
		DecisionTransactionJSON: requireValue(kd.CanonicalJSON(txn))(t),
		RequestedActionJSON:     requireValue(grant.CanonicalRequestedActionJSON(f.action))(t),
		ReadArtifactReceiptJSON: requireValue(op.CanonicalJSON(&f.receipt))(t),
		PlanPayloadJSON:         requireValue(CanonicalPlanPayloadJSON(f.plan))(t),
	}
}

func sha(domain string, data []byte) string {
	digest := sha256.Sum256(append([]byte(domain+"\x00"), data...))
	return hex.EncodeToString(digest[:])
}

func outputObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var result map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestBuildSealsAcyclicPlanAndExactNativeProjection(t *testing.T) {
	f := makeFixture(t)
	in := f.encode(t)
	planSHA := requireValue(PlanPayloadSHA256(in.PlanPayloadJSON))(t)
	out := requireValue(Build(in))(t)
	if err := Replay(out, in); err != nil {
		t.Fatal(err)
	}
	output := outputObject(t, out)
	if output["plan_sha256"] != planSHA ||
		planSHA != sha("forgeos.aadm.pre-grant-plan-payload.v1", in.PlanPayloadJSON) {
		t.Fatal("plan did not keep its independent identity")
	}
	txn := requireValue(kd.DecodeDecisionTransaction(in.DecisionTransactionJSON))(t)
	assertExactProjection(t, output, f, txn)
	expect := output["intent_sha256"]
	output["intent_sha256"] = ""
	if expect != sha("forgeos.aadm.pre-grant-transaction-intent.v1", requireValue(json.Marshal(output))(t)) {
		t.Fatal("intent self identity differs")
	}
}

func assertExactProjection(t *testing.T, out map[string]any, f fixture, txn *kd.DecisionTransaction) {
	t.Helper()
	expected := map[string]any{
		"actor": txn.Actor, "declared_grant_recipient": txn.Actor, "accountable_owner": txn.AccountableOwner,
		"bindings": txn.Bindings, "budget": txn.Budget, "verifier": txn.Verifier, "task_binding": txn.TaskBinding,
		"proof_obligations": txn.ProofObligations, "completion_condition": txn.CompletionCondition,
		"plan": f.plan, "selected_option_id": txn.SelectedOptionID,
		"causality": causeRefs{GoalAtomRef: txn.GoalAtomRef, GuardAtomRefs: txn.GuardAtomRefs,
			TriggerAtomRefs: txn.TriggerAtomRefs, SelectionBasisSHA256: txn.SelectionBasisSHA256},
		"decision_transaction_id": txn.DecisionTransactionID, "decision_transaction_sha256": txn.DecisionTransactionSHA256,
		"idempotency_key": txn.IdempotencyKey, "api_version": IntentAPI, "authorization": "none",
		"effect_state": "not_attempted", "proof_state": "obligations_unverified", "world_state": "declared_expectations_only",
		"canonicalization": canonicalization, "compensation": txn.Compensation, "created_at_unix_ms": txn.CreatedAtUnixMS,
	}
	for _, option := range txn.Options {
		if option.OptionID == txn.SelectedOptionID {
			expected["requested_action_sha256"], expected["capability"] = option.RequestedActionSHA256, option.Capability
		}
	}
	for field, value := range expected {
		want := requireValue(json.Marshal(value))(t)
		var projected any
		decoder := json.NewDecoder(bytes.NewReader(want))
		decoder.UseNumber()
		if err := decoder.Decode(&projected); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(requireValue(json.Marshal(out[field]))(t), requireValue(json.Marshal(projected))(t)) {
			t.Fatalf("exact intent projection differs in %s", field)
		}
	}
	if len(out) != len(expected)+2 { // The two independently checked digests.
		t.Fatal("intent added undeclared authority or unrecognized fields")
	}
}

func TestAcyclicPlanIsStableAcrossProposalOnlyDrift(t *testing.T) {
	f := makeFixture(t)
	base := f.encode(t)
	old := requireValue(Build(base))(t)
	oldMap := outputObject(t, old)
	f.transaction.IdempotencyKey = "separate-native-invocation"
	f.transaction.Verifier.IndependenceBasisSHA256 = strings.Repeat("e", 64)
	f.transaction.Actor.PrincipalID = "another-local-actor"
	f.transaction.SelectionBasisSHA256 = strings.Repeat("f", 64)
	changed := f.encode(t)
	newIntent := outputObject(t, requireValue(Build(changed))(t))
	if !bytes.Equal(changed.PlanPayloadJSON, base.PlanPayloadJSON) ||
		newIntent["intent_sha256"] == oldMap["intent_sha256"] || newIntent["plan_sha256"] != oldMap["plan_sha256"] ||
		Replay(old, changed) == nil {
		t.Fatal("acyclic plan did not remain stable while proposal identity changed")
	}
	if recipient := newIntent["declared_grant_recipient"].(map[string]any); recipient["principal_id"] != "another-local-actor" {
		t.Fatal("recipient was not exactly projected from the changed native actor")
	}
}

func TestExpectedVersionChangesCannotReplayAnOldIntent(t *testing.T) {
	for _, mutate := range []func(*PlanPayload){
		func(p *PlanPayload) { p.ExpectedWorldVersion++ },
		func(p *PlanPayload) { p.Reads[0].ExpectedResourceVersion++ },
		func(p *PlanPayload) { p.VersionSourceRef = "store:separate-snapshot" },
	} {
		f := makeFixture(t)
		oldInputs := f.encode(t)
		old := requireValue(Build(oldInputs))(t)
		mutate(&f.plan)
		newInputs := f.encode(t)
		output := requireValue(Build(newInputs))(t)
		if !bytes.Equal(oldInputs.DecisionTransactionJSON, newInputs.DecisionTransactionJSON) ||
			bytes.Equal(old, output) || Replay(old, newInputs) == nil {
			t.Fatal("expected-version changes did not bind both new seals")
		}
	}
}

func TestLocalResealCannotInventAuthorizationOrProof(t *testing.T) {
	in := makeFixture(t).encode(t)
	raw := requireValue(Build(in))(t)
	for _, alter := range []func(map[string]any){
		func(out map[string]any) { out["authorization"] = "allow" },
		func(out map[string]any) { out["proof_state"] = "verified" },
		func(out map[string]any) { out["world_state"] = "observed" },
		func(out map[string]any) { out["effect_state"] = "committed" },
		func(out map[string]any) { out["grant_issuance_receipt_id"] = "not-a-receipt" },
	} {
		out := outputObject(t, raw)
		alter(out)
		out["intent_sha256"] = ""
		out["intent_sha256"] = sha(intentDomain, requireValue(json.Marshal(out))(t))
		if Replay(requireValue(json.Marshal(out))(t), in) == nil {
			t.Fatal("a resealed authority, state or proof claim replayed")
		}
	}
}
