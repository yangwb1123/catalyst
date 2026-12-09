package transactionpreflight

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

type declaredAssertion struct {
	BasisSHA256     string `json:"basis_sha256"`
	ObligationID    string `json:"obligation_id"`
	PredicateSHA256 string `json:"predicate_sha256"`
	Result          string `json:"result"`
}

// CanonicalProofAssertionJSON emits the described artifact bytes of one
// caller-declared pass. It never evaluates the predicate or vouches for it.
func CanonicalProofAssertionJSON(basis, obligationID, predicateSHA string) ([]byte, error) {
	if !lowerHash.MatchString(basis) || !identifier.MatchString(obligationID) || !lowerHash.MatchString(predicateSHA) {
		return nil, fmt.Errorf("proof assertion basis, obligation or predicate is invalid")
	}
	return encode(declaredAssertion{BasisSHA256: basis, ObligationID: obligationID,
		PredicateSHA256: predicateSHA, Result: "pass_declared"}, maxReceiptBytes)
}

func compareProofs(proofs ProofSet, basis string, txn *kd.DecisionTransaction, observed, evaluated int64) error {
	if proofs.BasisSHA256 != basis || len(proofs.Proofs) != len(txn.ProofObligations) {
		return fmt.Errorf("proof set must cover all obligations of the exact plan and world")
	}
	for i, row := range proofs.Proofs {
		obligation := txn.ProofObligations[i]
		if row.ObligationID != obligation.ObligationID || row.PredicateSHA256 != obligation.PredicateSHA256 ||
			len(obligation.RequiredEvidenceKinds) != 1 || obligation.RequiredEvidenceKinds[0] != row.Evidence[0].Kind {
			return fmt.Errorf("unsupported or detached proof obligation/predicate/evidence kinds")
		}
		receipt, err := decodeArtifact(row.Evidence[0].Receipt)
		if err != nil || !matchesProofReceipt(receipt, row, basis, txn, observed, evaluated) {
			return fmt.Errorf("proof receipt must bind the exact declared verifier, assertion, plan and world")
		}
	}
	return nil
}

func matchesProofReceipt(receipt *op.ArtifactReceipt, row ProofComparison, basis string,
	txn *kd.DecisionTransaction, observed, evaluated int64) bool {
	if receipt.ReceiptRole != "declared_input" || receipt.Producer != txn.Verifier.Principal ||
		receipt.CreatedAtUnixMS < observed || !withinAge(receipt.CreatedAtUnixMS, evaluated) ||
		!matchReceiptScope(receipt, txn) || receipt.Slot != row.ObligationID ||
		receipt.Artifact.ArtifactKind != "transaction_proof" ||
		receipt.Artifact.ArtifactRef != "proof/"+basis+"/"+row.ObligationID {
		return false
	}
	assertion, err := CanonicalProofAssertionJSON(basis, row.ObligationID, row.PredicateSHA256)
	if err != nil || int64(len(assertion)) != receipt.ContentBytes {
		return false
	}
	digest := sha256.Sum256(assertion)
	return receipt.Artifact.ArtifactSHA256 == hex.EncodeToString(digest[:])
}
