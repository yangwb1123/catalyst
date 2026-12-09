package authorizedtransactionspeccontract

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"forgeos/forge-core/internal/approvalrecordcontract"
	"forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

func resealTransaction(t *testing.T, value *kd.DecisionTransaction,
	mutate func(*kd.DecisionTransaction)) *kd.DecisionTransaction {
	t.Helper()
	raw, err := kd.CanonicalJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	clone, err := kd.DecodeDecisionTransaction(raw)
	if err != nil {
		t.Fatal(err)
	}
	clone.DecisionTransactionID, clone.DecisionTransactionSHA256 = "", ""
	mutate(clone)
	sealed, err := kd.SealDecisionTransaction(clone)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func resealGrant(t *testing.T, raw []byte, mutate func(map[string]any)) []byte {
	t.Helper()
	grant, err := capabilitygrantcontract.DecodeCanonicalGrant(raw)
	if err != nil {
		t.Fatal(err)
	}
	proof := object(grant, "authority_proof")
	proofBytes := stringField(proof, "proof_base64url")
	grant["grant_id"], grant["grant_sha256"], proof["proof_base64url"] = "", "", ""
	mutate(grant)
	prepared, _, err := capabilitygrantcontract.PrepareGrantForSigning(grant)
	if err != nil {
		t.Fatal(err)
	}
	final, err := capabilitygrantcontract.FinalizeSignedGrant(prepared, proofBytes)
	if err != nil {
		t.Fatal(err)
	}
	result, err := capabilitygrantcontract.CanonicalGrantJSON(final)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func resealActionAndTransaction(t *testing.T, value *ProjectionClosure,
	mutate func(map[string]any)) DeclaredInputs {
	t.Helper()
	input := inputsFromClosure(value)
	action, err := decodeRequestedAction(input.RequestedAction)
	if err != nil {
		t.Fatal(err)
	}
	mutate(action)
	input.RequestedAction, err = capabilitygrantcontract.CanonicalRequestedActionJSON(action)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := capabilitygrantcontract.RequestedActionSHA256(action)
	if err != nil {
		t.Fatal(err)
	}
	input.Transaction = resealTransaction(t, input.Transaction, func(transaction *kd.DecisionTransaction) {
		for index := range transaction.Options {
			if transaction.Options[index].OptionID == transaction.SelectedOptionID {
				transaction.Options[index].RequestedActionSHA256 = digest
			}
		}
	})
	return input
}

func TestEveryPrimaryRelationRejectsDrift(t *testing.T) {
	value, _ := golden(t)
	tests := []struct {
		name   string
		mutate func(*kd.DecisionTransaction)
	}{
		{"actor", func(v *kd.DecisionTransaction) { v.Actor.PrincipalID += "-drift" }},
		{"task", func(v *kd.DecisionTransaction) { v.TaskBinding.TaskID += "-drift" }},
		{"binding", func(v *kd.DecisionTransaction) { v.Bindings.SourceRevision += "-drift" }},
		{"capability", func(v *kd.DecisionTransaction) {
			v.Options[0].Capability.CapabilityID += ".drift"
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			input := inputsFromClosure(value)
			input.Transaction = resealTransaction(t, input.Transaction, test.mutate)
			if _, err := DeriveProjectionClosure(input); err == nil {
				t.Fatal("relation drift was accepted")
			}
		})
	}
}

func TestTransactionGrantAndActionBudgetRelations(t *testing.T) {
	value, _ := golden(t)
	t.Run("transaction exceeds grant", func(t *testing.T) {
		input := inputsFromClosure(value)
		input.Transaction = resealTransaction(t, input.Transaction, func(v *kd.DecisionTransaction) {
			v.Budget.MaxCalls = 5
		})
		if _, err := DeriveProjectionClosure(input); err == nil ||
			!strings.Contains(err.Error(), "transaction budget") {
			t.Fatalf("unexpected result: %v", err)
		}
	})
	t.Run("action exceeds transaction", func(t *testing.T) {
		input := resealActionAndTransaction(t, value, func(action map[string]any) {
			object(action, "usage")["call_count"] = int64(3)
		})
		if _, err := DeriveProjectionClosure(input); err == nil ||
			!strings.Contains(err.Error(), "requested usage") {
			t.Fatalf("unexpected result: %v", err)
		}
	})
	t.Run("grant below proposal", func(t *testing.T) {
		input := inputsFromClosure(value)
		input.CapabilityGrant = resealGrant(t, input.CapabilityGrant, func(grant map[string]any) {
			object(grant, "budget")["max_calls"] = int64(1)
		})
		if _, err := DeriveProjectionClosure(input); err == nil {
			t.Fatal("undersized Grant was accepted")
		}
	})
}

func TestScopeApprovalAndCompensationRelations(t *testing.T) {
	value, _ := golden(t)
	t.Run("scope", func(t *testing.T) {
		input := resealActionAndTransaction(t, value, func(action map[string]any) {
			array(action, "resources")[0].(map[string]any)["path"] = "docs/other.md"
		})
		if _, err := DeriveProjectionClosure(input); err == nil ||
			!strings.Contains(err.Error(), "not covered") {
			t.Fatalf("unexpected result: %v", err)
		}
	})
	t.Run("duplicate approval", func(t *testing.T) {
		input := inputsFromClosure(value)
		input.ApprovalRecords = append(input.ApprovalRecords,
			append([]byte(nil), input.ApprovalRecords[0]...))
		if _, err := DeriveProjectionClosure(input); err == nil {
			t.Fatal("duplicate ApprovalRecord was accepted")
		}
	})
	t.Run("required compensation", func(t *testing.T) {
		input := inputsFromClosure(value)
		input.Transaction = resealTransaction(t, input.Transaction, func(v *kd.DecisionTransaction) {
			capability := v.Options[0].Capability
			action := v.Options[0].RequestedActionSHA256
			v.Compensation.Applicability = "required"
			v.Compensation.Capability = &capability
			v.Compensation.RequestedActionSHA256 = &action
		})
		if _, err := DeriveProjectionClosure(input); err == nil ||
			!strings.Contains(err.Error(), "required compensation is unavailable") {
			t.Fatalf("unexpected result: %v", err)
		}
	})
}

func TestApprovalRecordOrderAndIdentityAreExact(t *testing.T) {
	value, _ := golden(t)
	input := inputsFromClosure(value)
	record, err := decodeRequestedAction(input.RequestedAction)
	if err != nil || record == nil {
		t.Fatal(err)
	}
	changed := append([]byte(nil), input.ApprovalRecords[0]...)
	var generic map[string]any
	if err := json.Unmarshal(changed, &generic); err != nil {
		t.Fatal(err)
	}
	generic["approval_id"] = "approval-record-" + strings.Repeat("0", 64)
	changed, _ = json.Marshal(generic)
	input.ApprovalRecords[0] = changed
	if _, err := DeriveProjectionClosure(input); err == nil {
		t.Fatal("ApprovalRecord identity substitution was accepted")
	}
}

func additionalApprovalRecord(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/approval-record-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		ApprovalRecord json.RawMessage `json:"approval_record"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if _, err := approvalrecordcontract.DecodeCanonicalRecord(envelope.ApprovalRecord); err != nil {
		t.Fatal(err)
	}
	return append([]byte(nil), envelope.ApprovalRecord...)
}

func TestTwoValidApprovalRecordsRejectReordering(t *testing.T) {
	value, _ := golden(t)
	input := inputsFromClosure(value)
	type item struct {
		raw []byte
		ref map[string]any
		key []byte
	}
	items := make([]item, 2)
	for index, raw := range [][]byte{input.ApprovalRecords[0], additionalApprovalRecord(t)} {
		record, err := approvalrecordcontract.DecodeCanonicalRecord(raw)
		if err != nil {
			t.Fatal(err)
		}
		ref, err := approvalrecordcontract.ApprovalRef(record)
		if err != nil {
			t.Fatal(err)
		}
		key, err := canonicalBytes(ref, maxProjectionBytes)
		if err != nil {
			t.Fatal(err)
		}
		items[index] = item{raw: raw, ref: ref, key: key}
	}
	sort.Slice(items, func(left, right int) bool { return bytes.Compare(items[left].key, items[right].key) < 0 })
	refs := []any{items[0].ref, items[1].ref}
	input.CapabilityGrant = resealGrant(t, input.CapabilityGrant,
		func(grant map[string]any) { grant["approval_refs"] = refs })
	input.ApprovalRecords = [][]byte{items[0].raw, items[1].raw}
	if _, err := DeriveProjectionClosure(input); err != nil {
		t.Fatalf("two ordered valid ApprovalRecords were rejected: %v", err)
	}
	input.ApprovalRecords[0], input.ApprovalRecords[1] =
		input.ApprovalRecords[1], input.ApprovalRecords[0]
	if _, err := DeriveProjectionClosure(input); err == nil {
		t.Fatal("reordered valid ApprovalRecords were accepted")
	}
}

func TestGrantDenyOverridesAllow(t *testing.T) {
	value, _ := golden(t)
	input := inputsFromClosure(value)
	action, err := decodeRequestedAction(input.RequestedAction)
	if err != nil {
		t.Fatal(err)
	}
	resource := array(action, "resources")[0]
	input.CapabilityGrant = resealGrant(t, input.CapabilityGrant, func(grant map[string]any) {
		object(grant, "scope")["deny"] = []any{resource}
	})
	if _, err := DeriveProjectionClosure(input); err == nil ||
		!strings.Contains(err.Error(), "not covered") {
		t.Fatalf("deny relation result: %v", err)
	}
}
