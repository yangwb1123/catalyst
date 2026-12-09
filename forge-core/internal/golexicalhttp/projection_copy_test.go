package golexicalhttp

import "slices"

// Read-only views are test helpers, not a mutable production API.
func (projection *Projection) snapshotCopy() Snapshot {
	if projection == nil {
		return Snapshot{}
	}
	view := projection.snapshot
	view.Registrations = append([]routeRegistration{}, view.Registrations...)
	view.Routes = append([]Route{}, view.Routes...)
	for index := range view.Routes {
		view.Routes[index].Calls = append([]CallRef{}, view.Routes[index].Calls...)
	}
	view.TestLinks = append([]TestLink{}, view.TestLinks...)
	view.Unknown = slices.Clone(view.Unknown)
	return view
}

func (projection *CompositeProjection) viewCopy() CompositeView {
	if projection == nil {
		return CompositeView{}
	}
	view := projection.view
	view.OverlayNodes = append([]OverlayNode{}, view.OverlayNodes...)
	for i := range view.OverlayNodes {
		view.OverlayNodes[i].Components = slices.Clone(view.OverlayNodes[i].Components)
		view.OverlayNodes[i].Evidence = slices.Clone(view.OverlayNodes[i].Evidence)
	}
	view.OverlayEdges = append([]OverlayEdge{}, view.OverlayEdges...)
	for i := range view.OverlayEdges {
		view.OverlayEdges[i].Evidence = slices.Clone(view.OverlayEdges[i].Evidence)
	}
	view.Routes = append([]overlayRoute{}, view.Routes...)
	view.TestReferences = append([]OverlayTestReference{}, view.TestReferences...)
	view.OverlayCoverage = slices.Clone(view.OverlayCoverage)
	view.Unknown = slices.Clone(view.Unknown)
	return view
}
