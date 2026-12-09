package planningownergraphsnapshot

import "fmt"

// Build projects only the two exact caller-supplied upstream productions. It
// performs no ambient repository, filesystem, clock, process, or network read.
func Build(ownershipProjection, projectSnapshotProduction []byte) (*Production, error) {
	inputs, err := decodeInputs(ownershipProjection, projectSnapshotProduction)
	if err != nil {
		return nil, err
	}
	request, requestJSON, err := buildRequest(inputs)
	if err != nil {
		return nil, err
	}
	return projectRequest(inputs, request, requestJSON)
}

// Project validates and projects a pre-built request without profile fallback.
func Project(request Request) (*Production, error) {
	inputs, requestJSON, err := decodeRequestInputs(request)
	if err != nil {
		return nil, err
	}
	return projectRequest(inputs, request, requestJSON)
}

func projectRequest(
	inputs joinedInputs, request Request, requestJSON []byte,
) (*Production, error) {
	worker, err := newProjector(inputs)
	if err != nil {
		return nil, err
	}
	snapshot, snapshotJSON, err := worker.buildSnapshot(request.RequestSHA256)
	if err != nil {
		return nil, err
	}
	return sealEnvelope(request, snapshot, requestJSON, snapshotJSON)
}

func newProjector(inputs joinedInputs) (*projector, error) {
	sources, projectSource, err := buildSources(inputs)
	if err != nil {
		return nil, err
	}
	extractor, err := buildExtractor(sources)
	if err != nil {
		return nil, err
	}
	value := &projector{
		capabilityNodeIDs: map[string]string{}, extractor: extractor,
		identityDigests: map[string]string{}, inputs: inputs, nodesByID: map[string]Node{},
		ownerNodeIDs: map[string]string{}, projectSource: projectSource,
		sourceIDs: []string{sources[0].SourceID, sources[1].SourceID}, sources: sources,
	}
	for _, source := range sources {
		if err := value.claimIdentity("source", source.SourceIdentitySHA256, source.SourceID); err != nil {
			return nil, err
		}
	}
	if err := value.claimIdentity(
		"extractor", extractor.ExtractorIdentitySHA256, extractor.ExtractorID,
	); err != nil {
		return nil, err
	}
	if projectSource.SourceType != projectSourceType {
		return nil, fmt.Errorf("project source discriminator drifted")
	}
	return value, nil
}
