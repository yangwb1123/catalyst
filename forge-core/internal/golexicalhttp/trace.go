package golexicalhttp

import (
	"fmt"
	"go/token"
	"slices"

	"forgeos/forge-core/internal/gopackagegraph"
)

const (
	maxConstructorPackageBytes = 512
	maxConstructorNameBytes    = 160
)

// Query selects a literal registration pattern, not a concrete request URL.
type Query struct {
	ConstructorName    string `json:"constructor_name"`
	ConstructorPackage string `json:"constructor_package"`
	Method             string `json:"method"`
	MuxPattern         string `json:"mux_pattern"`
}

// TraceResult is evidence for one lexical path, or an explicit UNKNOWN. A
// missing graph edge never establishes that the application has no impact.
type TraceResult struct {
	Status           string     `json:"status"`
	ProjectID        string     `json:"project_id"`
	ProductionSHA256 string     `json:"production_sha256"`
	Route            *Route     `json:"route"`
	TestLinks        []TestLink `json:"test_links"`
	Unknown          []string   `json:"unknown_reason_codes"`
}

func Trace(projection *Projection, query Query) (TraceResult, error) {
	if projection == nil || projection.snapshot.APIVersion != snapshotAPI ||
		ValidateSelection(projection.snapshot.ProjectID, &query) != nil {
		return TraceResult{}, fmt.Errorf("trace requires a lexical snapshot and exact method/mux selector")
	}
	snapshot := projection.snapshot
	result := TraceResult{Status: "unknown", ProjectID: snapshot.ProjectID,
		ProductionSHA256: snapshot.ProductionSHA256, TestLinks: []TestLink{},
		Unknown: slices.Clone(snapshot.Unknown)}
	for _, route := range snapshot.Routes {
		if !query.matches(route.Constructor, route.Method, route.MuxPattern) {
			continue
		}
		if result.Route != nil {
			result.Route = nil
			result.Unknown = append(result.Unknown, "ambiguous_lexical_route")
			return result, nil
		}
		copyRoute := route
		copyRoute.Calls = append([]CallRef{}, route.Calls...)
		result.Route = &copyRoute
	}
	if result.Route == nil {
		result.Unknown = append(result.Unknown, "lexical_route_not_observed")
		return result, nil
	}
	return collectTraceLinks(snapshot, query, result), nil
}

// ValidateSelection checks declaration-only project and optional route selectors
// without opening sources, so adapters can reject malformed selections first.
func ValidateSelection(projectID string, query *Query) error {
	if !validProjectID(projectID) {
		return fmt.Errorf("project ID must be a canonical bounded declaration")
	}
	if query != nil && (!validConstructorSelector(query.ConstructorPackage, query.ConstructorName) ||
		!validMuxPath(query.MuxPattern) || !slices.Contains(methodConstants[:], query.Method)) {
		return fmt.Errorf("trace requires an exact constructor and method/mux pattern")
	}
	return nil
}

func validConstructorSelector(pkg, name string) bool {
	return len(pkg) <= maxConstructorPackageBytes && gopackagegraph.IsCanonicalImportPath(pkg) &&
		len(name) <= maxConstructorNameBytes && token.IsIdentifier(name)
}

func (query Query) matches(constructor Symbol, method, pattern string) bool {
	return constructor.PackagePath == query.ConstructorPackage &&
		constructor.Name == query.ConstructorName && method == query.Method &&
		pattern == query.MuxPattern
}

func collectTraceLinks(snapshot Snapshot, query Query, result TraceResult) TraceResult {
	result.Status = "lexical_route_observed"
	for _, link := range snapshot.TestLinks {
		if query.matches(link.Constructor, link.Method, link.MuxPattern) {
			result.TestLinks = append(result.TestLinks, link)
		}
	}
	if len(result.TestLinks) == 0 {
		result.Unknown = append(result.Unknown, "lexical_test_reference_not_observed")
	}
	return result
}
