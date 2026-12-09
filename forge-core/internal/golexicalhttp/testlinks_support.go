package golexicalhttp

import (
	"go/ast"
	"go/token"
	"strings"
)

func testingParameters(file *parsedFile, f *ast.FuncDecl, arity int) ([]parameter, bool) {
	wire := namedParameters(f.Type.Params)
	if len(wire) != arity || !selectorPointer(file, ast.Unparen(wire[0].typ), "testing", "T") {
		return nil, false
	}
	return wire, true
}

func plainTestCall(expr ast.Expr) *ast.CallExpr {
	call, _ := ast.Unparen(expr).(*ast.CallExpr)
	if call == nil || call.Ellipsis.IsValid() {
		return nil
	}
	return call
}

func shortTestBinding(statement ast.Stmt, results int) (*ast.Object, *ast.CallExpr) {
	assign, ok := statement.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != results || len(assign.Rhs) != 1 {
		return nil, nil
	}
	name, ok := assign.Lhs[0].(*ast.Ident)
	if !ok || name.Name == "_" || name.Obj == nil || name.Obj.Decl != assign {
		return nil, nil
	}
	call := plainTestCall(assign.Rhs[0])
	if call == nil {
		return nil, nil
	}
	return name.Obj, call
}

func stableTestObject(body *ast.BlockStmt, object *ast.Object) bool {
	if object == nil {
		return false
	}
	for _, statement := range body.List {
		if writesBinding(statement, object) {
			return false
		}
	}
	return true
}

// Audit all candidates together. An escaped server reference could change
// the URL, even through another binding, so allow only URL reads outside
// the initialization. A write invalidates its candidate, not its neighbors.
func auditServerUses(body *ast.BlockStmt, bindings map[*ast.Object]serverBinding) {
	audit := serverUseAudit{bindings: bindings, urlReceivers: make(map[*ast.Ident]bool)}
	ast.Inspect(body, audit.inspect)
}

type serverUseAudit struct {
	bindings     map[*ast.Object]serverBinding
	urlReceivers map[*ast.Ident]bool
}

func (audit serverUseAudit) inspect(n ast.Node) bool {
	if len(audit.bindings) == 0 {
		return false
	}
	switch node := n.(type) {
	case *ast.Ident:
		if binding, ok := audit.bindings[node.Obj]; ok && binding.identity != node && !audit.urlReceivers[node] {
			delete(audit.bindings, node.Obj)
		}
		delete(audit.urlReceivers, node)
	case *ast.SelectorExpr:
		if name, ok := ast.Unparen(node.X).(*ast.Ident); ok && node.Sel.Name == "URL" {
			if _, candidate := audit.bindings[name.Obj]; candidate {
				audit.urlReceivers[name] = true
			}
		}
	case *ast.AssignStmt:
		for _, lhs := range node.Lhs {
			audit.rejectWrite(lhs, node)
		}
	case *ast.IncDecStmt:
		audit.rejectWrite(node.X, nil)
	case *ast.RangeStmt:
		audit.rejectWrite(node.Key, nil)
		audit.rejectWrite(node.Value, nil)
	case *ast.UnaryExpr:
		if node.Op == token.AND {
			audit.rejectWrite(node.X, nil)
		}
	}
	return true
}

func (audit serverUseAudit) rejectWrite(expr ast.Expr, assignment *ast.AssignStmt) {
	object := testWriteRoot(expr)
	if binding, ok := audit.bindings[object]; ok && binding.position != assignment {
		delete(audit.bindings, object)
	}
}

func testWriteRoot(expr ast.Expr) *ast.Object {
	for {
		switch node := ast.Unparen(expr).(type) {
		case *ast.Ident:
			return node.Obj
		case *ast.SelectorExpr:
			expr = node.X
		case *ast.StarExpr:
			expr = node.X
		case *ast.IndexExpr:
			expr = node.X
		default:
			return nil
		}
	}
}

func onlyTestObjectUses(body ast.Node, object *ast.Object, allowed map[*ast.Ident]bool) bool {
	valid := true
	ast.Inspect(body, func(n ast.Node) bool {
		if name, ok := n.(*ast.Ident); ok && name.Obj == object && !allowed[name] {
			valid = false
		}
		return valid
	})
	return valid
}

