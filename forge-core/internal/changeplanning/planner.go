package changeplanning

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/materiality"
	"forgeos/forge-core/internal/projectsnapshot"
)

// Request binds one change's declared context and design to a common source
// capture. Inputs must not be mutated during build or replay.
type Request struct {
	ProjectProduction []byte
	ContextPath       string
	DesignPath        string
	ChangeID          string
	Evidence          []SourceInput
	Cost              CostRequest
	Risk              RiskRequest
	Floor             FloorRequest
	Impact            *PrescanInput
}

// Build independently evaluates cost, risk and the known routing floor.
// Missing or partial impact never grants a G3 receipt or materiality verdict.
func Build(request Request) ([]byte, error) {
	report, _, err := preparePlanning(request)
	if err != nil {
		return nil, err
	}
	return sealPlanning(report)
}

func preparePlanning(request Request) (planningWire, map[string]capturedSource, error) {
	if !validLabel(request.ChangeID) || request.ContextPath == request.DesignPath {
		return planningWire{}, nil, fmt.Errorf("planning requires one bounded change ID and distinct context/design sources")
	}
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return planningWire{}, nil, fmt.Errorf("planning source capture: %w", err)
	}
	spine := capture.Envelope()
	sources, ordered, err := bindSources(spine.Snapshot.SourceManifest.Entries, request.Evidence)
	if err != nil {
		return planningWire{}, nil, err
	}
	report, err := newPlanningReport(spine, request, sources, ordered)
	if err != nil {
		return planningWire{}, nil, err
	}
	if err := evaluatePlanningInputs(&report, request, sources, ordered); err != nil {
		return planningWire{}, nil, err
	}
	report.Impact, err = projectImpact(request.Impact, request.ProjectProduction, spine.EnvelopeSHA256)
	if err != nil {
		return planningWire{}, nil, err
	}
	return report, sources, nil
}

// Replay rebuilds from the supplied witnesses and never considers expected an
// input artifact. A stale optional index cannot witness its unused bindings.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected planning report outside wire bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("planning report does not match independently rebuilt declared inputs")
	}
	return nil
}

func evaluatePlanningInputs(report *planningWire, request Request, sources map[string]capturedSource, ordered []Witness) error {
	proofs := make(map[string]Witness, len(ordered))
	for _, proof := range ordered {
		proofs[proof.Path] = proof
	}
	var err error
	report.Cost, err = projectCost(request.Cost, proofs)
	if err != nil {
		return fmt.Errorf("declared cost: %w", err)
	}
	report.Risk, err = projectRisk(request.Risk, proofs)
	if err != nil {
		return fmt.Errorf("declared risk: %w", err)
	}
	report.Floor, err = projectFloor(request.Floor, sources)
	if err != nil {
		return fmt.Errorf("known routing floor: %w", err)
	}
	report.IndependentRiskReview = "undetermined"
	if materiality.RequiresStrictReview(report.Floor.MinimumMateriality) ||
		report.Risk.HighestKnownSeverity == "high" || report.Risk.HighestKnownSeverity == "critical" {
		report.IndependentRiskReview = "required_by_known_input"
	}
	return nil
}
