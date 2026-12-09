package changeplanning

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/materiality"
)

const (
	wireAPIV2    = "forgeos.governance.change-planning-assessment-preview/v2"
	wireDomainV2 = "forgeos.governance.change-planning-assessment-preview.v2\x00"
)

// RequestV2 adds explicitly declared frontend triggers to the v1 inputs.
// Selected frontend policy bytes must be present as same-capture evidence.
// This does not classify the change or evaluate a frontend design package.
type RequestV2 struct {
	Request
	FrontendTriggers []string
}

// BuildV2 evaluates known routing floors using independently captured active
// workflow, backend and optional frontend policy. An empty frontend trigger
// list is not an applicability or impact verdict.
func BuildV2(request RequestV2) ([]byte, error) {
	report, sources, err := preparePlanning(request.Request)
	if err != nil {
		return nil, err
	}
	frontend, floor, err := projectFrontendFloor(request.FrontendTriggers, sources)
	if err != nil {
		return nil, fmt.Errorf("known frontend floor: %w", err)
	}
	report.APIVersion = wireAPIV2
	report.Floor.Frontend = &frontend
	report.Floor.MinimumMateriality = max(report.Floor.MinimumMateriality, floor)
	report.Floor.MinimumWorkflow = knownRoutingProfile(report.Floor.MinimumMateriality)
	if materiality.RequiresStrictReview(report.Floor.MinimumMateriality) {
		report.IndependentRiskReview = "required_by_known_input"
	}
	return sealPlanningVersion(report, wireDomainV2)
}

// ReplayV2 compares only the exact v2 reconstruction. A v1 result or a
// report re-sealed without the original policy witness cannot supply facts.
func ReplayV2(expected []byte, request RequestV2) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected v2 planning report outside wire bounds")
	}
	actual, err := BuildV2(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("v2 planning report does not match the exact frontend-aware reconstruction")
	}
	return nil
}
