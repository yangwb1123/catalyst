// Package planningconstraints combines exact planning and assessment-input
// evidence to project conservative workflow obligations and control order.
// The result is not a routing decision, approval, or runnable execution DAG.
package planningconstraints

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

// Request joins two pure input requests. Both must bind the same exact
// capture and change, plus the same captured context and design preimages.
// Inputs must remain unchanged for the duration of Build or Replay.
type Request struct {
	Planning   changeplanning.Request
	Assessment assessmentinput.Request
}

// Build independently reconstructs the two upstream projections before
// deriving known lower bounds and an inert minimum lifecycle topology.
func Build(request Request) ([]byte, error) {
	if err := checkSharedPreimages(request); err != nil {
		return nil, err
	}
	planningRaw, err := changeplanning.Build(request.Planning)
	if err != nil {
		return nil, fmt.Errorf("constraint planning input: %w", err)
	}
	report, err := projectConstraints(planningRaw, request.Assessment, planningAPI, nil)
	if err != nil {
		return nil, err
	}
	return sealConstraints(report)
}

func projectConstraints(planningRaw []byte, assessment assessmentinput.Request, plannerAPI string, frontendTriggers []string) (constraintWire, error) {
	assessmentRaw, err := assessmentinput.Build(assessment)
	if err != nil {
		return constraintWire{}, fmt.Errorf("constraint assessment input: %w", err)
	}
	evidence, err := decodeNativeProjections(planningRaw, assessmentRaw, plannerAPI, frontendTriggers)
	if err != nil {
		return constraintWire{}, err
	}
	report := newConstraintWire(evidence, planningRaw, assessmentRaw)
	report.Obligations, err = projectObligations(evidence.planning.Floor.planningFloor, evidence.planning.Risk.HighestKnownSeverity,
		evidence.planning.IndependentRiskReview, evidence.assessment.Participants.AssessorRef,
		evidence.assessment.Participants.PrincipalDesignerRef)
	if err != nil {
		return constraintWire{}, err
	}
	report.Topology, err = projectTopology(evidence.assessment.Design.Nodes)
	if err != nil {
		return constraintWire{}, err
	}
	return report, nil
}

// Replay never accepts a report as a source of workflow requirements.
func Replay(expected []byte, request Request) error {
	return replayConstraints(expected, func() ([]byte, error) { return Build(request) })
}

func replayConstraints(expected []byte, build func() ([]byte, error)) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected planning constraints outside wire bounds")
	}
	actual, err := build()
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("planning constraints are not the exact proof-bound reconstruction")
	}
	return nil
}

func checkSharedPreimages(request Request) error {
	planning, assessment := request.Planning, request.Assessment
	if len(planning.ProjectProduction) == 0 || !bytes.Equal(planning.ProjectProduction, assessment.ProjectProduction) ||
		planning.ChangeID == "" || planning.ChangeID != assessment.ChangeID {
		return fmt.Errorf("planning and assessment must select the exact same capture and change")
	}
	if len(planning.Evidence) > 128 {
		return fmt.Errorf("planning source selection exceeds its preview bounds")
	}
	if !exactPlanningFile(planning.Evidence, planning.ContextPath, assessment.ContextPackage) ||
		!exactPlanningFile(planning.Evidence, planning.DesignPath, assessment.DesignManifest) {
		return fmt.Errorf("planning context and design must witness the exact assessed package and manifest bytes")
	}
	return nil
}

func exactPlanningFile(sources []changeplanning.SourceInput, path string, expected []byte) bool {
	if path == "" || len(expected) == 0 {
		return false
	}
	for _, source := range sources {
		if source.Path == path {
			return bytes.Equal(source.Content, expected)
		}
	}
	return false
}
