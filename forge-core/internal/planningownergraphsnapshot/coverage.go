package planningownergraphsnapshot

func buildCoverage(nodes []Node, edges []Edge) Coverage {
	surfaces := make([]CoverageSurface, 0, len(surfaceNames))
	for _, name := range surfaceNames {
		if name == "owner_policy" {
			surfaces = append(surfaces, CoverageSurface{
				EdgeCount: int64(len(edges)), NodeCount: int64(len(nodes)),
				ReasonCodes: cloneStrings(ownerCoverageReasons), Status: "partial", Surface: name,
			})
			continue
		}
		surfaces = append(surfaces, CoverageSurface{
			ReasonCodes: []string{name + "_surface_not_observed"},
			Status:      "not_observed", Surface: name,
		})
	}
	return Coverage{
		Status: "partial", SurfaceCount: int64(len(surfaces)), Surfaces: surfaces,
	}
}
