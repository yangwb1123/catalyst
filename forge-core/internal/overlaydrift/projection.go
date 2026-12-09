// Package overlaydrift compares selected release and event source witnesses
// from a rebuilt observation overlay against another supplied capture. It
// does not infer deletion, currentness, or impact.
package overlaydrift

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/sourcealignedindex"
	"forgeos/forge-core/internal/sourceevidence"
)

// Request carries original baseline inputs and a second exact ADR-0070
// capture. No supplied report is authority or a reuse seed. Input slices
// must not be mutated during build or replay.
type Request struct {
	Baseline             sourcealignedindex.ExtendedRequest
	Overlay              sourcealignedindex.OverlayInputs
	ComparisonProduction []byte
}

// Build reconstructs the baseline index and overlay, and compares only their
// selected witnesses to exact regular paths in the requested capture.
func Build(request Request) ([]byte, error) {
	comparison, err := sourceevidence.Decode(request.ComparisonProduction)
	if err != nil {
		return nil, fmt.Errorf("overlay drift comparison capture: %w", err)
	}
	anchor := comparison.Anchor()
	baseline, err := rebuildBaseline(request)
	if err != nil {
		return nil, err
	}
	if baseline.Anchor.ProjectID != anchor.ProjectID {
		return nil, fmt.Errorf("overlay drift requires the same declared project")
	}
	return seal(report{
		APIVersion: wireAPI, Authority: "none", Baseline: baseline.Anchor,
		BaselineBaseIndex: baseline.Base, BaselineOverlay: baseline.Overlay,
		Canonicalization: "forgeos.canonical-json/v1", Comparison: anchor,
		FreshnessStatus: "unknown", ImpactStatus: "unknown", InvestigationRequired: true,
		MissingWitnessProfiles: missingProfiles(baseline.Witnesses),
		Rows:                   compareWitnesses(baseline.Witnesses, comparison),
		SystemKnowledgeStatus:  "unknown",
	})
}

// Replay rebuilds all evidence from original inputs and compares the entire
// canonical report. Expected bytes do not select witnesses or statuses.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected overlay drift report is outside byte bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("overlay drift is not the exact input reconstruction")
	}
	return nil
}
