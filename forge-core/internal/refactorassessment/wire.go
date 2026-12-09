package refactorassessment

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourceevidence"
)

const (
	assessmentAPI     = "forgeos.governance.source-bound-godfile-refactor-assessment/v1"
	assessmentDomain  = "forgeos.governance.source-bound-godfile-refactor-assessment.v1\x00"
	maxAssessmentWire = 2 << 20
)

type sourceProof struct {
	Bytes         int64  `json:"bytes"`
	ContentSHA256 string `json:"content_sha256"`
	EntrySHA256   string `json:"entry_sha256"`
	Path          string `json:"path"`
	PathSHA256    string `json:"path_sha256"`
}

type report struct {
	APIVersion             string                `json:"api_version"`
	Atomic                 bool                  `json:"atomic"`
	Authorization          string                `json:"authorization"`
	Canonicalization       string                `json:"canonicalization"`
	Capture                sourceevidence.Anchor `json:"capture"`
	CharacterizationStatus string                `json:"characterization_status"`
	CrossFileFanInStatus   string                `json:"cross_file_fan_in_status"`
	FreshnessStatus        string                `json:"freshness_status"`
	HistoryCouplingStatus  string                `json:"history_coupling_status"`
	Metrics                *metricsEvidence      `json:"metrics"`
	MetricsStatus          string                `json:"metrics_status"`
	MigrationStatus        string                `json:"migration_status"`
	Plan                   *planDeclaration      `json:"plan"`
	PlanSource             *sourceProof          `json:"plan_source"`
	PlanStatus             string                `json:"plan_status"`
	ReportSHA256           string                `json:"report_sha256"`
	RequiresReview         bool                  `json:"requires_review"`
	ResponsibilityMap      []boundResponsibility `json:"responsibility_map"`
	RollbackStatus         string                `json:"rollback_status"`
	RuntimeEffectsStatus   string                `json:"runtime_effects_status"`
	Scope                  string                `json:"scope"`
	Selected               Selector              `json:"selected"`
	SemanticCohesionStatus string                `json:"semantic_cohesion_status"`
	Source                 sourceProof           `json:"source"`
	SystemImpactStatus     string                `json:"system_impact_status"`
	TestabilityStatus      string                `json:"testability_status"`
}

type boundResponsibility struct {
	DeclaredMethodBytes  int          `json:"declared_method_bytes"`
	ID                   string       `json:"id"`
	MethodCount          int          `json:"method_count"`
	Methods              []methodFact `json:"methods"`
	TotalReceiverMethods int          `json:"total_receiver_methods"`
}

func exactSourceProof(capture *sourceevidence.Capture, selected FileInput) (sourceProof, error) {
	file, ok := capture.Witness(selected.Path)
	if len(selected.Source) == 0 || !ok || file.Bytes != int64(len(selected.Source)) || file.ContentSHA256 != rawDigest(selected.Source) {
		return sourceProof{}, fmt.Errorf("selected refactor source does not match exact regular capture evidence")
	}
	return sourceProof{Bytes: file.Bytes, ContentSHA256: file.ContentSHA256, EntrySHA256: file.EntrySHA256,
		Path: file.Path, PathSHA256: file.PathSHA256}, nil
}

func newReport(capture sourceevidence.Anchor, source sourceProof, selector Selector, metrics *metricsEvidence,
	plan *planDeclaration, planSource *sourceProof) report {
	value := report{
		APIVersion: assessmentAPI, Authorization: "none", Canonicalization: "forgeos.canonical-json/v1", Capture: capture,
		CharacterizationStatus: "not_observed", CrossFileFanInStatus: "unknown", FreshnessStatus: "unknown", HistoryCouplingStatus: "unknown",
		Metrics: metrics, MetricsStatus: "unknown", MigrationStatus: "not_performed", Plan: plan, PlanSource: planSource,
		PlanStatus: "not_selected", RequiresReview: true, RollbackStatus: "not_observed", RuntimeEffectsStatus: "unknown",
		Scope: "bounded_go_source_and_authored_plan", Selected: selector, SemanticCohesionStatus: "unknown", Source: source,
		SystemImpactStatus: "unknown", TestabilityStatus: "unknown",
	}
	if metrics != nil {
		value.MetricsStatus = "selected_lexical_structure_observed"
	}
	if plan != nil {
		value.PlanStatus = "declared_plan_bound"
		value.ResponsibilityMap = bindResponsibilityMap(metrics, plan)
	} else if planSource != nil {
		value.PlanStatus = "selected_plan_unresolved_against_unknown_metrics"
	}
	return value
}

func bindResponsibilityMap(metrics *metricsEvidence, plan *planDeclaration) []boundResponsibility {
	byName := make(map[string]methodFact, len(metrics.Methods))
	for _, method := range metrics.Methods {
		byName[method.Name] = method
	}
	report := make([]boundResponsibility, 0, len(plan.Responsibilities))
	for _, responsibility := range plan.Responsibilities {
		row := boundResponsibility{ID: responsibility.ID, MethodCount: len(responsibility.Methods), TotalReceiverMethods: len(metrics.Methods),
			Methods: make([]methodFact, 0, len(responsibility.Methods))}
		for _, name := range responsibility.Methods {
			// The owning validation already requires exact partition coverage.
			method := byName[name]
			row.Methods = append(row.Methods, method)
			row.DeclaredMethodBytes += method.Definition.EndByte - method.Definition.StartByte
		}
		report = append(report, row)
	}
	return report
}

func sealReport(value report) ([]byte, error) {
	value.ReportSHA256 = ""
	preimage, err := encodeCanonical(value)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, _ = h.Write([]byte(assessmentDomain))
	_, _ = h.Write(preimage)
	value.ReportSHA256 = hex.EncodeToString(h.Sum(nil))
	return encodeCanonical(value)
}

func encodeCanonical(value any) ([]byte, error) {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	if output.Len() > maxAssessmentWire+1 {
		return nil, fmt.Errorf("refactor assessment encoding exceeds its byte bound")
	}
	return bytes.TrimSuffix(output.Bytes(), []byte{'\n'}), nil
}

func rawDigest(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
