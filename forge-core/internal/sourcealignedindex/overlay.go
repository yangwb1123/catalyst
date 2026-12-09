package sourcealignedindex

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"

	"forgeos/forge-core/internal/projectsnapshot"
)

// OverlayInputs selects independently bounded native observations. Each
// provided input is replayed over the same ADR-0070 capture as the v2 index.
// Omitted inputs are not observed. A selected event query can report unknown
// without any admitted file witness. Alignment covers only the included rows,
// not complete query evidence. Inputs must be stable through each call.
type OverlayInputs struct {
	ReleaseWorkflow []byte
	Event           *EventOverlayInput
}

// BuildObservationOverlay appends source-aligned attachment references to
// an opaque v2 index without changing the index or inferring graph edges.
func BuildObservationOverlay(base *ExtendedProjection, projectProduction []byte, inputs OverlayInputs) ([]byte, error) {
	spine, err := overlaySpine(base, projectProduction)
	if err != nil {
		return nil, err
	}
	attachments, err := collectOverlay(spine, projectProduction, inputs)
	if err != nil {
		return nil, err
	}
	return sealObservationOverlay(newObservationOverlay(spine, base, attachments))
}

// ReplayObservationOverlay cold-rebuilds the v2 base and every selected
// attachment. Expected bytes are never interpreted as trusted input.
func ReplayObservationOverlay(expected []byte, base ExtendedRequest, inputs OverlayInputs) error {
	if len(expected) == 0 || len(expected) > maxWireBytes {
		return fmt.Errorf("expected observation overlay is outside wire bounds")
	}
	index, err := BuildExtended(base)
	if err != nil {
		return err
	}
	actual, err := BuildObservationOverlay(index, base.ProjectProduction, inputs)
	if err != nil {
		return err
	}
	if !bytes.Equal(actual, expected) {
		return fmt.Errorf("observation overlay is not the exact proof-bound reconstruction")
	}
	return nil
}

func overlaySpine(base *ExtendedProjection, production []byte) (projectsnapshot.Envelope, error) {
	if base == nil || len(base.wire) == 0 || base.view.APIVersion != extendedAPI ||
		base.goComposite == nil || base.sqlite == nil || base.event == nil || base.http == nil {
		return projectsnapshot.Envelope{}, fmt.Errorf("observation overlay requires an opaque v2 base index")
	}
	captured, err := projectsnapshot.Decode(production)
	if err != nil {
		return projectsnapshot.Envelope{}, fmt.Errorf("observation overlay project capture: %w", err)
	}
	spine := captured.Envelope()
	view := base.view
	if spine.EnvelopeSHA256 != view.SourceEnvelopeSHA256 || spine.Snapshot.SnapshotSHA256 != view.SourceSnapshotSHA256 ||
		spine.Snapshot.SourceManifestSHA256 != view.SourceManifestSHA256 ||
		spine.Snapshot.ProjectID != view.ProjectID || spine.Snapshot.RunID != view.RunID {
		return projectsnapshot.Envelope{}, fmt.Errorf("observation overlay base does not bind the exact supplied capture")
	}
	return spine, nil
}

func collectOverlay(spine projectsnapshot.Envelope, production []byte, inputs OverlayInputs) ([]overlayAttachment, error) {
	items := make([]overlayAttachment, 0, 2)
	if inputs.ReleaseWorkflow != nil {
		item, err := releaseOverlay(spine, production, inputs.ReleaseWorkflow)
		if err != nil {
			return nil, fmt.Errorf("observation overlay release workflow: %w", err)
		}
		items = append(items, item)
	}
	if inputs.Event != nil {
		item, err := eventOverlay(spine, production, *inputs.Event)
		if err != nil {
			return nil, fmt.Errorf("observation overlay event topology: %w", err)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("observation overlay requires at least one selected extra observation")
	}
	slices.SortFunc(items, func(a, b overlayAttachment) int { return cmp.Compare(a.Profile, b.Profile) })
	return items, nil
}

func overlayWitness(entries []projectsnapshot.Entry, path, profile string, raw []byte) (preimage, error) {
	if !validPathLength(path) || len(raw) == 0 {
		return preimage{}, fmt.Errorf("observation witness requires a bounded path and nonempty preimage")
	}
	result, err := matchEntries(entries, map[string]selectedFile{path: {raw, profile}})
	if err != nil {
		return preimage{}, err
	}
	return result[0], nil
}