func isRequestHelper(file *parsedFile, f *ast.FuncDecl) bool {
	params, ok := testingParameters(file, f, 4)
	if !ok {
		return false
	}
	method, url := params[1].identifier.Obj, params[2].identifier.Obj
	if !stableTestObject(f.Body, method) || !stableTestObject(f.Body, url) {
		return false
	}
	var request *ast.Object
	for _, statement := range f.Body.List {
		object, call := shortTestBinding(statement, 2)
		if call == nil {
			continue
		}
		if newTestRequest(file, call, method, url) {
			if request != nil {
				return false
			}
			request = object
			continue
		}
		if request != nil && lexicalTestDispatch(file, call, request) {
			assign := request.Decl.(*ast.AssignStmt)
			use := ast.Unparen(call.Args[0]).(*ast.Ident)
			allowed := map[*ast.Ident]bool{assign.Lhs[0].(*ast.Ident): true, use: true}
			return onlyTestObjectUses(f.Body, request, allowed)
		}
	}
	return false
}

func newTestRequest(file *parsedFile, call *ast.CallExpr, method, url *ast.Object) bool {
	return len(call.Args) == 3 && file.selector(call.Fun, "net/http", "NewRequest") &&
		localIdent(call.Args[0], method) && localIdent(call.Args[1], url)
}

func lexicalTestDispatch(file *parsedFile, call *ast.CallExpr, request *ast.Object) bool {
	method, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	return ok && method.Sel.Name == "Do" && len(call.Args) == 1 &&
		file.selector(method.X, "net/http", "DefaultClient") && localIdent(call.Args[0], request)
}

func (proof testProofs) serveOnConstructor(call *ast.CallExpr) (serverProof, bool) {
	if len(call.Args) != 1 || !proof.file.selector(call.Fun, "net/http/httptest", "NewServer") {
		return serverProof{}, false
	}
	factory := plainTestCall(call.Args[0])
	if factory == nil {
		return serverProof{}, false
	}
	ctor, ok := proof.testConstructor(factory.Fun)
	if !ok {
		return serverProof{}, false
	}
	return serverProof{constructor: ctor, evidence: proof.file.evidence(call)}, true
}

func (proof testProofs) testConstructor(expr ast.Expr) (Symbol, bool) {
	selector, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return Symbol{}, false
	}
	alias, ok := selector.X.(*ast.Ident)
	if !ok || alias.Obj != nil {
		return Symbol{}, false
	}
	importPath, ok := proof.file.imports[alias.Name]
	if !ok || importPath == "" {
		return Symbol{}, false
	}
	ctor := Symbol{PackagePath: importPath, Name: selector.Sel.Name, Kind: "function"}
	return ctor, proof.constructors[ctor] != nil
}

func (proof testProofs) proveServerFactory(f *ast.FuncDecl) (serverProof, bool) {
	params, ok := testingParameters(proof.file, f, 1)
	results := f.Type.Results
	if !ok || results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 ||
		!selectorPointer(proof.file, ast.Unparen(results.List[0].Type), "net/http/httptest", "Server") {
		return serverProof{}, false
	}
	statements := f.Body.List
	if len(statements) == 0 {
		return serverProof{}, false
	}
	ret, ok := statements[len(statements)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return serverProof{}, false
	}
	statements = statements[:len(statements)-1]
	testing := params[0].identifier.Obj
	if len(statements) != 0 && testHelperMarker(statements[0], testing) {
		statements = statements[1:]
	}
	if len(statements) == 0 {
		if call := plainTestCall(ret.Results[0]); call != nil {
			return proof.serveOnConstructor(call)
		}
		return serverProof{}, false
	}
	server, call := shortTestBinding(statements[0], 1)
	if call == nil || !localIdent(ret.Results[0], server) || len(statements) > 2 {
		return serverProof{}, false
	}
	if len(statements) == 2 && !testCleanupMarker(statements[1], testing, server) {
		return serverProof{}, false
	}
	return proof.serveOnConstructor(call)
}

func testHelperMarker(statement ast.Stmt, testing *ast.Object) bool {
	call := testObjectCall(statement, testing, "Helper")
	return call != nil && len(call.Args) == 0
}

func testCleanupMarker(statement ast.Stmt, testing, server *ast.Object) bool {
	call := testObjectCall(statement, testing, "Cleanup")
	if call == nil || len(call.Args) != 1 {
		return false
	}
	close, ok := ast.Unparen(call.Args[0]).(*ast.SelectorExpr)
	return ok && close.Sel.Name == "Close" && localIdent(close.X, server)
}

