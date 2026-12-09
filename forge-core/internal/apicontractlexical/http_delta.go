package apicontractlexical

import (
	"bytes"
	"fmt"
)

// HTTPCompatibilityRequest names the baseline and candidate, not verified
// ancestry or chronology. Both requests must select the same explicit OpenAPI
// profile, repository path, and project. Inputs must remain stable.
type HTTPCompatibilityRequest struct {
	Baseline  Request
	Candidate Request
}

// CompareHTTPCompatibility proves directed compatibility facts only about
// the selected OpenAPI declarations. Unsupported or unseen documents are
// unknown, not empty inventories. It does not evaluate deployed API behavior.
func CompareHTTPCompatibility(request HTTPCompatibilityRequest) ([]byte, error) {
	if request.Baseline.Path != request.Candidate.Path {
		return nil, fmt.Errorf("OpenAPI comparison requires one common explicit source path")
	}
	before, err := projectHTTPDeltaSide(request.Baseline)
	if err != nil {
		return nil, fmt.Errorf("OpenAPI comparison baseline: %w", err)
	}
	after, err := projectHTTPDeltaSide(request.Candidate)
	if err != nil {
		return nil, fmt.Errorf("OpenAPI comparison candidate: %w", err)
	}
	if before.Evidence.ProjectID != after.Evidence.ProjectID {
		return nil, fmt.Errorf("OpenAPI comparison requires captures of the same declared project")
	}
	report := newHTTPCompatibilityReport(request.Baseline.Path, before.Evidence, after.Evidence)
	if before.Model == nil || after.Model == nil {
		report.Unknown = append(report.Unknown, missingHTTPDeltaReasons(before, after)...)
	} else if err := compareHTTPDeclarations(&report, before, after); err != nil {
		return nil, err
	}
	return sealHTTPCompatibility(report)
}

// ReplayHTTPCompatibility independently reconstructs both observations and
// the comparison. Encoded verdicts never contribute any evidence.
func ReplayHTTPCompatibility(expected []byte, request HTTPCompatibilityRequest) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("OpenAPI comparison expected report outside bounds")
	}
	actual, err := CompareHTTPCompatibility(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("OpenAPI comparison is not the exact proof-bound reconstruction")
	}
	return nil
}

func missingHTTPDeltaReasons(before, after deltaDocument) []string {
	reasons := make([]string, 0, 2)
	if before.Model == nil {
		reasons = append(reasons, "baseline_contract_"+before.Evidence.Status)
	}
	if after.Model == nil {
		reasons = append(reasons, "candidate_contract_"+after.Evidence.Status)
	}
	return reasons
}

func compareHTTPDeclarations(report *httpCompatibilityReport, before, after deltaDocument) error {
	var err error
	report.Operations, err = compareHTTPOperations(before.Model.Operations, after.Model.Operations)
	if err != nil {
		return err
	}
	report.ComponentChanges, err = compareHTTPComponents(before.Model.Schemas, before.Raw, after.Model.Schemas, after.Raw)
	if err != nil {
		return err
	}
	identityChanged := before.Model.Title != after.Model.Title || before.Model.Version != after.Model.Version
	if identityChanged {
		report.Unknown = append(report.Unknown, "api_identity_metadata_changed")
	}
	componentsChanged := len(report.ComponentChanges) > 0
	if componentsChanged {
		report.Unknown = append(report.Unknown, "opaque_component_map_changed")
	}
	report.Compatibility = declaredCompatibility(report.Operations, identityChanged || componentsChanged)
	for _, operation := range report.Operations {
		if operation.Status == "unknown" {
			report.Unknown = append(report.Unknown, "retained_operation_compatibility_unresolved")
			break
		}
	}
	return nil
}

func declaredCompatibility(rows []httpOperationDelta, uncertain bool) string {
	var additions bool
	for _, row := range rows {
		switch row.Status {
		case "breaking":
			return "breaking"
		case "unknown":
			uncertain = true
		case "added":
			additions = true
		}
	}
	switch {
	case uncertain:
		return "unknown"
	case additions:
		return "additive"
	default:
		return "compatible"
	}
}
