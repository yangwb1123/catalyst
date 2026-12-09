package golexicalhttp

import (
	"go/ast"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const taskdServerPath = "examples/go-taskd/internal/httpapi/server.go"

func TestRouteDoesNotInventDispatchFromRequestAliasOrFallthrough(t *testing.T) {
	raw := taskdHandlerSource(t)
	const parse = "id, ok := parseID(r.URL.Path)"
	cases := []struct{ label, before, after string }{
		{"request alias", parse, "alias := r\n alias.Method = http.MethodGet\n " + parse},
		{"request passed to function", parse, "normalize(r)\n " + parse},
		{"request field address", parse, "normalizeMethod(&r.Method)\n " + parse},
		{"fallthrough", "respondTask(w, t, err)\n\tcase http.MethodPatch:",
			"respondTask(w, t, err)\n fallthrough\n case http.MethodPatch:"},
		{"unknown case", "case http.MethodGet:\n\t\tt, err := s.Get(id)", "case customMethod:\n t, err := s.Get(id)"},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			changed := modifySource(t, raw, tc.before, tc.after)
			file := parseTaskdHandler(t, changed)
			routes, registrations, err := extractRoutes([]*parsedFile{file})
			if err != nil || len(registrations) != 2 {
				t.Fatalf("literal mux observations should survive unknown method binding: %v", err)
			}
			if slices.ContainsFunc(routes, func(route Route) bool { return route.MuxPattern == "/tasks/" }) {
				t.Fatal("unsupported request binding produced a method route")
			}
		})
	}
}

func TestMiddlewareDoesNotAcceptDeferredArgumentEvaluation(t *testing.T) {
	raw := taskdHandlerSource(t)
	changed := modifySource(t, raw, "defer func() {", "defer replaceHandler(&h)()\n defer func() {")
	file := parseTaskdHandler(t, changed)
	routes, registrations, err := extractRoutes([]*parsedFile{file})
	if err != nil || len(routes) != 0 || len(registrations) != 0 {
		t.Fatal("cannot connect mux through unproven middleware")
	}
}

func TestMiddlewareDoesNotForwardThroughDeferredHandlerCapture(t *testing.T) {
	raw := taskdHandlerSource(t)
	for _, capture := range []string{"h = http.NotFoundHandler()", "_ = &h", "_ = h.(*http.ServeMux)"} {
		changed := modifySource(t, raw, "defer func() {", "defer func() {\n "+capture+"\n")
		file := parseTaskdHandler(t, changed)
		routes, registrations, err := extractRoutes([]*parsedFile{file})
		if err != nil || len(routes) != 0 || len(registrations) != 0 {
			t.Fatalf("handler reference %q should prevent a bound-wrapper claim: %v", capture, err)
		}
	}
}

func TestLiteralMuxPathRejectsNoncanonicalSeparators(t *testing.T) {
	for _, value := range []string{"//", "/tasks//", "/tasks/../", "/tasks/%2F", "host/tasks"} {
		if validMuxPath(value) {
			t.Fatalf("noncanonical or unproven mux path accepted: %q", value)
		}
	}
	for _, value := range []string{"/", "/tasks/", "/tasks"} {
		if !validMuxPath(value) {
			t.Fatalf("literal mux path did not pass: %q", value)
		}
	}
}

func TestObservedRouteConstructorsRespectSelectorBounds(t *testing.T) {
	const source = `package router
import "net/http"
func Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/x", handle)
	return mux
}
func handle(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		w.WriteHeader(http.StatusOK)
	}
}`
	pkg := "m/" + strings.Repeat("a/", 254) + "xx"
	name := strings.Repeat("Ω", 80)
	for _, tc := range []struct {
		pkg, name string
		valid     bool
	}{{pkg, name, true}, {pkg + "x", name, false}, {pkg, name + "x", false}} {
		raw := strings.Replace(source, "func Router(", "func "+tc.name+"(", 1)
		file, err := parseSource(".", tc.pkg, SourceFile{"router.go", []byte(raw)})
		if err != nil {
			t.Fatal(err)
		}
		query := Query{ConstructorName: tc.name, ConstructorPackage: tc.pkg, Method: "GET", MuxPattern: "/x"}
		routes, registrations, err := extractRoutes([]*parsedFile{file})
		if tc.valid && (err != nil || len(routes) != 1 || len(registrations) != 1 ||
			ValidateSelection("router", &query) != nil) {
			t.Fatalf("wire-limit constructor was not queryable: %v", err)
		}
		if !tc.valid && (err == nil || routes != nil || registrations != nil ||
			ValidateSelection("router", &query) == nil) {
			t.Fatal("unqueryable constructor produced a partial projection or valid selector")
		}
	}
}

func TestRouteAllocationBudgetChecksRepeatedHandlerBeforeEmission(t *testing.T) {
	const fixture = `
package main
import "net/http"
func New() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/first", handler)
	mux.HandleFunc("/second", handler)
	return mux
}
func handler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		other()
	}
}
func other() {}
`
	file, err := parseSource(".", "example.test/fixture", SourceFile{"main.go", []byte(fixture)})
	if err != nil {
		t.Fatal(err)
	}
	scan := routeScanner{index: declarationsByName([]*parsedFile{file}),
		methods: make(map[*ast.FuncDecl][]methodProof), patternsLeft: 2, routesLeft: 2, callRefsLeft: 1}
	newFunc := file.AST.Scope.Lookup("New").Decl.(*ast.FuncDecl)
	routes, registrations, err := scan.scanConstructor(file, newFunc)
	if err == nil || !strings.Contains(err.Error(), "call references") ||
		routes != nil || registrations != nil || len(scan.methods) != 1 {
		t.Fatalf("expected fail-closed early aggregate guard with shared proof, got %v", err)
	}
	scan = routeScanner{index: scan.index, methods: make(map[*ast.FuncDecl][]methodProof),
		patternsLeft: 2, routesLeft: 2, callRefsLeft: 0}
	if _, _, err := scan.scanConstructor(file, newFunc); err == nil ||
		!strings.Contains(err.Error(), "while scanning") {
		t.Fatalf("per-case call allocation was not bounded: %v", err)
	}
}

func taskdHandlerSource(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", taskdServerPath))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func modifySource(t *testing.T, raw, before, after string) string {
	t.Helper()
	result := strings.Replace(raw, before, after, 1)
	if result == raw {
		t.Fatal("test did not actually modify input")
	}
	return result
}

func parseTaskdHandler(t *testing.T, raw string) *parsedFile {
	t.Helper()
	file, err := parseSource("examples/go-taskd", "example/taskd",
		SourceFile{taskdServerPath, []byte(raw)})
	if err != nil {
		t.Fatal(err)
	}
	return file
}
