package planningownergraphsnapshot

import (
	"fmt"
	"sort"
)

func buildSources(inputs joinedInputs) ([]Source, Source, error) {
	ownership, err := buildOwnershipSource(inputs.ownership.document)
	if err != nil {
		return nil, Source{}, err
	}
	project, err := buildProjectSource(inputs.project)
	if err != nil {
		return nil, Source{}, err
	}
	values := []Source{ownership, project}
	sort.Slice(values, func(left, right int) bool {
		return values[left].SourceID < values[right].SourceID
	})
	if values[0].SourceID == values[1].SourceID {
		return nil, Source{}, fmt.Errorf("source identities collide")
	}
	return values, project, nil
}

func buildOwnershipSource(document ownershipDocument) (Source, error) {
	identity := ownershipSourceIdentity{
		OwnershipProjectionAPIVersion:    document.APIVersion,
		OwnershipProjectionMode:          document.ProjectionMode,
		OwnershipProjectionRequestSHA256: document.RequestSHA256,
		OwnershipProjectionSHA256:        document.ProjectionSHA256,
		OwnershipProjectionStatus:        document.Status, SourceType: ownershipSourceType,
	}
	identitySHA, err := digestValue(sourceIdentityDomain, identity)
	if err != nil {
		return Source{}, err
	}
	value := Source{
		OwnershipProjectionAPIVersion:    identity.OwnershipProjectionAPIVersion,
		OwnershipProjectionMode:          identity.OwnershipProjectionMode,
		OwnershipProjectionRequestSHA256: identity.OwnershipProjectionRequestSHA256,
		OwnershipProjectionSHA256:        identity.OwnershipProjectionSHA256,
		OwnershipProjectionStatus:        identity.OwnershipProjectionStatus,
		SourceID:                         "graph-source-" + identitySHA, SourceIdentitySHA256: identitySHA,
		SourceType: ownershipSourceType,
	}
	value.SourceSHA256, err = digestValue(sourceDomain, value)
	return value, err
}

func buildProjectSource(input projectInput) (Source, error) {
	envelope, snapshot := input.envelope, input.envelope.Snapshot
	identity := projectSourceIdentity{
		Atomic: snapshot.Atomic, Currentness: snapshot.Currentness, Freshness: snapshot.Freshness,
		ProductionAPIVersion:     envelope.APIVersion,
		ProductionEnvelopeSHA256: envelope.EnvelopeSHA256, ProfileID: snapshot.ProfileID,
		ProjectID: snapshot.ProjectID, ProjectSnapshotAPIVersion: snapshot.APIVersion,
		ProjectSnapshotID: snapshot.SnapshotID, ProjectSnapshotSHA256: snapshot.SnapshotSHA256,
		RunID: snapshot.RunID, SourceManifestSHA256: snapshot.SourceManifestSHA256,
		SourceRevision: snapshot.SourceManifest.SourceRevision, SourceType: projectSourceType,
		SystemCompleteness: snapshot.SystemCompleteness,
	}
	identitySHA, err := digestValue(sourceIdentityDomain, identity)
	if err != nil {
		return Source{}, err
	}
	atomic := identity.Atomic
	value := Source{
		Atomic: &atomic, Currentness: identity.Currentness, Freshness: identity.Freshness,
		ProductionAPIVersion:     identity.ProductionAPIVersion,
		ProductionEnvelopeSHA256: identity.ProductionEnvelopeSHA256,
		ProfileID:                identity.ProfileID, ProjectID: identity.ProjectID,
		ProjectSnapshotAPIVersion: identity.ProjectSnapshotAPIVersion,
		ProjectSnapshotID:         identity.ProjectSnapshotID,
		ProjectSnapshotSHA256:     identity.ProjectSnapshotSHA256, RunID: identity.RunID,
		SourceID: "graph-source-" + identitySHA, SourceIdentitySHA256: identitySHA,
		SourceManifestSHA256: identity.SourceManifestSHA256,
		SourceRevision:       identity.SourceRevision, SourceType: projectSourceType,
		SystemCompleteness: identity.SystemCompleteness,
	}
	value.SourceSHA256, err = digestValue(sourceDomain, value)
	return value, err
}

func buildExtractor(sources []Source) (Extractor, error) {
	inputIDs := []string{sources[0].SourceID, sources[1].SourceID}
	identity := extractorIdentity{
		ExtractorType: extractorType, ExtractorVersion: extractorVersion,
		InputSourceIDs: inputIDs, ProducerID: producerID, ProducerType: producerType,
		ProducerVersion: producerVersion, ProjectorProfileID: profileID,
	}
	identitySHA, err := digestValue(extractorIdentityDomain, identity)
	if err != nil {
		return Extractor{}, err
	}
	value := Extractor{
		ExtractorID:             "graph-extractor-" + identitySHA,
		ExtractorIdentitySHA256: identitySHA, ExtractorType: extractorType,
		ExtractorVersion: extractorVersion, InputSourceIDs: inputIDs,
		ProducerID: producerID, ProducerType: producerType, ProducerVersion: producerVersion,
		ProjectorProfileID: profileID,
	}
	value.ExtractorSHA256, err = digestValue(extractorDomain, value)
	return value, err
}
