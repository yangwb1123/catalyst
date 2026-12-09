package grantrequestsetcontract

import (
	"reflect"
	"sort"
	"testing"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	pb "forgeos/forge-core/internal/proposalboundgrantrequestcontract"
)

type proposalMutation func(*pb.Request, *kd.DecisionTransaction, map[string]any)

func primaryParts(t *testing.T) (*pb.Request, *kd.DecisionTransaction, map[string]any) {
	t.Helper()
	value, _ := golden(t)
	entry := &value.Entries[1]
	action, err := validateAction(entry.RequestedAction)
	if err != nil {
		t.Fatal(err)
	}
	return &entry.ProposalBoundGrantRequest, &entry.Transaction, action
}

func bindActionDigest(t *testing.T, request *pb.Request, transaction *kd.DecisionTransaction,
	action map[string]any) {
	t.Helper()
	digest, err := actionDigest(action)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := selectedOption(transaction)
	if err != nil {
		t.Fatal(err)
	}
	request.RequestedActionSHA256, selected.RequestedActionSHA256 = digest, digest
}

func basicProposalMutations() []struct {
	name   string
	mutate proposalMutation
} {
	return []struct {
		name   string
		mutate proposalMutation
	}{
		{"proposal", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.ProposalRef.DecisionTransactionID = "decision-transaction-drift"
		}},
		{"selected option", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.SelectedOptionID = "another-option"
		}},
		{"action digest", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.RequestedActionSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		}},
		{"capability", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.Capability.CapabilityID = "another-capability"
		}},
		{"subject", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.Subject.PrincipalID = "another-principal"
		}},
		{"task", func(r *pb.Request, _ *kd.DecisionTransaction, _ map[string]any) {
			r.TaskBinding.TaskID = "another-task"
		}},
		{"common binding", func(_ *pb.Request, tx *kd.DecisionTransaction, _ map[string]any) {
			tx.Bindings.ContextSHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		}},
		{"transaction budget", func(r *pb.Request, tx *kd.DecisionTransaction, _ map[string]any) {
			tx.Budget.MaxCalls = r.Budget.MaxCalls + 1
		}},
	}
}

func actionProposalMutations(t *testing.T) []struct {
	name   string
	mutate proposalMutation
} {
	return []struct {
		name   string
		mutate proposalMutation
	}{
		{"effect", func(r *pb.Request, tx *kd.DecisionTransaction, action map[string]any) {
			action["effect_id"] = "repo.write"
			bindActionDigest(t, r, tx, action)
		}},
		{"scope", func(r *pb.Request, tx *kd.DecisionTransaction, action map[string]any) {
			resources := action["resources"].([]any)
			resources[0].(map[string]any)["path"] = "outside/README.md"
			bindActionDigest(t, r, tx, action)
		}},
		{"deny", func(r *pb.Request, tx *kd.DecisionTransaction, action map[string]any) {
			r.Scope.Deny = append(r.Scope.Deny, r.Scope.Allow[0].Resources[0])
			bindActionDigest(t, r, tx, action)
		}},
		{"usage", func(r *pb.Request, tx *kd.DecisionTransaction, action map[string]any) {
			action["usage"].(map[string]any)["output_bytes"] = r.Budget.MaxOutputBytes + 1
			bindActionDigest(t, r, tx, action)
		}},
	}
}

func TestEntryProposalActionCapabilitySubjectBudgetAndScopeRelations(t *testing.T) {
	mutations := append(basicProposalMutations(), actionProposalMutations(t)...)
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			request, transaction, action := primaryParts(t)
			if err := validateProposalRelations(request, transaction, action); err != nil {
				t.Fatalf("baseline: %v", err)
			}
			mutation.mutate(request, transaction, action)
			if err := validateProposalRelations(request, transaction, action); err == nil {
				t.Fatal("relation mutation was accepted")
			}
		})
	}
}

func TestAllCommonTransactionBindingsFailClosed(t *testing.T) {
	request, transaction, action := primaryParts(t)
	typeOf := reflect.TypeOf(request.Bindings)
	for _, name := range []string{"ContextSHA256", "PolicySHA256", "SourceRevision", "SourceTreeSHA256"} {
		field, ok := typeOf.FieldByName(name)
		if !ok {
			t.Fatalf("binding field %s is absent", name)
		}
		t.Run(field.Name, func(t *testing.T) {
			changed := *transaction
			reflect.ValueOf(&changed.Bindings).Elem().FieldByName(name).SetString("drift")
			if err := validateProposalRelations(request, &changed, action); err == nil {
				t.Fatal("binding mutation was accepted")
			}
		})
	}
}

