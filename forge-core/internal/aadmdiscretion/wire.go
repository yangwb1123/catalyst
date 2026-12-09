package aadmdiscretion

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/changeplanning"
)

const (
	reportAPI      = "forgeos.governance.source-bound-discretion-preview/v1"
	reportDomain   = "forgeos.governance.source-bound-discretion-preview.v1\x00"
	maxReportBytes = 128 << 10
)

type autonomy struct {
	Execution   string `json:"execution"`
	Information string `json:"information"`
	Learning    string `json:"learning"`
	Planning    string `json:"planning"`
}

type report struct {
	APIVersion             string                 `json:"api_version"`
	Authorization          string                 `json:"authorization"`
	Canonicalization       string                 `json:"canonicalization"`
	ChangeID               string                 `json:"change_id"`
	EffectiveExecution     string                 `json:"effective_execution"`
	Freshness              string                 `json:"freshness"`
	HumanReview            string                 `json:"human_review"`
	IndependentRiskReview  string                 `json:"independent_risk_review"`
	MinimumMateriality     string                 `json:"minimum_materiality"`
	PlanningArtifactSHA256 string                 `json:"planning_artifact_sha256"`
	PlanningReportSHA256   string                 `json:"planning_report_sha256"`
	PolicyCeiling          autonomy               `json:"policy_ceiling"`
	Profile                changeplanning.Witness `json:"profile"`
	ProjectID              string                 `json:"project_id"`
	ReportSHA256           string                 `json:"report_sha256"`
	RuleCatalog            changeplanning.Witness `json:"rule_catalog"`
	RuleField              ruleField              `json:"rule_field"`
	RunID                  string                 `json:"run_id"`
	ScopeStatus            string                 `json:"scope_status"`
	SourceEnvelopeSHA256   string                 `json:"source_envelope_sha256"`
	SourceManifestSHA256   string                 `json:"source_manifest_sha256"`
	Task                   taskSelection          `json:"task"`
}

func newReport(task taskSelection, rules []Rule, source planningSource, raw []byte, profileProof, ruleProof changeplanning.Witness) report {
	ceiling := autonomy{"none", "scoped_investigation", "candidate_proposals_only", "clarify_scope"}
	human := "undetermined"
	if (source.Floor.MinimumWorkflow != nil && source.Floor.MinimumWorkflow.HumanGateRequired) ||
		known(source.Risk.HighestKnownSeverity, "high", "critical") {
		human = "required_by_known_risk_or_floor"
	}
	switch task.Kind {
	case localUI:
		ceiling = autonomy{"small_reversible_local_experiment_only_if_separately_authorized", "local_context",
			"candidate_proposals_only", "local_variants"}
	case highRiskMigration:
		ceiling = autonomy{"none", "broad_investigation", "candidate_proposals_only", "explore_differentiated_options"}
		human = "required_by_known_risk_or_floor"
	}
	return report{
		APIVersion: reportAPI, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1", ChangeID: source.ChangeID,
		EffectiveExecution: "none", Freshness: "unknown", HumanReview: human, MinimumMateriality: source.Floor.MinimumMateriality,
		IndependentRiskReview:  source.IndependentRiskReview,
		PlanningArtifactSHA256: rawSHA(raw), PlanningReportSHA256: source.ReportSHA256, PolicyCeiling: ceiling,
		Profile: profileProof, ProjectID: source.ProjectID, RuleCatalog: ruleProof, RuleField: chooseRules(task.Kind, rules),
		RunID: source.RunID, ScopeStatus: "declared_selected_rule_inventory_not_authenticated",
		SourceEnvelopeSHA256: source.SourceEnvelopeSHA256, SourceManifestSHA256: source.SourceManifestSHA256, Task: task,
	}
}

func sealReport(out report) ([]byte, error) {
	out.ReportSHA256 = ""
	raw, err := canonicalWire(out)
	if err != nil || len(raw) > maxReportBytes-64 {
		return nil, fmt.Errorf("rule field report is outside bounds")
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(reportDomain))
	_, _ = digest.Write(raw)
	out.ReportSHA256 = hex.EncodeToString(digest.Sum(nil))
	return canonicalWire(out)
}

func canonicalWire(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'}), nil
}

func rawSHA(value []byte) string {
	d := sha256.Sum256(value)
	return hex.EncodeToString(d[:])
}
