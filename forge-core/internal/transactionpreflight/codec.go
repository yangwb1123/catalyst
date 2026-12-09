package transactionpreflight

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"

	op "forgeos/forge-core/internal/kerneloperationalcontract"
)

func CanonicalPlanJSON(value Plan) ([]byte, error) {
	if err := validatePlan(value); err != nil {
		return nil, err
	}
	return encode(value, maxInputBytes)
}

func CanonicalWorldJSON(value World) ([]byte, error) {
	if err := validateWorld(value); err != nil {
		return nil, err
	}
	return encode(value, maxInputBytes)
}

func CanonicalProofsJSON(value ProofSet) ([]byte, error) {
	if err := validateProofs(value); err != nil {
		return nil, err
	}
	return encode(value, maxInputBytes)
}

// PlanSHA256 derives the plan identity for a world packet. It proves no
// relation to an upstream closure; Build validates that relation separately.
func PlanSHA256(plan []byte) (string, error) {
	if _, err := decodeExact(plan, CanonicalPlanJSON); err != nil {
		return "", err
	}
	return hash(planDomain, plan), nil
}

// ProofBasisSHA256 binds a proof packet to one exact plan and comparison world.
func ProofBasisSHA256(planJSON, worldJSON []byte) (string, error) {
	plan, err := PlanSHA256(planJSON)
	if err != nil {
		return "", err
	}
	world, err := decodeExact(worldJSON, CanonicalWorldJSON)
	if err != nil || world.PlanSHA256 != plan {
		return "", fmt.Errorf("world does not bind the exact plan")
	}
	return proofBasis(plan, hash(worldDomain, worldJSON)), nil
}

const (
	planDomain   = "forgeos.aadm.transaction-consistency-plan.v1\x00"
	worldDomain  = "forgeos.aadm.declared-transaction-world.v1\x00"
	proofDomain  = "forgeos.aadm.declared-transaction-proofs.v1\x00"
	basisDomain  = "forgeos.aadm.transaction-proof-basis.v1\x00"
	reportDomain = "forgeos.aadm.transaction-consistency-preflight.v1\x00"
)

func proofBasis(planSHA, worldSHA string) string {
	// Both members are fixed-width, lowercase SHA-256 hexadecimal values.
	return hash(basisDomain, []byte(planSHA+worldSHA))
}

func decodeExact[T any](raw []byte, canonical func(T) ([]byte, error)) (T, error) {
	var value T
	if len(raw) == 0 || len(raw) > maxInputBytes || !utf8.Valid(raw) {
		return value, fmt.Errorf("input exceeds canonical byte or UTF-8 profile")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, fmt.Errorf("invalid typed input: %w", err)
	}
	encoded, err := canonical(value)
	if err != nil {
		return value, err
	}
	if !bytes.Equal(raw, encoded) {
		return value, fmt.Errorf("input is not exact canonical JSON")
	}
	return value, nil
}

func encode(value any, limit int) ([]byte, error) {
	data, err := op.CanonicalJSON(value)
	if err != nil || len(data) > limit {
		return nil, fmt.Errorf("output exceeds canonical encoding profile")
	}
	return data, nil
}

func hash(domain string, raw []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}
