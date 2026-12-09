package planningownergraphsnapshot

import (
	"fmt"
	"sort"
)

func (value *projector) buildEdges() ([]Edge, error) {
	bindings := value.inputs.ownership.document.Bindings
	if len(bindings) > maxEdges {
		return nil, fmt.Errorf("edge count exceeds %d", maxEdges)
	}
	result := make([]Edge, 0, len(bindings))
	for _, binding := range bindings {
		from, ownerExists := value.ownerNodeIDs[binding.OwnerSkill]
		to, capabilityExists := value.capabilityNodeIDs[binding.CapabilityID]
		if !ownerExists || !capabilityExists {
			return nil, fmt.Errorf("ownership edge endpoint is absent")
		}
		edge, err := value.sealEdge(edgeIdentity{
			CategoryAxes: []string{"ownership"}, FromNodeID: from,
			IdentityProfileID:     "planning-declared-primary-ownership-v1",
			ParallelDiscriminator: "declared_primary_owner", Relation: "owns", ToNodeID: to,
		}, value.capabilityLocators())
		if err != nil {
			return nil, err
		}
		result = append(result, edge)
	}
	if len(result) != len(bindings) {
		return nil, fmt.Errorf("ownership edge projection is not bijective")
	}
	sort.Slice(result, func(left, right int) bool { return result[left].EdgeID < result[right].EdgeID })
	return result, nil
}

func (value *projector) sealEdge(identity edgeIdentity, locators []SourceLocator) (Edge, error) {
	if err := value.validateEdgeIdentity(identity); err != nil {
		return Edge{}, err
	}
	identitySHA, err := digestValue(edgeIdentityDomain, identity)
	if err != nil {
		return Edge{}, err
	}
	edgeID := "graph-edge-" + identitySHA
	if err := value.claimIdentity("edge", identitySHA, edgeID); err != nil {
		return Edge{}, err
	}
	item := Edge{
		CategoryAxes: cloneStrings(identity.CategoryAxes), ClaimRecordIDs: []string{},
		DataClassification: "unknown", EdgeID: edgeID, EdgeIdentitySHA256: identitySHA,
		EpistemicStatus: "derived", EvidenceRecordIDs: []string{},
		ExtractorSHA256s: []string{value.extractor.ExtractorSHA256}, FreshnessStatus: "unknown",
		FromNodeID: identity.FromNodeID, IdentityProfileID: identity.IdentityProfileID,
		ImportDiscriminator: nil, LifecycleStatus: "unknown", OwnerNodeIDs: []string{},
		OwnerStatus: "unknown", ParallelDiscriminator: identity.ParallelDiscriminator,
		ProvenanceStatus: "unknown", Relation: identity.Relation,
		SourceIDs: cloneStrings(value.sourceIDs), SourceLocators: cloneLocators(locators),
		SourceRole: nil, ToNodeID: identity.ToNodeID, ValidityStatus: "unknown",
	}
	item.EdgeSHA256, err = digestValue(edgeDomain, item)
	return item, err
}

func (value *projector) validateEdgeIdentity(identity edgeIdentity) error {
	from, fromOK := value.nodesByID[identity.FromNodeID]
	to, toOK := value.nodesByID[identity.ToNodeID]
	if !fromOK || !toOK || from.NodeType != "owner" || to.NodeType != "business_capability" {
		return fmt.Errorf("ownership edge endpoint taxonomy is invalid")
	}
	if len(identity.CategoryAxes) != 1 || identity.CategoryAxes[0] != "ownership" ||
		identity.IdentityProfileID != "planning-declared-primary-ownership-v1" ||
		identity.ImportDiscriminator != nil || identity.SourceRole != nil ||
		identity.ParallelDiscriminator != "declared_primary_owner" || identity.Relation != "owns" {
		return fmt.Errorf("ownership edge semantic identity is invalid")
	}
	return nil
}
