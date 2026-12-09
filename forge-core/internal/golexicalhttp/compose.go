package golexicalhttp

import (
	"encoding/base64"
	"fmt"
	"slices"
)

const compositeAPI = "forgeos.governance.go-lexical-http-composed-view/v1"

// Compose derives the unchanged ADR-0066 base and anchors the additional API,
// call, and test-reference records to it. This is not a GraphSnapshot v1 wire.
func Compose(projection *Projection) (*CompositeProjection, error) {
	if projection == nil || projection.source == nil ||
		projection.snapshot.APIVersion != snapshotAPI {
		return nil, fmt.Errorf("composition requires a source-bound lexical projection")
	}
	snapshot := projection.snapshot
	base, index, err := buildCompositeBase(projection.source, snapshot.ProjectID)
	if err != nil {
		return nil, err
	}
	result := CompositeView{
		APIVersion: compositeAPI, ProjectID: snapshot.ProjectID,
		ADR0053ProductionSHA256: snapshot.ProductionSHA256,
		BaseEnvelopeBase64URL:   base64.RawURLEncoding.EncodeToString(base.JSON()),
		BaseEnvelopeSHA256:      base.SHA256(), BaseSnapshotSHA256: base.SnapshotSHA256(),
		Routes: []overlayRoute{}, TestReferences: []OverlayTestReference{},
		MethodGaps:            []composedMethodGap{},
		SystemKnowledgeStatus: "unknown", FreshnessStatus: "unknown", EpistemicStatus: "derived",
		Unknown: slices.Clone(snapshot.Unknown),
	}
	if err := addOverlay(index, snapshot, &result); err != nil {
		return nil, err
	}
	if err := sealComposite(&result); err != nil {
		return nil, err
	}
	return &CompositeProjection{view: result}, nil
}

type composer struct {
	base    *baseIndex
	overlay *overlayBuilder
	routes  map[Query]overlayRoute
}

func addOverlay(index *baseIndex, snapshot Snapshot, result *CompositeView) error {
	c := composer{
		base: index, overlay: newOverlayBuilder(snapshot.ProjectID),
		routes: make(map[Query]overlayRoute, len(snapshot.Routes)),
	}
	for _, route := range snapshot.Routes {
		anchor, err := c.addRoute(route)
		if err != nil {
			return err
		}
		if _, exists := c.routes[anchor.Selection]; exists {
			return fmt.Errorf("duplicate composed lexical route selection")
		}
		c.routes[anchor.Selection] = anchor
		result.Routes = append(result.Routes, anchor)
	}
	for _, test := range snapshot.TestLinks {
		ref, err := c.addTest(test)
		if err != nil {
			return err
		}
		result.TestReferences = append(result.TestReferences, ref)
	}
	result.OverlayNodes, result.OverlayEdges = c.overlay.records()
	for _, gap := range snapshot.MethodGaps {
		if !validOverlayText(gap.Registration.Source.Path, maxOverlayTextBytes) {
			return fmt.Errorf("unresolved method partition path violates overlay text limits")
		}
		pkg, err := index.packageFor(gap.Registration.Source, compileRole)
		if err != nil {
			return err
		}
		result.MethodGaps = append(result.MethodGaps, composedMethodGap{pkg.id, gap})
	}
	result.OverlayCoverage = overlayCoverage(result.OverlayNodes, result.OverlayEdges, len(result.MethodGaps))
	return nil
}

func overlayCoverage(nodes []OverlayNode, edges []OverlayEdge, methodGaps int) []OverlayCoverage {
	rows := []OverlayCoverage{
		{Surface: "api_event_contract", ReasonCodes: []string{"http_api_schema_not_observed"}},
		{Surface: "symbol_call_runtime", ReasonCodes: []string{"runtime_dispatch_not_observed"}},
		{Surface: "test_verification", ReasonCodes: []string{"test_execution_and_results_not_observed"}},
	}
	nodeKinds := make(map[string]string, len(nodes))
	kindToCoverage := map[string]int{"api": 0, "symbol": 1, "test": 2}
	for _, node := range nodes {
		nodeKinds[node.NodeID] = node.NodeType
		rows[kindToCoverage[node.NodeType]].NodeCount++
	}
	for _, edge := range edges {
		switch edge.Relation {
		case "exposes", "implements":
			rows[0].EdgeCount++
		case "calls":
			rows[1].EdgeCount++
		case "depends_on":
			rows[2].EdgeCount++
		case "contains":
			rows[kindToCoverage[nodeKinds[edge.ToID]]].EdgeCount++
		}
	}
	for index := range rows {
		rows[index].Status = "not_observed"
		if rows[index].NodeCount != 0 || rows[index].EdgeCount != 0 {
			rows[index].Status = "partial"
		}
	}
	if methodGaps != 0 {
		rows[0].Status = "partial"
		rows[0].ReasonCodes = append(rows[0].ReasonCodes, unprovenMethodPartition)
	}
	return rows
}
