package planningconstraints

import (
	"bytes"
	"encoding/json"
	"fmt"

	"forgeos/forge-core/internal/materiality"
)

const (
	planningAPI   = "forgeos.governance.change-planning-assessment-preview/v1"
	planningAPIV2 = "forgeos.governance.change-planning-assessment-preview/v2"
	assessmentAPI = "forgeos.governance.assessment-input-alignment-preview/v1"
)

type nativeScope struct {
	APIVersion           string `json:"api_version"`
	AssessmentJoinStatus string `json:"assessment_join_status"`
	Authority            string `json:"authority"`
	ChangeID             string `json:"change_id"`
	FreshnessStatus      string `json:"freshness_status"`
	G3Eligible           *bool  `json:"g3_eligible"`
	ProjectID            string `json:"project_id"`
	ReportSHA256         string `json:"report_sha256"`
	RunID                string `json:"run_id"`
	SourceEnvelopeSHA256 string `json:"source_envelope_sha256"`
	SourceManifestSHA256 string `json:"source_manifest_sha256"`
}

type planningProjection struct {
	nativeScope
	Context struct {
		ContentSHA256 string `json:"content_sha256"`
	} `json:"context"`
	Design struct {
		ContentSHA256 string `json:"content_sha256"`
	} `json:"design"`
	Floor                 nativePlanningFloor `json:"floor"`
	IndependentRiskReview string              `json:"independent_risk_review"`
	Risk                  struct {
		HighestKnownSeverity string `json:"highest_known_severity"`
	} `json:"risk"`
}

type nativePlanningFloor struct {
	planningFloor
	Frontend json.RawMessage `json:"frontend"`
}

type assessmentProjection struct {
	nativeScope
	AlignmentStatus   string          `json:"alignment_status"`
	AssessmentReceipt json.RawMessage `json:"assessment_receipt"`
	Context           struct {
		ContextSHA256         string `json:"context_sha256"`
		PackageArtifactSHA256 string `json:"package_artifact_sha256"`
		SourceTreeAlignment   string `json:"source_tree_alignment"`
		SourceTreeSHA256      string `json:"source_tree_sha256"`
	} `json:"context"`
	Design struct {
		DesignSHA256      string             `json:"design_sha256"`
		ManifestRawSHA256 string             `json:"manifest_raw_sha256"`
		Nodes             []designNodeStatus `json:"nodes"`
	} `json:"design"`
	Graph struct {
		Status string `json:"status"`
	} `json:"graph"`
	Participants struct {
		AssessorRef          string `json:"assessor_ref"`
		DeclaredMinimum      string `json:"declared_minimum"`
		PrincipalDesignerRef string `json:"principal_designer_ref"`
	} `json:"participants"`
	SourceSnapshotSHA256 string `json:"source_snapshot_sha256"`
}

type designNodeStatus struct {
	NodeID string `json:"node_id"`
	Status string `json:"status"`
}

type nativeProjections struct {
	planning   planningProjection
	assessment assessmentProjection
	frontend   *frontendEvidence
}

// Only called on wires just derived by the two typed upstream builders.
func decodeNativeProjections(planning, assessment []byte, plannerAPI string, frontendTriggers []string) (nativeProjections, error) {
	var result nativeProjections
	p, a := &result.planning, &result.assessment
	if json.Unmarshal(planning, p) != nil || json.Unmarshal(assessment, a) != nil ||
		!p.nativeScope.valid(plannerAPI) || !a.nativeScope.valid(assessmentAPI) ||
		a.AlignmentStatus != "unknown" || !bytes.Equal(a.AssessmentReceipt, []byte("null")) ||
		a.Context.SourceTreeAlignment != "unknown" {
		return nativeProjections{}, fmt.Errorf("constraint prerequisites changed their advisory boundaries")
	}
	if !sameScope(p.nativeScope, a.nativeScope) || p.Context.ContentSHA256 != a.Context.PackageArtifactSHA256 ||
		p.Design.ContentSHA256 != a.Design.ManifestRawSHA256 || !a.hasExactArtifactIdentities() {
		return nativeProjections{}, fmt.Errorf("constraint prerequisite projections disagree on captured input identity")
	}
	if !validParticipantFloor(a.Participants.DeclaredMinimum, p.Floor.MinimumMateriality) {
		return nativeProjections{}, fmt.Errorf("assessment participant declaration requires a higher floor than the bound planning policy")
	}
	frontend, err := decodeFrontendEvidence(plannerAPI, p.Floor.Frontend, frontendTriggers, p.Floor.MinimumMateriality)
	if err != nil {
		return nativeProjections{}, err
	}
	result.frontend = frontend
	return result, nil
}

func (a assessmentProjection) hasExactArtifactIdentities() bool {
	for _, digest := range []string{a.Context.ContextSHA256, a.Context.PackageArtifactSHA256,
		a.Context.SourceTreeSHA256, a.Design.DesignSHA256, a.Design.ManifestRawSHA256, a.SourceSnapshotSHA256} {
		if !validDigest(digest) {
			return false
		}
	}
	switch a.Graph.Status {
	case "not_observed", "index_not_bound_to_capture", "source_bound_partial_only":
		return true
	default:
		return false
	}
}

func (s nativeScope) valid(api string) bool {
	return s.APIVersion == api && s.FreshnessStatus == "unknown" && s.G3Eligible != nil && !*s.G3Eligible &&
		s.AssessmentJoinStatus == "not_performed" && s.Authority == "none" &&
		s.ChangeID != "" && s.ProjectID != "" && s.RunID != "" &&
		validDigest(s.SourceEnvelopeSHA256) && validDigest(s.SourceManifestSHA256) && validDigest(s.ReportSHA256)
}

func sameScope(left, right nativeScope) bool {
	return left.ProjectID == right.ProjectID && left.RunID == right.RunID && left.ChangeID == right.ChangeID &&
		left.SourceEnvelopeSHA256 == right.SourceEnvelopeSHA256 && left.SourceManifestSHA256 == right.SourceManifestSHA256
}

func validParticipantFloor(declared, projected string) bool {
	if declared == materiality.Unbound {
		return true
	}
	// Both known floors belong to the closed L0-L4 ordering.
	return materiality.Valid(declared) && materiality.Valid(projected) && projected != materiality.Unbound && declared <= projected
}
