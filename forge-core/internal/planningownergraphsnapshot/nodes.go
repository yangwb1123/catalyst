package planningownergraphsnapshot

import (
	"fmt"
	"sort"
)

func (value *projector) buildNodes() ([]Node, error) {
	owners := uniqueOwners(value.inputs.ownership.document.Bindings)
	if len(owners) > maxOwners {
		return nil, fmt.Errorf("owner count exceeds %d", maxOwners)
	}
	result := make([]Node, 0, len(owners)+len(value.inputs.ownership.document.Bindings))
	for _, owner := range owners {
		node, err := value.buildOwnerNode(owner)
		if err != nil {
			return nil, err
		}
		value.ownerNodeIDs[owner], value.nodesByID[node.NodeID] = node.NodeID, node
		result = append(result, node)
	}
	for _, binding := range value.inputs.ownership.document.Bindings {
		node, err := value.buildCapabilityNode(binding.CapabilityID)
		if err != nil {
			return nil, err
		}
		value.capabilityNodeIDs[binding.CapabilityID], value.nodesByID[node.NodeID] = node.NodeID, node
		result = append(result, node)
	}
	if len(result) > maxNodes || len(result) != len(owners)+len(value.inputs.ownership.document.Bindings) {
		return nil, fmt.Errorf("node projection is not bijective")
	}
	sort.Slice(result, func(left, right int) bool { return result[left].NodeID < result[right].NodeID })
	return result, nil
}

func uniqueOwners(bindings []ownershipBinding) []string {
	seen := make(map[string]struct{}, len(bindings))
	for _, binding := range bindings {
		seen[binding.OwnerSkill] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for owner := range seen {
		result = append(result, owner)
	}
	sort.Strings(result)
	return result
}

func (value *projector) buildOwnerNode(owner string) (Node, error) {
	return value.sealNode(nodeIdentity{
		IdentityNamespace: "planning",
		IdentityProfileID: "declared-planning-skill-package-owner-v1",
		NodeType:          "owner", ProjectID: value.inputs.project.envelope.Request.ProjectID,
		QualifiedNameComponents: []string{owner},
	}, []SourceLocator{value.mappingLocator()})
}

func (value *projector) buildCapabilityNode(capability string) (Node, error) {
	return value.sealNode(nodeIdentity{
		IdentityNamespace: "planning", IdentityProfileID: "planning-fine-capability-id-v1",
		NodeType: "business_capability", ProjectID: value.inputs.project.envelope.Request.ProjectID,
		QualifiedNameComponents: []string{capability},
	}, value.capabilityLocators())
}

func (value *projector) sealNode(identity nodeIdentity, locators []SourceLocator) (Node, error) {
	identitySHA, err := digestValue(nodeIdentityDomain, identity)
	if err != nil {
		return Node{}, err
	}
	nodeID := "graph-node-" + identitySHA
	if err := value.claimIdentity("node", identitySHA, nodeID); err != nil {
		return Node{}, err
	}
	item := Node{
		ClaimRecordIDs: []string{}, DataClassification: "unknown", EpistemicStatus: "derived",
		EvidenceRecordIDs: []string{}, ExtractorSHA256s: []string{value.extractor.ExtractorSHA256},
		FreshnessStatus: "unknown", IdentityNamespace: identity.IdentityNamespace,
		IdentityProfileID: identity.IdentityProfileID, LifecycleStatus: "unknown",
		NodeID: nodeID, NodeIdentitySHA256: identitySHA, NodeType: identity.NodeType,
		OwnerNodeIDs: []string{}, OwnerStatus: "unknown", ProjectID: identity.ProjectID,
		ProvenanceStatus: "unknown", QualifiedNameComponents: cloneStrings(identity.QualifiedNameComponents),
		SourceIDs: cloneStrings(value.sourceIDs), SourceLocators: cloneLocators(locators),
		ValidityStatus: "unknown",
	}
	item.NodeSHA256, err = digestValue(nodeDomain, item)
	return item, err
}

func (value *projector) catalogLocator() SourceLocator {
	content := value.inputs.ownership.document.Request.CatalogSource.ContentSHA256
	return SourceLocator{
		ContentSHA256: &content, Path: catalogPath,
		Role: "capability_catalog", SourceID: value.projectSource.SourceID,
	}
}

func (value *projector) mappingLocator() SourceLocator {
	content := value.inputs.ownership.document.Request.MappingSource.ContentSHA256
	return SourceLocator{
		ContentSHA256: &content, Path: mappingPath,
		Role: "capability_skill_map", SourceID: value.projectSource.SourceID,
	}
}

func (value *projector) capabilityLocators() []SourceLocator {
	return []SourceLocator{value.catalogLocator(), value.mappingLocator()}
}
