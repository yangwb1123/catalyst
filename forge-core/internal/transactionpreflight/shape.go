package transactionpreflight

import (
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

var lowerHash = regexp.MustCompile(`^[a-f0-9]{64}$`)
var identifier = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

func boundedPath(value string) bool {
	return len(value) > 0 && len(value) <= 1024 && utf8.ValidString(value) &&
		value != "." && value != ".." && path.Clean(value) == value &&
		!path.IsAbs(value) && !strings.HasPrefix(value, "../") &&
		!strings.ContainsAny(value, "\\:") &&
		!strings.ContainsFunc(value, unicode.IsControl)
}

func validResource(value ResourceVersion) bool {
	return boundedPath(value.Path) && value.Version > 0 && lowerHash.MatchString(value.ContentSHA256)
}

func validatePlan(plan Plan) error {
	if plan.APIVersion != PlanAPI || !lowerHash.MatchString(plan.ClosureSHA256) ||
		plan.ExpectedWorldVersion <= 0 || (plan.Mode != ReplaceMode && plan.Mode != ReadOnly) {
		return fmt.Errorf("plan API, closure identity, mode or world version is invalid")
	}
	if len(plan.Reads) == 0 || len(plan.Reads) > maxRows || plan.Writes == nil ||
		len(plan.Writes) > maxRows {
		return fmt.Errorf("plan requires a bounded nonempty read set and explicit CAS set")
	}
	for i, read := range plan.Reads {
		if !validResource(read.Resource) || (i > 0 && plan.Reads[i-1].Resource.Path >= read.Resource.Path) {
			return fmt.Errorf("plan reads must be valid, sorted and unique")
		}
		if _, err := decodeArtifact(read.Receipt); err != nil {
			return fmt.Errorf("invalid read receipt: %w", err)
		}
	}
	return validateCAS(plan)
}

func validateCAS(plan Plan) error {
	if (plan.Mode == ReadOnly && len(plan.Writes) != 0) ||
		(plan.Mode == ReplaceMode && len(plan.Writes) != len(plan.Reads)) {
		return fmt.Errorf("CAS cardinality does not match plan mode or read set")
	}
	for i, write := range plan.Writes {
		read := plan.Reads[i].Resource
		if write.Path != read.Path || write.ExpectedVersion != read.Version ||
			write.ExpectedSHA256 != read.ContentSHA256 || !lowerHash.MatchString(write.NextSHA256) ||
			write.NextSHA256 == write.ExpectedSHA256 ||
			!identifier.MatchString(write.PreconditionID) || !identifier.MatchString(write.Slot) {
			return fmt.Errorf("CAS must be sorted exact non-noop replacement of a versioned read resource")
		}
	}
	return nil
}

func validateWorld(world World) error {
	if world.APIVersion != WorldAPI || !lowerHash.MatchString(world.PlanSHA256) ||
		world.Version <= 0 || world.ObservedAtUnixMS < 0 ||
		len(world.Resources) == 0 || len(world.Resources) > maxRows {
		return fmt.Errorf("world API, plan binding, version, observation or resources are invalid")
	}
	for i, resource := range world.Resources {
		if !validResource(resource) || (i > 0 && world.Resources[i-1].Path >= resource.Path) {
			return fmt.Errorf("world resources must be valid, sorted and unique")
		}
	}
	return nil
}

func validateProofs(proofs ProofSet) error {
	if proofs.APIVersion != ProofAPI || !lowerHash.MatchString(proofs.BasisSHA256) ||
		len(proofs.Proofs) == 0 || len(proofs.Proofs) > maxRows {
		return fmt.Errorf("proof API, basis or cardinality is invalid")
	}
	for i, row := range proofs.Proofs {
		if !identifier.MatchString(row.ObligationID) || !lowerHash.MatchString(row.PredicateSHA256) ||
			row.Result != "pass_declared" || len(row.Evidence) != 1 ||
			row.Evidence[0].Kind != "artifact_receipt" ||
			(i > 0 && proofs.Proofs[i-1].ObligationID >= row.ObligationID) {
			return fmt.Errorf("proofs require exact sorted declared-pass ArtifactReceipt rows")
		}
		if _, err := decodeArtifact(row.Evidence[0].Receipt); err != nil {
			return fmt.Errorf("invalid proof receipt: %w", err)
		}
	}
	return nil
}

func decodeArtifact(raw []byte) (*op.ArtifactReceipt, error) {
	if len(raw) == 0 || len(raw) > maxReceiptBytes {
		return nil, fmt.Errorf("missing or oversized ArtifactReceipt")
	}
	return op.DecodeArtifactReceipt(raw)
}