func TestPublicBindingsWindowAndCohortFailClosed(t *testing.T) {
	value, _ := golden(t)
	bindingType := reflect.TypeOf(value.Bindings)
	for index := 0; index < bindingType.NumField(); index++ {
		name := bindingType.Field(index).Name
		t.Run("binding "+name, func(t *testing.T) {
			changed := cloneSet(t, value)
			reflect.ValueOf(&changed.Bindings).Elem().FieldByName(name).SetString("drift")
			if err := validateEntrySetRelations(changed, &changed.Entries[0]); err == nil {
				t.Fatal("public binding mutation was accepted")
			}
		})
	}
	windowMutations := []func(*GrantRequestSet){
		func(v *GrantRequestSet) { v.RequestedAtUnixMS++ }, func(v *GrantRequestSet) { v.ExpiresAtUnixMS++ },
	}
	for index, mutate := range windowMutations {
		changed := cloneSet(t, value)
		mutate(changed)
		if err := validateEntrySetRelations(changed, &changed.Entries[0]); err == nil {
			t.Fatalf("window mutation %d was accepted", index)
		}
	}
	assertCohortMutations(t, value)
}

func assertCohortMutations(t *testing.T, value *GrantRequestSet) {
	t.Helper()
	fields := []string{"RunID", "ChangeID", "ProjectID", "EnvironmentClass", "EnvironmentID"}
	for _, name := range fields {
		t.Run("cohort "+name, func(t *testing.T) {
			changed := cloneSet(t, value)
			task := &changed.Entries[2].ProposalBoundGrantRequest.TaskBinding
			reflect.ValueOf(task).Elem().FieldByName(name).SetString("drift")
			if err := validateEntrySetRelations(changed, &changed.Entries[2]); err == nil {
				t.Fatal("cohort mutation was accepted")
			}
		})
	}
}

func sealEntryRequest(t *testing.T, entry *Entry) {
	t.Helper()
	request := entry.ProposalBoundGrantRequest
	request.RequestID, request.RequestSHA256 = "", ""
	sealed, err := pb.SealRequest(&request)
	if err != nil {
		t.Fatal(err)
	}
	entry.ProposalBoundGrantRequest = *sealed
}

func sealEntryTransaction(t *testing.T, entry *Entry) {
	t.Helper()
	transaction := entry.Transaction
	transaction.DecisionTransactionID, transaction.DecisionTransactionSHA256 = "", ""
	sealed, err := kd.SealDecisionTransaction(&transaction)
	if err != nil {
		t.Fatal(err)
	}
	entry.Transaction = *sealed
	entry.ProposalBoundGrantRequest.ProposalRef.DecisionTransactionID = sealed.DecisionTransactionID
	entry.ProposalBoundGrantRequest.ProposalRef.DecisionTransactionSHA256 = sealed.DecisionTransactionSHA256
	sealEntryRequest(t, entry)
}

func sortEntries(value *GrantRequestSet) {
	sort.Slice(value.Entries, func(left, right int) bool {
		return value.Entries[left].ProposalBoundGrantRequest.RequestSHA256 <
			value.Entries[right].ProposalBoundGrantRequest.RequestSHA256
	})
}

func TestEntrySortingAndDuplicateIdentitiesFailClosed(t *testing.T) {
	value, _ := golden(t)
	mutations := []struct {
		name   string
		mutate func(*GrantRequestSet)
	}{
		{"ordering", func(v *GrantRequestSet) { v.Entries[0], v.Entries[1] = v.Entries[1], v.Entries[0] }},
		{"duplicate entry", func(v *GrantRequestSet) { v.Entries[1] = v.Entries[0] }},
		{"request key", func(v *GrantRequestSet) {
			v.Entries[2].ProposalBoundGrantRequest.IdempotencyKey =
				v.Entries[1].ProposalBoundGrantRequest.IdempotencyKey
			sealEntryRequest(t, &v.Entries[2])
			sortEntries(v)
		}},
		{"transaction key", func(v *GrantRequestSet) {
			v.Entries[2].Transaction.IdempotencyKey = v.Entries[1].Transaction.IdempotencyKey
			sealEntryTransaction(t, &v.Entries[2])
			sortEntries(v)
		}},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			changed := cloneSet(t, value)
			mutation.mutate(changed)
			if _, err := validateEntries(changed); err == nil {
				t.Fatal("entry identity mutation was accepted")
			}
		})
	}
}