func testObjectCall(statement ast.Stmt, object *ast.Object, member string) *ast.CallExpr {
	expr, ok := statement.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	call := plainTestCall(expr.X)
	if call == nil {
		return nil
	}
	method, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || method.Sel.Name != member || !localIdent(method.X, object) {
		return nil
	}
	return call
}

type testURL struct {
	server   *ast.Object
	path     string
	symbolic bool
}

func (target testURL) shape() string {
	if target.symbolic {
		return "symbolic_local_suffix"
	}
	return "literal_path"
}

func lexicalTestURL(file *parsedFile, expr ast.Expr) (testURL, bool) {
	terms := make([]ast.Expr, 0, 3)
	if !testURLTerms(expr, &terms) || len(terms) < 2 {
		return testURL{}, false
	}
	url, ok := terms[0].(*ast.SelectorExpr)
	if !ok || url.Sel.Name != "URL" {
		return testURL{}, false
	}
	server, ok := ast.Unparen(url.X).(*ast.Ident)
	if !ok || server.Obj == nil {
		return testURL{}, false
	}
	path, ok := stringLiteral(terms[1])
	if !ok {
		return testURL{}, false
	}
	symbolic := len(terms) == 3
	if symbolic {
		if tail, ok := stringLiteral(terms[2]); ok {
			path, symbolic = path+tail, false
		} else if !strings.HasSuffix(path, "/") || !testURLLocalTerm(file.AST.Scope, terms[2]) {
			return testURL{}, false
		}
	}
	if !validMuxPath(path) || strings.Contains(path, "//") {
		return testURL{}, false
	}
	return testURL{server: server.Obj, path: path, symbolic: symbolic}, true
}

func testURLTerms(expr ast.Expr, terms *[]ast.Expr) bool {
	expr = ast.Unparen(expr)
	if add, ok := expr.(*ast.BinaryExpr); ok && add.Op == token.ADD {
		return testURLTerms(add.X, terms) && testURLTerms(add.Y, terms)
	}
	if len(*terms) == 3 {
		return false
	}
	*terms = append(*terms, expr)
	return true
}

func testURLLocalTerm(packageScope *ast.Scope, expr ast.Expr) bool {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		expr = ast.Unparen(sel.X)
	}
	name, ok := expr.(*ast.Ident)
	// The parser binds same-file package variables as ast.Var too. Compare
	// objects, not names, so a local shadow remains a lexical suffix.
	return ok && name.Obj != nil && name.Obj.Kind == ast.Var && packageScope.Lookup(name.Name) != name.Obj
}

type testMethodKey struct{ pattern, method string }

type testRouteLookup struct {
	patterns map[string]int
	methods  map[testMethodKey]int
}

func indexTestRoutes(routes []Route, registrations []routeRegistration) map[Symbol]*testRouteLookup {
	result := make(map[Symbol]*testRouteLookup)
	for _, route := range routes {
		ctor := route.Constructor
		if ctor.Kind != "function" || ctor.Receiver != "" {
			continue
		}
		if result[ctor] == nil {
			result[ctor] = &testRouteLookup{
				patterns: make(map[string]int), methods: make(map[testMethodKey]int),
			}
		}
		result[ctor].methods[testMethodKey{route.MuxPattern, route.Method}]++
	}
	for _, registration := range registrations {
		if lookup := result[registration.Constructor]; lookup != nil {
			lookup.patterns[registration.MuxPattern]++
		}
	}
	return result
}

func (lookup *testRouteLookup) match(method string, target testURL) (string, bool) {
	if lookup == nil {
		return "", false
	}
	best := ""
	for pattern := range lookup.patterns {
		if target.symbolic && strings.HasPrefix(pattern, target.path) && pattern != target.path {
			return "", false
		}
		exact := !target.symbolic && pattern == target.path
		prefix := strings.HasSuffix(pattern, "/") && strings.HasPrefix(target.path, pattern)
		if (exact || prefix) && len(pattern) > len(best) {
			best = pattern
		}
	}
	return best, best != "" && lookup.patterns[best] == 1 && lookup.methods[testMethodKey{best, method}] == 1
}
