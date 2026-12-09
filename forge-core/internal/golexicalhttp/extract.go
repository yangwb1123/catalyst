package golexicalhttp

import (
	"cmp"
	"fmt"
	"go/ast"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	snapshotAPI     = "forgeos.governance.go-lexical-http-surface-snapshot/v1"
	maxLexicalFiles = 1024
	maxLexicalBytes = 8 << 20
	maxRoutes       = 2048
	maxTestLinks    = 4096
	maxCallRefs     = 16_384
)

// Snapshot records lexical routes and test references for one declared project
// scope and one selected Go module; it never attests a complete system graph.
type Snapshot struct {
	APIVersion       string               `json:"api_version"`
	ProjectID        string               `json:"project_id"`
	ModulePath       string               `json:"module_path"`
	ProductionSHA256 string               `json:"production_sha256"`
	Registrations    []routeRegistration  `json:"registrations"`
	MethodGaps       []methodPartitionGap `json:"unresolved_method_partitions"`
	Routes           []Route              `json:"routes"`
	TestLinks        []TestLink           `json:"test_links"`
	Unknown          []string             `json:"unknown_reason_codes"`
}

// Projection owns the value produced by Extract. A caller-supplied Snapshot
// cannot be presented as a verified lexical observation.
type Projection struct {
	snapshot Snapshot
	source   *BoundSource
}

// Extract operates exclusively on verified preimages retained by Bind.
func Extract(source *BoundSource, projectID string) (*Projection, error) {
	if source.selectedProductionSHA256() == "" || !validProjectID(projectID) {
		return nil, fmt.Errorf("bound Go source and declared project ID are required")
	}
	files, omitted, err := parseSelectedFiles(source)
	if err != nil {
		return nil, err
	}
	routes, registrations, err := extractRoutes(files)
	if err != nil {
		return nil, err
	}
	links := linkTests(files, routes, registrations)
	if len(links) > maxTestLinks {
		return nil, fmt.Errorf("test-reference count exceeds lexical graph bound")
	}
	slices.SortFunc(links, compareLinks)
	return &Projection{source: source, snapshot: Snapshot{
		APIVersion: snapshotAPI, ProjectID: projectID, ModulePath: source.selectedModulePath(),
		ProductionSHA256: source.selectedProductionSHA256(), Registrations: registrations, Routes: routes,
		MethodGaps: collectMethodPartitionGaps(registrations, routes),
		TestLinks:  append([]TestLink{}, links...), Unknown: unknownReasons(source, omitted),
	}}, nil
}

func parseSelectedFiles(source *BoundSource) ([]*parsedFile, bool, error) {
	if len(source.goFiles) > maxLexicalFiles {
		return nil, false, fmt.Errorf("selected Go files exceed lexical extractor file bound")
	}
	files := make([]*parsedFile, 0, len(source.goFiles))
	omit := make(map[string]bool)
	total := 0
	for _, raw := range source.goFiles {
		total += len(raw.Content)
		if total > maxLexicalBytes {
			return nil, false, fmt.Errorf("selected Go bytes exceed lexical extractor byte bound")
		}
		file, err := parseSource(source.selectedModuleDirectory(), source.selectedModulePath(),
			SourceFile{Path: raw.Path, Content: raw.Content})
		if err != nil {
			pkg, pkgErr := lexicalPackage(source.selectedModuleDirectory(), source.selectedModulePath(), raw.Path)
			if pkgErr != nil {
				return nil, false, fmt.Errorf("bound source has unexpected Go path: %w", pkgErr)
			}
			omit[pkg] = true
			continue
		}
		files = append(files, file)
	}
	validateSelectedAliases(files, source.selectedModulePath(), omit)
	return slices.DeleteFunc(files, func(f *parsedFile) bool { return omit[f.PackagePath] }),
		len(omit) != 0, nil
}