func matrixFixture(t *testing.T) (*GrantRequestSet, []map[string]any) {
	t.Helper()
	value, _ := golden(t)
	actions := make([]map[string]any, len(value.Entries))
	for index := range value.Entries {
		action, err := validateAction(value.Entries[index].RequestedAction)
		if err != nil {
			t.Fatal(err)
		}
		actions[index] = action
	}
	return value, actions
}

func sortMatrix(value *GrantRequestSet) {
	sort.Slice(value.GrantRelationMatrix, func(left, right int) bool {
		a, b := value.GrantRelationMatrix[left], value.GrantRelationMatrix[right]
		return a.PrimaryRequestSHA256+"\x00"+a.RequestRole+"\x00"+a.RequestSHA256 <
			b.PrimaryRequestSHA256+"\x00"+b.RequestRole+"\x00"+b.RequestSHA256
	})
}

type matrixMutation func(*GrantRequestSet, []map[string]any)

func TestMatrixSortingDuplicatesOrphansAndRoleCardinality(t *testing.T) {
	mutations := []struct {
		name   string
		mutate matrixMutation
	}{
		{"ordering", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[0], v.GrantRelationMatrix[1] =
				v.GrantRelationMatrix[1], v.GrantRelationMatrix[0]
		}},
		{"duplicate", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[2] = v.GrantRelationMatrix[1]
			sortMatrix(v)
		}},
		{"orphan request", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[2].RequestSHA256 = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
		}},
		{"orphan primary", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[2].PrimaryRequestSHA256 = "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
			sortMatrix(v)
		}},
		{"primary self", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[1].PrimaryRequestSHA256 = v.GrantRelationMatrix[0].RequestSHA256
			sortMatrix(v)
		}},
		{"missing verifier", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[2].RequestRole = "compensation"
			sortMatrix(v)
		}},
		{"unknown role", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix[2].RequestRole = "worker"
			sortMatrix(v)
		}},
		{"row count", func(v *GrantRequestSet, _ []map[string]any) {
			v.GrantRelationMatrix = v.GrantRelationMatrix[:2]
		}},
	}
	assertMatrixMutations(t, mutations)
}

func TestVerifierAndCompensationRelationsFailClosed(t *testing.T) {
	mutations := []struct {
		name   string
		mutate matrixMutation
	}{
		{"compensation cardinality", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[1].Transaction.Compensation.Applicability = "not_applicable"
		}},
		{"support recursion", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[0].Transaction.Compensation.Applicability = "required"
		}},
		{"verifier capability", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[2].ProposalBoundGrantRequest.Capability.CapabilityID = "drift"
		}},
		{"verifier subject", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[2].ProposalBoundGrantRequest.Subject.PrincipalID = "drift"
		}},
		{"verifier action timeout", func(_ *GrantRequestSet, actions []map[string]any) {
			actions[2]["usage"].(map[string]any)["timeout_ms"] = int64(2001)
		}},
		{"verifier request timeout", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[2].ProposalBoundGrantRequest.Budget.TimeoutMS = 2001
		}},
		{"verifier transaction timeout", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[2].Transaction.Budget.TimeoutMS = 2001
		}},
		{"compensation capability", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[0].ProposalBoundGrantRequest.Capability.CapabilityID = "drift"
		}},
		{"compensation action", func(v *GrantRequestSet, _ []map[string]any) {
			v.Entries[0].ProposalBoundGrantRequest.RequestedActionSHA256 =
				"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		}},
	}
	assertMatrixMutations(t, mutations)
}

func assertMatrixMutations(t *testing.T, mutations []struct {
	name   string
	mutate matrixMutation
}) {
	t.Helper()
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			value, actions := matrixFixture(t)
			if err := validateMatrix(value, actions); err != nil {
				t.Fatalf("baseline: %v", err)
			}
			mutation.mutate(value, actions)
			if err := validateMatrix(value, actions); err == nil {
				t.Fatal("matrix relation mutation was accepted")
			}
		})
	}
}
