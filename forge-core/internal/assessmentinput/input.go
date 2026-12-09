// Package assessmentinput replays narrowly scoped input evidence for a future
// assessment join. It does not produce final assessments, execute G3, or
// resolve who authored or approved an artifact.
package assessmentinput

import (
	"bytes"
	"fmt"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

// Request provides exact caller-supplied artifacts. The source capture is
// bounded rather than current or atomic; all slices must remain stable.
type Request struct {
	ProjectProduction []byte
	ChangeID          string
	ContextRequest    []byte
	ContextPackage    []byte
	DesignManifest    []byte
	DesignNodes       []DesignNodeInput
	DesignSources     []DesignSource
	Graph             *sourcealignedindex.ExtendedProjection
	Participants      ParticipantInput
}

// Build validates the declared context and frozen design independently,
// then compares an optional partial graph's complete capture identity.
// Even a report with all these observed inputs is not an AssessmentReceipt.
func Build(request Request) ([]byte, error) {
	if !validLabel(request.ChangeID) {
		return nil, fmt.Errorf("assessment input requires a bounded change identifier")
	}
	capture, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		return nil, fmt.Errorf("assessment input source capture: %w", err)
	}
	spine := capture.Envelope()
	report := newInputWire(spine, request.ChangeID)
	report.Context, err = projectContext(request.ContextRequest, request.ContextPackage, spine, request.ChangeID)
	if err != nil {
		return nil, fmt.Errorf("assessment context: %w", err)
	}
	report.Design, err = projectDesign(request.DesignManifest, request.DesignNodes, request.DesignSources, spine)
	if err != nil {
		return nil, fmt.Errorf("assessment design: %w", err)
	}
	report.Graph, err = projectGraph(request.Graph, spine)
	if err != nil {
		return nil, fmt.Errorf("assessment graph: %w", err)
	}
	report.Participants, err = projectParticipants(request.Participants)
	if err != nil {
		return nil, fmt.Errorf("assessment participant declarations: %w", err)
	}
	return sealInputWire(report)
}

// Replay independently rebuilds the report from its declared inputs. The
// compared bytes cannot inject an assessment, a receipt, or a gate verdict.
func Replay(expected []byte, request Request) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected assessment input report outside wire bounds")
	}
	actual, err := Build(request)
	if err != nil {
		return err
	}
	if !bytes.Equal(expected, actual) {
		return fmt.Errorf("assessment input report does not match exact reconstruction")
	}
	return nil
}
