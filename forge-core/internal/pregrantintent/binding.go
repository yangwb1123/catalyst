package pregrantintent

import (
	"fmt"

	grant "forgeos/forge-core/internal/capabilitygrantcontract"
	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func validateProposal(txn *kd.DecisionTransaction) error {
	task := txn.TaskBinding
	if task.EnvironmentClass != "local" || task.AttemptID != nil || task.TargetID != nil {
		return fmt.Errorf("only local pre-attempt proposals without target are supported")
	}
	if len(txn.ReadArtifactReceiptRefs) != 1 || len(txn.WriteSlots) != 0 ||
		len(txn.WritePreconditions) != 0 || txn.Compensation.Applicability != "not_applicable" {
		return fmt.Errorf("local read-only proposal requires one read reference, no writes or compensation")
	}
	if len(txn.ProofObligations) == 0 || len(txn.ProofObligations) > maxObligations ||
		sameDeclaredIdentity(txn.Verifier.Principal, txn.Actor) ||
		sameDeclaredIdentity(txn.Verifier.Principal, txn.AccountableOwner) ||
		txn.Verifier.TimeoutMS > maxTimeoutMS {
		return fmt.Errorf("declared proof inventory or verifier is outside the bounded profile")
	}
	for _, obligation := range txn.ProofObligations {
		if len(obligation.RequiredEvidenceKinds) != 1 || obligation.RequiredEvidenceKinds[0] != "artifact_receipt" {
			return fmt.Errorf("only artifact-receipt proof requirements are supported")
		}
	}
	return nil
}

func sameDeclaredIdentity(left, right op.Principal) bool {
	return left.AuthorityDomain == right.AuthorityDomain && left.PrincipalID == right.PrincipalID
}

func bindAction(raw []byte, txn *kd.DecisionTransaction, want ReadExpectation) (kd.DecisionOption, error) {
	action, err := grant.DecodeCanonicalRequestedAction(raw)
	if err != nil {
		return kd.DecisionOption{}, fmt.Errorf("invalid native requested action: %w", err)
	}
	if err := validateReadAction(action, txn.Budget, want); err != nil {
		return kd.DecisionOption{}, err
	}
	digest, err := grant.RequestedActionSHA256(action)
	if err != nil {
		return kd.DecisionOption{}, err
	}
	for _, option := range txn.Options {
		if option.OptionID == txn.SelectedOptionID && option.RequestedActionSHA256 == digest {
			return option, nil
		}
	}
	return kd.DecisionOption{}, fmt.Errorf("requested action is detached from the selected native option")
}

func validateReadAction(action map[string]any, budget kd.Budget, want ReadExpectation) error {
	resources := action["resources"].([]any) // Native shape already validated.
	if action["effect_id"] != "repo.read" || len(resources) != 1 {
		return fmt.Errorf("only one exact repo.read resource is supported")
	}
	resource := resources[0].(map[string]any)
	if resource["scope_kind"] != "repo_path" || resource["match"] != "exact" || resource["path"] != want.Path {
		return fmt.Errorf("requested action does not name the exact planned repository path")
	}
	usage := action["usage"].(map[string]any)
	for _, field := range []string{"cost_usd_micros", "network_bytes", "input_tokens", "output_tokens"} {
		if usage[field] != int64(0) {
			return fmt.Errorf("local read usage must not declare network, token or cost activity")
		}
	}
	output, timeout := usage["output_bytes"].(int64), usage["timeout_ms"].(int64)
	if usage["call_count"] != int64(1) || output < want.ContentBytes ||
		output > maxReadBytes || output > budget.MaxOutputBytes || timeout > maxTimeoutMS || timeout > budget.TimeoutMS {
		return fmt.Errorf("requested read usage exceeds the local profile, proposal budget or exact resource size")
	}
	return nil
}

func bindReceipt(raw []byte, txn *kd.DecisionTransaction, want ReadExpectation) error {
	receipt, err := op.DecodeArtifactReceipt(raw)
	if err != nil {
		return fmt.Errorf("invalid native read artifact receipt: %w", err)
	}
	ref := op.ArtifactReceiptRef{ArtifactReceiptID: receipt.ArtifactReceiptID, ArtifactReceiptSHA256: receipt.ArtifactReceiptSHA256}
	if want.Receipt != ref || txn.ReadArtifactReceiptRefs[0] != ref ||
		receipt.ReceiptRole != "declared_input" || receipt.ProducerInvocationRef != nil ||
		receipt.TaskBinding != txn.TaskBinding || receipt.Bindings != txn.Bindings ||
		receipt.CreatedAtUnixMS > txn.CreatedAtUnixMS || txn.CreatedAtUnixMS-receipt.CreatedAtUnixMS > maxReceiptAgeMS {
		return fmt.Errorf("read declaration is detached from the exact scoped proposal input")
	}
	artifact := op.ArtifactRef{ArtifactKind: "repo_path", ArtifactRef: want.Path, ArtifactSHA256: want.ContentSHA256}
	if receipt.Artifact != artifact || receipt.ContentBytes != want.ContentBytes {
		return fmt.Errorf("read declaration path, digest or byte count differs")
	}
	return nil
}
