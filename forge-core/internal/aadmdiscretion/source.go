package aadmdiscretion

import (
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"forgeos/forge-core/internal/changeplanning"
)

type planningSource struct {
	APIVersion            string                   `json:"api_version"`
	AssessmentJoinStatus  string                   `json:"assessment_join_status"`
	Authority             string                   `json:"authority"`
	ChangeID              string                   `json:"change_id"`
	Context               changeplanning.Witness   `json:"context"`
	Design                changeplanning.Witness   `json:"design"`
	Evidence              []changeplanning.Witness `json:"evidence"`
	Floor                 planningFloor            `json:"floor"`
	FreshnessStatus       string                   `json:"freshness_status"`
	G3Eligible            bool                     `json:"g3_eligible"`
	IndependentRiskReview string                   `json:"independent_risk_review"`
	ProjectID             string                   `json:"project_id"`
	ReportSHA256          string                   `json:"report_sha256"`
	Risk                  planningRisk             `json:"risk"`
	RunID                 string                   `json:"run_id"`
	SourceEnvelopeSHA256  string                   `json:"source_envelope_sha256"`
	SourceManifestSHA256  string                   `json:"source_manifest_sha256"`
}

type planningFloor struct {
	BackendTriggerFloors []struct {
		Trigger string `json:"trigger"`
	} `json:"backend_trigger_floors"`
	Frontend *struct {
		Status        string `json:"status"`
		TriggerFloors []struct {
			Trigger string `json:"trigger"`
		} `json:"trigger_floors"`
	} `json:"frontend"`
	MinimumMateriality string `json:"minimum_materiality"`
	MinimumWorkflow    *struct {
		HumanGateRequired bool `json:"human_gate_required"`
	} `json:"minimum_workflow"`
}

type planningRisk struct {
	HighestKnownSeverity string `json:"highest_known_severity"`
	InherentSeverity     string `json:"inherent_severity"`
	Status               string `json:"status"`
}

// Decode only output from the native builder called immediately above. Do not
// add a consumer of detached OPA/plan bytes with the same field names.
func decodePlanningSource(raw []byte) (planningSource, error) {
	var view planningSource
	if err := json.Unmarshal(raw, &view); err != nil ||
		view.APIVersion != "forgeos.governance.change-planning-assessment-preview/v2" ||
		view.Authority != "none" || view.AssessmentJoinStatus != "not_performed" ||
		view.FreshnessStatus != "unknown" || view.G3Eligible || view.Floor.Frontend == nil {
		return planningSource{}, fmt.Errorf("rule field planning prerequisite changed its advisory wire boundary")
	}
	return view, nil
}

func exactDocument(view planningSource, inputs []changeplanning.SourceInput, selected string, limit int) ([]byte, changeplanning.Witness, error) {
	proof := changeplanning.Witness{}
	for _, witness := range view.Evidence {
		if witness.Path == selected {
			proof = witness
			break
		}
	}
	for _, input := range inputs {
		if input.Path == selected && len(input.Content) > 0 && len(input.Content) <= limit &&
			proof.Bytes == int64(len(input.Content)) && proof.ContentSHA256 == rawSHA(input.Content) {
			return input.Content, proof, nil
		}
	}
	return nil, changeplanning.Witness{}, fmt.Errorf("rule field declaration is not an exact bounded same-capture file")
}

func documentPath(value string) bool {
	return len(value) > 5 && len(value) <= 512 && utf8.ValidString(value) && !path.IsAbs(value) &&
		path.Clean(value) == value && !strings.HasPrefix(value, "../") &&
		!strings.ContainsAny(value, "\\\x00") && strings.HasSuffix(value, ".json")
}
