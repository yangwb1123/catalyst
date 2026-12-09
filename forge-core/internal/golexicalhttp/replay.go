package golexicalhttp

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const (
	maxSnapshotWireBytes  = 64 << 20
	maxCompositeWireBytes = 96 << 20
)

// SnapshotJSON returns the deterministic stage encoding. It has no standalone
// provenance authority; Replay verifies it against the original exact inputs.
func (projection *Projection) SnapshotJSON() ([]byte, error) {
	if projection == nil || projection.snapshot.APIVersion != snapshotAPI {
		return nil, fmt.Errorf("bound projection required")
	}
	encoded, err := json.Marshal(projection.snapshot)
	if err != nil || len(encoded) > maxSnapshotWireBytes {
		return nil, fmt.Errorf("snapshot representation exceeds lexical wire bounds")
	}
	return encoded, nil
}

// Replay reconstructs the projection from exact source evidence and requires
// byte-for-byte output equality. It does not interpret a supplied snapshot or
// allow it to steer reconstruction.
func Replay(expectedJSON, productionJSON []byte, files []SourceFile, projectID string) (*Projection, error) {
	if len(expectedJSON) == 0 || len(expectedJSON) > maxSnapshotWireBytes {
		return nil, fmt.Errorf("expected snapshot is outside replay bounds")
	}
	source, err := Bind(productionJSON, files)
	if err != nil {
		return nil, err
	}
	projection, err := Extract(source, projectID)
	if err != nil {
		return nil, err
	}
	actualJSON, err := projection.SnapshotJSON()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(expectedJSON, actualJSON) {
		return nil, fmt.Errorf("supplied snapshot is not the byte-exact source reassembly")
	}
	return projection, nil
}

// JSON returns the deterministic composed representation; its embedded old
// envelope remains exact Base64URL of unchanged ADR-0066 wire bytes.
func (projection *CompositeProjection) JSON() ([]byte, error) {
	if projection == nil || projection.view.APIVersion != compositeAPI {
		return nil, fmt.Errorf("composed projection required")
	}
	return encodeComposite(projection.view)
}

func (trace CompositeTrace) JSON() ([]byte, error) {
	return encodeComposite(trace)
}

func encodeComposite(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, fmt.Errorf("encode composed wire: %w", err)
	}
	raw := buffer.Bytes()
	if len(raw) < 2 || len(raw)-1 > maxCompositeWireBytes || raw[len(raw)-1] != '\n' {
		return nil, fmt.Errorf("composed view exceeds wire bounds")
	}
	return raw[:len(raw)-1], nil
}

// ReplayComposite reconstructs both the ADR-0066 base and overlay from the same
// exact evidence. No field from the expected output can steer either build.
func ReplayComposite(expectedJSON, productionJSON []byte, files []SourceFile, projectID string) (*CompositeProjection, error) {
	if len(expectedJSON) == 0 || len(expectedJSON) > maxCompositeWireBytes {
		return nil, fmt.Errorf("expected composed view is outside replay bounds")
	}
	source, err := Bind(productionJSON, files)
	if err != nil {
		return nil, err
	}
	projection, err := Extract(source, projectID)
	if err != nil {
		return nil, err
	}
	composed, err := Compose(projection)
	if err != nil {
		return nil, err
	}
	actualJSON, err := composed.JSON()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(expectedJSON, actualJSON) {
		return nil, fmt.Errorf("supplied composed view is not the byte-exact source reassembly")
	}
	return composed, nil
}
