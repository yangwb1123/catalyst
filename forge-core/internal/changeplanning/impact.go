package changeplanning

import (
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/sourcealignedindex"
)

// PrescanInput optionally asks for an exact binding against an opaque source
// index. There is no way to assert that a supplied impact report is complete.
type PrescanInput struct {
	Index         *sourcealignedindex.ExtendedProjection
	Selector      sourcealignedindex.ContractOperation
	BindingPath   string
	BindingSource []byte
}

type impactInvestigation struct {
	ReasonCode string `json:"reason_code"`
	Status     string `json:"status"`
	Surface    string `json:"surface"`
}

type impactContext struct {
	EvidenceStatus    string                `json:"evidence_status"`
	Investigations    []impactInvestigation `json:"investigations"`
	ObservedPaths     int                   `json:"observed_paths"`
	PrescanWireSHA256 string                `json:"prescan_wire_sha256"`
	Status            string                `json:"status"`
}

type prescanSummary struct {
	IndexSourceEnvelopeSHA256 string            `json:"index_source_envelope_sha256"`
	Paths                     []json.RawMessage `json:"paths"`
	SourceEnvelopeSHA256      string            `json:"source_envelope_sha256"`
	TraceStatus               string            `json:"trace_status"`
}

func projectImpact(selected *PrescanInput, production []byte, envelopeSHA string) (impactContext, error) {
	result := impactContext{
		EvidenceStatus: "not_observed", Status: "unknown", Investigations: unresolvedImpactSurfaces(),
	}
	if selected == nil {
		return result, nil
	}
	wire, err := sourcealignedindex.TraceContractImpact(selected.Index, sourcealignedindex.ContractImpactRequest{
		ProjectProduction: production, Selector: selected.Selector,
		BindingPath: selected.BindingPath, BindingSource: selected.BindingSource,
	})
	if err != nil {
		return impactContext{}, fmt.Errorf("planning lexical prescan: %w", err)
	}
	var summary prescanSummary
	if err := json.Unmarshal(wire, &summary); err != nil || summary.SourceEnvelopeSHA256 != envelopeSHA {
		return impactContext{}, fmt.Errorf("planning prescan capture binding is inconsistent")
	}
	result.PrescanWireSHA256 = rawDigest(wire)
	switch {
	case summary.IndexSourceEnvelopeSHA256 != envelopeSHA:
		result.EvidenceStatus = "index_not_bound_to_capture"
	case summary.TraceStatus == "lexical_paths_observed":
		result.EvidenceStatus, result.ObservedPaths = "source_bound_lexical_only", len(summary.Paths)
	default:
		result.EvidenceStatus = "lexical_scope_unresolved"
	}
	return result, nil
}

func unresolvedImpactSurfaces() []impactInvestigation {
	return []impactInvestigation{
		{"consumer_and_version_compatibility_not_established", "unknown", "compatibility"},
		{"schema_transition_and_backfill_not_established", "unknown", "migration"},
		{"environment_and_observability_not_established", "unknown", "operation"},
		{"rollback_restore_and_rehearsal_not_established", "unknown", "reversibility"},
		{"authorization_privacy_and_audit_not_established", "unknown", "security_privacy"},
		{"selected_build_test_and_criterion_not_established", "unknown", "test"},
	}
}
