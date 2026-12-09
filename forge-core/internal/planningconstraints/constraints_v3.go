package planningconstraints

import (
	"fmt"

	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const (
	wireAPIV3    = "forgeos.governance.planning-control-constraints-preview/v3"
	wireDomainV3 = "forgeos.governance.planning-control-constraints-preview.v3\x00"
)

// EventConsumerInput selects explicit event declarations and a publish
// association. The HTTP selector, route binding, source index and capture
// come exclusively from the enclosing planning request.
type EventConsumerInput struct {
	AssociationPath   string
	AssociationSource []byte
	Event             sourcealignedindex.EventBridgeInput
}

// RequestV3 adds an optional event evidence selection to the existing
// planning constraints. A nil Event is not a non-applicability verdict.
type RequestV3 struct {
	RequestV2
	Event *EventConsumerInput
}

// BuildV3 extends advisory proof obligations on the same capture and change
// without changing the known floor, topology, or execution authority.
func BuildV3(request RequestV3) ([]byte, error) {
	if err := checkSharedPreimages(Request{Planning: request.Planning.Request, Assessment: request.Assessment}); err != nil {
		return nil, err
	}
	planningRaw, err := changeplanning.BuildV2(request.Planning)
	if err != nil {
		return nil, fmt.Errorf("constraint planning input: %w", err)
	}
	report, err := projectConstraints(planningRaw, request.Assessment, planningAPIV2, request.Planning.FrontendTriggers)
	if err != nil {
		return nil, err
	}
	event, err := projectEventConsumerProof(request, planningRaw, report)
	if err != nil {
		return nil, err
	}
	report.APIVersion = wireAPIV3
	report.Obligations.EventConsumerProof = &event
	return sealConstraintsInDomain(report, wireDomainV3)
}

// ReplayV3 compares a fresh reconstruction; expected bytes cannot supply
// consumer targets or change constraints.
func ReplayV3(expected []byte, request RequestV3) error {
	return replayConstraints(expected, func() ([]byte, error) { return BuildV3(request) })
}
