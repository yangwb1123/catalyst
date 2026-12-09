package transactionpreflight

import (
	"bytes"
	"fmt"
)

type report struct {
	APIVersion           string `json:"api_version"`
	ActionSHA256         string `json:"action_sha256"`
	Authorization        string `json:"authorization"`
	Canonicalization     string `json:"canonicalization"`
	ClosureSHA256        string `json:"closure_sha256"`
	Committed            bool   `json:"committed"`
	Disposition          string `json:"disposition"`
	EvaluatedAtUnixMS    int64  `json:"evaluated_at_unix_ms"`
	GrantAuthentication  string `json:"grant_authentication"`
	GrantEnvelopeSHA256  string `json:"grant_envelope_sha256"`
	Mode                 string `json:"mode"`
	PlanAuthorityBinding string `json:"plan_authority_binding"`
	PlanSHA256           string `json:"plan_sha256"`
	ProofCount           int    `json:"proof_count"`
	ProofsSHA256         string `json:"proofs_sha256"`
	ReadCount            int    `json:"read_count"`
	ReportSHA256         string `json:"report_sha256"`
	SpecSHA256           string `json:"spec_sha256"`
	TransactionSHA256    string `json:"transaction_sha256"`
	Verified             bool   `json:"verified"`
	WorldSHA256          string `json:"world_sha256"`
	WorldVersion         int64  `json:"world_version"`
	WriteCount           int    `json:"write_count"`
}

// Build compares the supplied declarations and returns an exact report. No
// success of this comparison is permission to commit or verify anything.
func Build(input Inputs) ([]byte, error) {
	selected, err := decodeUpstream(input.Upstream, input.EvaluatedAtUnixMS)
	if err != nil {
		return nil, err
	}
	plan, err := decodeExact(input.Plan, CanonicalPlanJSON)
	if err != nil {
		return nil, fmt.Errorf("invalid consistency plan: %w", err)
	}
	if err = comparePlan(plan, selected); err != nil {
		return nil, err
	}
	return compareWorldAndProofs(input, plan, selected)
}

func compareWorldAndProofs(input Inputs, plan Plan, selected selectedUpstream) ([]byte, error) {
	world, err := decodeExact(input.World, CanonicalWorldJSON)
	if err != nil {
		return nil, fmt.Errorf("invalid world declaration: %w", err)
	}
	transaction := &selected.closure.ATSProjectionClosure.Transaction
	planSHA, worldSHA := hash(planDomain, input.Plan), hash(worldDomain, input.World)
	if err = compareWorld(world, plan, planSHA, transaction.CreatedAtUnixMS, input.EvaluatedAtUnixMS); err != nil {
		return nil, err
	}
	proofs, err := decodeExact(input.Proofs, CanonicalProofsJSON)
	if err != nil {
		return nil, fmt.Errorf("invalid proof declaration: %w", err)
	}
	if err = compareProofs(proofs, proofBasis(planSHA, worldSHA), transaction, world.ObservedAtUnixMS, input.EvaluatedAtUnixMS); err != nil {
		return nil, err
	}
	return seal(makeReport(input, selected, plan, planSHA, worldSHA, len(proofs.Proofs)))
}

func makeReport(input Inputs, selected selectedUpstream, plan Plan, planSHA, worldSHA string, proofCount int) report {
	closure := selected.closure
	ats := closure.ATSProjectionClosure
	return report{
		APIVersion: "forgeos.aadm.transaction-consistency-preflight/v1", Authorization: "none",
		ActionSHA256: closure.ProposalBoundGrantRequest.RequestedActionSHA256, Canonicalization: "forgeos.canonical-json/v1",
		ClosureSHA256: closure.ClosureSHA256, Disposition: "consistent_declarations_only",
		EvaluatedAtUnixMS: input.EvaluatedAtUnixMS, GrantAuthentication: "not_evaluated",
		GrantEnvelopeSHA256: closure.GrantEnvelopeSHA256, Mode: plan.Mode, PlanSHA256: planSHA,
		PlanAuthorityBinding: "not_bound_by_upstream_issuance",
		ProofCount:           proofCount, ProofsSHA256: hash(proofDomain, input.Proofs), ReadCount: len(plan.Reads),
		SpecSHA256: ats.UnsignedSpec.SpecSHA256, TransactionSHA256: ats.Transaction.DecisionTransactionSHA256,
		WorldSHA256: worldSHA, WorldVersion: plan.ExpectedWorldVersion, WriteCount: len(plan.Writes),
	}
}

func seal(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	raw, err := encode(value, maxReportBytes)
	if err != nil {
		return nil, err
	}
	value.ReportSHA256 = hash(reportDomain, raw)
	return encode(value, maxReportBytes)
}

// Replay reconstructs the report from all original inputs. Expected bytes
// do not steer evaluation or supply authority.
func Replay(expected []byte, input Inputs) error {
	if len(expected) == 0 || len(expected) > maxReportBytes {
		return fmt.Errorf("expected preflight report exceeds its byte profile")
	}
	raw, err := Build(input)
	if err != nil {
		return err
	}
	if !bytes.Equal(raw, expected) {
		return fmt.Errorf("preflight report differs from exact reconstruction")
	}
	return nil
}
