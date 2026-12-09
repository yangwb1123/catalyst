package planningownergraphsnapshot

import "fmt"

func (value *projector) buildSnapshot(requestSHA256 string) (Snapshot, []byte, error) {
	nodes, err := value.buildNodes()
	if err != nil {
		return Snapshot{}, nil, err
	}
	edges, err := value.buildEdges()
	if err != nil {
		return Snapshot{}, nil, err
	}
	if err := validateProjectionCounts(value.inputs, nodes, edges); err != nil {
		return Snapshot{}, nil, err
	}
	coverage := buildCoverage(nodes, edges)
	snapshot := Snapshot{
		ADR0062NodeCrosswalk: []Crosswalk{}, APIVersion: snapshotVersion,
		Canonicalization: canonicalization, Coverage: coverage, Edges: edges,
		Extractors: []Extractor{value.extractor}, Freshness: Freshness{
			ExpiresAtUnixMS: nil, ObservedAtUnixMS: nil,
			ReasonCodes: cloneStrings(freshnessReasons), Status: "unknown",
		}, Nodes: nodes, ProfileID: profileID,
		ProjectID:     value.inputs.project.envelope.Request.ProjectID,
		RequestSHA256: requestSHA256, Result: resultText, Sources: cloneSources(value.sources),
		SystemKnowledgeStatus:    "unknown",
		SystemUnknownReasonCodes: cloneStrings(systemUnknownReasons),
		UnresolvedEdges:          []emptyRecord{}, UnresolvedNodes: []emptyRecord{},
	}
	if err := sealSnapshotSets(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	if err := value.sealSnapshotIdentity(&snapshot); err != nil {
		return Snapshot{}, nil, err
	}
	encoded, err := canonicalJSON(snapshot, maxSnapshotBytes)
	return snapshot, encoded, err
}

func validateProjectionCounts(inputs joinedInputs, nodes []Node, edges []Edge) error {
	bindings := inputs.ownership.document.Bindings
	owners := uniqueOwners(bindings)
	if len(nodes) != len(owners)+len(bindings) || len(edges) != len(bindings) {
		return fmt.Errorf("owner graph projection is not bijective")
	}
	total := 0
	for _, node := range nodes {
		total += len(node.SourceLocators)
	}
	for _, edge := range edges {
		total += len(edge.SourceLocators)
	}
	if total > maxAggregateLocators {
		return fmt.Errorf("aggregate source locators exceed %d", maxAggregateLocators)
	}
	return nil
}

func sealSnapshotSets(value *Snapshot) error {
	var err error
	if value.SourceSetSHA256, err = setDigest(sourceSetDomain, value.Sources); err != nil {
		return err
	}
	if value.ExtractorSetSHA256, err = setDigest(extractorSetDomain, value.Extractors); err != nil {
		return err
	}
	if value.NodeSetSHA256, err = setDigest(nodeSetDomain, value.Nodes); err != nil {
		return err
	}
	if value.EdgeSetSHA256, err = setDigest(edgeSetDomain, value.Edges); err != nil {
		return err
	}
	return sealEmptySetsAndCoverage(value)
}

func sealEmptySetsAndCoverage(value *Snapshot) error {
	var err error
	if value.UnresolvedNodeSetSHA256, err = setDigest(unresolvedNodeSetDomain, value.UnresolvedNodes); err != nil {
		return err
	}
	if value.UnresolvedEdgeSetSHA256, err = setDigest(unresolvedEdgeSetDomain, value.UnresolvedEdges); err != nil {
		return err
	}
	if value.CrosswalkSetSHA256, err = setDigest(crosswalkSetDomain, value.ADR0062NodeCrosswalk); err != nil {
		return err
	}
	value.CoverageSHA256, err = digestValue(coverageDomain, value.Coverage)
	return err
}

func (worker *projector) sealSnapshotIdentity(value *Snapshot) error {
	identity := snapshotIdentity{
		CoverageSHA256: value.CoverageSHA256, CrosswalkSetSHA256: value.CrosswalkSetSHA256,
		EdgeSetSHA256: value.EdgeSetSHA256, ExtractorSetSHA256: value.ExtractorSetSHA256,
		NodeSetSHA256: value.NodeSetSHA256, ProfileID: value.ProfileID,
		ProjectID: value.ProjectID, RequestSHA256: value.RequestSHA256,
		SourceSetSHA256:         value.SourceSetSHA256,
		UnresolvedEdgeSetSHA256: value.UnresolvedEdgeSetSHA256,
		UnresolvedNodeSetSHA256: value.UnresolvedNodeSetSHA256,
	}
	digest, err := digestValue(snapshotIdentityDomain, identity)
	if err != nil {
		return err
	}
	value.SnapshotIdentitySHA256, value.SnapshotID = digest, "graph-snapshot-"+digest
	if err := worker.claimIdentity("snapshot", digest, value.SnapshotID); err != nil {
		return err
	}
	value.SnapshotSHA256, err = digestValue(snapshotDomain, *value)
	return err
}
