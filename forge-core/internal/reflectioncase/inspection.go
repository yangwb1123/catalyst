package reflectioncase

import (
	"fmt"
	"slices"

	"forgeos/forge-core/internal/governancecontract"
)

// Finding is a deterministic required follow-up, scoped to first-pass inputs.
// Severity is selected within this limited profile; it is not a gate result.
type Finding struct {
	DomainRisk string `json:"domain_risk"`
	EntityID   string `json:"entity_id"`
	FindingID  string `json:"finding_id"`
	Kind       string `json:"kind"`
	Required   bool   `json:"required"`
	Severity   string `json:"severity"`
}

type assumptionAudit struct {
	OwnerID              *string `json:"owner_id"`
	RecordID             string  `json:"record_id"`
	RecordSHA256         *string `json:"record_sha256"`
	Status               string  `json:"status"`
	UsedAsGuard          bool    `json:"used_as_guard"`
	ValidUntilUnixMS     *int64  `json:"valid_until_unix_ms"`
	ValidationPlanSHA256 *string `json:"validation_plan_sha256"`
}

type verificationAudit struct {
	CheckID    string  `json:"check_id"`
	EvidenceID *string `json:"evidence_id"`
	Status     string  `json:"status"`
}

func inspectAssumption(req AssumptionRequirement, inputs acceptedInputs) (assumptionAudit, string, error) {
	row := assumptionAudit{RecordID: req.RecordID, UsedAsGuard: req.UsedAsGuard, Status: "missing_selected_assumption"}
	record := inputs.records[req.RecordID]
	if record == nil {
		return row, row.Status, nil
	}
	if record.Claim == nil || record.Claim.Spec.ClaimType != "assumption" {
		return assumptionAudit{}, "", fmt.Errorf("assumption selector must reference native assumption")
	}
	claim := record.Claim
	planJSON, err := encode(claim.Spec.ValidationPlan, maxCaseBytes)
	if err != nil {
		return assumptionAudit{}, "", err
	}
	digest, plan := record.Digest(), rawDigest(planJSON)
	row.RecordSHA256, row.ValidationPlanSHA256, row.OwnerID = &digest, &plan, &claim.Spec.Owner.PrincipalID
	row.ValidUntilUnixMS = claim.Status.ValidUntilUnixMS
	now := inputs.caseValue.Binding.AsOfUnixMS
	switch {
	case claim.Metadata.CreatedAtUnixMS > now || claim.Status.ValidFromUnixMS > now:
		row.Status = "not_yet_valid_at_declared_time"
	case claim.Status.ValidUntilUnixMS != nil && now >= *claim.Status.ValidUntilUnixMS:
		row.Status = "expired_at_declared_time"
	default:
		row.Status = claim.Status.State
	}
	return row, "unverified_assumption", nil
}

func inspectVerification(req VerificationRequirement, inputs acceptedInputs) (verificationAudit, string, error) {
	row := verificationAudit{CheckID: req.CheckID, EvidenceID: req.EvidenceID, Status: "missing_selected_command_observation"}
	if req.EvidenceID == nil || inputs.records[*req.EvidenceID] == nil {
		return row, row.Status, nil
	}
	record := inputs.records[*req.EvidenceID]
	evidence := record.Evidence
	if evidence == nil || !exactVerificationScope(req, inputs.caseValue.Binding, evidence) {
		return verificationAudit{}, "", fmt.Errorf("selected verification does not bind exact declared check, artifact and task")
	}
	now := inputs.caseValue.Binding.AsOfUnixMS
	switch {
	// Native validation binds ObservedAtUnixMS at or before both CreatedAt
	// and ValidFrom, so these bounds also exclude future observations.
	case evidence.Status.State != "valid" || evidence.Status.ValidFromUnixMS > now || evidence.Metadata.CreatedAtUnixMS > now ||
		evidence.Status.ValidUntilUnixMS != nil && now >= *evidence.Status.ValidUntilUnixMS:
		row.Status = "stale_unavailable_or_ineligible_command_observation"
	case !inputs.witnessed[*req.EvidenceID]:
		row.Status = "command_adaptation_witness_missing"
	case *evidence.Spec.Locator.ExitCode != 0:
		row.Status = "declared_nonzero_exit"
	default:
		row.Status = "declared_exit_zero_not_a_pass"
		return row, "verification_not_authenticated", nil
	}
	return row, row.Status, nil
}

func exactVerificationScope(req VerificationRequirement, b Binding, e *governancecontract.EvidenceRecord) bool {
	spec := e.Spec
	return spec.EvidenceType == req.EvidenceType && spec.Locator.ExitCode != nil &&
		spec.Collector.ParametersSHA256 == req.CommandSHA256 &&
		spec.Collector.RunID == b.RunID && e.Metadata.Scope == b.TaskID &&
		len(spec.Subjects) == 2 &&
		slices.Contains(spec.Subjects, "artifact:"+b.ArtifactSHA256) &&
		slices.Contains(spec.Subjects, "check:"+req.CheckID)
}
