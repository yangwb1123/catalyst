package transactionpreflight

import (
	"fmt"
	"math"
	"reflect"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func comparePlan(plan Plan, selected selectedUpstream) error {
	closure := selected.closure
	transaction := &closure.ATSProjectionClosure.Transaction
	if plan.ClosureSHA256 != closure.ClosureSHA256 || plan.Mode != selected.mode ||
		len(plan.Reads) != len(selected.paths) ||
		len(plan.Reads) != len(transaction.ReadArtifactReceiptRefs) {
		return fmt.Errorf("plan must bind the exact closure, action mode and total declared reads")
	}
	refs := make(map[string]string, len(transaction.ReadArtifactReceiptRefs))
	for _, ref := range transaction.ReadArtifactReceiptRefs {
		refs[ref.ArtifactReceiptID] = ref.ArtifactReceiptSHA256
	}
	for i, row := range plan.Reads {
		if row.Resource.Path != selected.paths[i] {
			return fmt.Errorf("read set differs from the selected exact paths")
		}
		receipt, err := decodeArtifact(row.Receipt)
		if err != nil || !matchesReadReceipt(receipt, row.Resource, transaction) ||
			refs[receipt.ArtifactReceiptID] != receipt.ArtifactReceiptSHA256 {
			return fmt.Errorf("read receipt must exactly resolve one scoped proposal input")
		}
		delete(refs, receipt.ArtifactReceiptID)
	}
	return compareWrites(plan, transaction)
}

func matchesReadReceipt(receipt *op.ArtifactReceipt, target ResourceVersion, txn *kd.DecisionTransaction) bool {
	return receipt.ReceiptRole == "declared_input" && matchReceiptScope(receipt, txn) &&
		withinAge(receipt.CreatedAtUnixMS, txn.CreatedAtUnixMS) &&
		receipt.Artifact.ArtifactKind == "repo_path" && receipt.Artifact.ArtifactRef == target.Path &&
		receipt.Artifact.ArtifactSHA256 == target.ContentSHA256
}

func matchReceiptScope(receipt *op.ArtifactReceipt, txn *kd.DecisionTransaction) bool {
	return reflect.DeepEqual(receipt.TaskBinding, txn.TaskBinding) && receipt.Bindings == txn.Bindings
}

func compareWrites(plan Plan, txn *kd.DecisionTransaction) error {
	if len(plan.Writes) != len(txn.WritePreconditions) || len(plan.Writes) != len(txn.WriteSlots) {
		return fmt.Errorf("CAS must close over all and only frozen write preconditions and slots")
	}
	if len(plan.Writes) > 0 && plan.ExpectedWorldVersion == math.MaxInt64 {
		return fmt.Errorf("replacement cannot advance the exhausted world version")
	}
	preconditions := make(map[string]kd.WritePrecondition, len(txn.WritePreconditions))
	slots := make(map[string]bool, len(txn.WriteSlots))
	for _, condition := range txn.WritePreconditions {
		preconditions[condition.PreconditionID] = condition
	}
	for _, slot := range txn.WriteSlots {
		slots[slot] = true
	}
	for _, row := range plan.Writes {
		if row.ExpectedVersion == math.MaxInt64 {
			return fmt.Errorf("replacement cannot advance an exhausted resource version")
		}
		condition := preconditions[row.PreconditionID]
		if condition.ResourceRef != row.Path || condition.ExpectedSHA256 != row.ExpectedSHA256 || !slots[row.Slot] {
			return fmt.Errorf("CAS row is detached from its exact frozen path/hash precondition or slot")
		}
		delete(preconditions, row.PreconditionID)
		delete(slots, row.Slot)
	}
	return nil
}

func compareWorld(world World, plan Plan, planSHA string, created, evaluated int64) error {
	if world.PlanSHA256 != planSHA || world.Version != plan.ExpectedWorldVersion ||
		world.ObservedAtUnixMS < created || !withinAge(world.ObservedAtUnixMS, evaluated) ||
		len(world.Resources) != len(plan.Reads) {
		return fmt.Errorf("declared world version, plan, resource cardinality or freshness differs")
	}
	for i, resource := range world.Resources {
		if resource != plan.Reads[i].Resource {
			return fmt.Errorf("declared world read version, content or resource differs")
		}
	}
	return nil
}

func withinAge(observed, evaluated int64) bool {
	return observed >= 0 && observed <= evaluated && evaluated-observed <= maxAgeMS
}