func validateSelectedAliases(files []*parsedFile, modulePath string, omit map[string]bool) {
	packages := make(map[string]string)
	for _, file := range files {
		if strings.HasSuffix(file.Path, "_test.go") {
			continue
		}
		if name := packages[file.PackagePath]; name != "" && name != file.AST.Name.Name {
			omit[file.PackagePath] = true
		}
		packages[file.PackagePath] = file.AST.Name.Name
	}
	for _, file := range files {
		for _, spec := range file.AST.Imports {
			if spec.Name != nil {
				continue
			}
			importPath, _ := strconv.Unquote(spec.Path.Value)
			if importPath != modulePath && !strings.HasPrefix(importPath, modulePath+"/") {
				continue
			}
			if name := packages[importPath]; name != "" && path.Base(importPath) != name {
				omit[file.PackagePath] = true
			}
		}
	}
}

func extractRoutes(files []*parsedFile) ([]Route, []routeRegistration, error) {
	production := make([]*parsedFile, 0, len(files))
	for _, file := range files {
		if !strings.HasSuffix(file.Path, "_test.go") {
			production = append(production, file)
		}
	}
	scan := routeScanner{
		index: declarationsByName(production), methods: make(map[*ast.FuncDecl][]methodProof),
		patternsLeft: maxRoutes, routesLeft: maxRoutes, callRefsLeft: maxCallRefs,
	}
	routes := make([]Route, 0)
	registrations := make([]routeRegistration, 0)
	for _, file := range production {
		for _, declaration := range file.AST.Decls {
			fn, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			methods, patterns, err := scan.scanConstructor(file, fn)
			if err != nil {
				return nil, nil, err
			}
			registrations = append(registrations, patterns...)
			routes = append(routes, methods...)
		}
	}
	slices.SortFunc(routes, compareRoutes)
	slices.SortFunc(registrations, func(a, b routeRegistration) int {
		return cmp.Or(cmp.Compare(a.Constructor.PackagePath, b.Constructor.PackagePath),
			cmp.Compare(a.Constructor.Name, b.Constructor.Name), cmp.Compare(a.MuxPattern, b.MuxPattern))
	})
	return routes, registrations, nil
}

func compareRoutes(a, b Route) int {
	return cmp.Or(cmp.Compare(a.Constructor.PackagePath, b.Constructor.PackagePath),
		cmp.Compare(a.Constructor.Name, b.Constructor.Name), cmp.Compare(a.MuxPattern, b.MuxPattern),
		cmp.Compare(a.Method, b.Method))
}

func compareLinks(a, b TestLink) int {
	return cmp.Or(cmp.Compare(a.Constructor.PackagePath, b.Constructor.PackagePath),
		cmp.Compare(a.Constructor.Name, b.Constructor.Name), cmp.Compare(a.MuxPattern, b.MuxPattern),
		cmp.Compare(a.Method, b.Method), cmp.Compare(a.Test.PackagePath, b.Test.PackagePath),
		cmp.Compare(a.Test.Name, b.Test.Name), cmp.Compare(a.Request.Path, b.Request.Path),
		cmp.Compare(a.Request.StartByte, b.Request.StartByte))
}

func unknownReasons(source *BoundSource, omitted bool) []string {
	reasons := []string{
		"dynamic_dispatch_and_selected_build_not_observed",
		"freshness_and_system_coverage_unknown",
		"http_api_schema_not_observed",
		"system_change_impact_not_assessed",
		"test_execution_result_and_coverage_not_observed",
	}
	if omitted {
		reasons = append(reasons, "unsupported_or_ambiguous_lexical_source")
	}
	if source.hasObservationDiagnostics() {
		reasons = append(reasons, "upstream_lexical_observation_has_diagnostics")
	}
	slices.Sort(reasons)
	return reasons
}

func validProjectID(value string) bool {
	if len(value) == 0 || len(value) > 160 {
		return false
	}
	for index, c := range value {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		if index == 0 || !strings.ContainsRune("._:/-", c) {
			return false
		}
	}
	return true
}
