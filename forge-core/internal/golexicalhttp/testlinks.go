package golexicalhttp

import (
	"go/ast"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Link only same-file, uniquely bound lexical references. A link does not
// assert that either the test or its HTTP request ran, reached a runtime
// handler, or verified anything.
func linkTests(files []*parsedFile, routes []Route, registrations []routeRegistration) []TestLink {
	index := declarationsByName(files)
	constructors := indexTestRoutes(routes, registrations)
	var links []TestLink
	// Keep an overflow sentinel for Extract rather than partially publishing
	// a capped list, while bounding the work after the first excess row.
	limit := maxTestLinks + 1
	for _, file := range files {
		if !strings.HasSuffix(file.Path, "_test.go") {
			continue
		}
		proof := testProofs{file: file, constructors: constructors}
		links = append(links, linkTestFile(proof, index, limit-len(links))...)
		if len(links) == limit {
			break
		}
	}
	return links
}

type serverProof struct {
	constructor Symbol
	evidence    Evidence
}

type testProofs struct {
	file         *parsedFile
	requests     map[*ast.Object]Evidence
	factories    map[*ast.Object]serverProof
	constructors map[Symbol]*testRouteLookup
}

func linkTestFile(proof testProofs, index declarationIndex, limit int) []TestLink {
	file := proof.file
	proof.requests = make(map[*ast.Object]Evidence)
	proof.factories = make(map[*ast.Object]serverProof)
	var tests []*ast.FuncDecl
	for _, declaration := range file.AST.Decls {
		f, ok := declaration.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Body == nil || f.Name.Obj == nil || f.Type.TypeParams != nil {
			continue
		}
		if !index.unique(file, f.Name.Name) {
			continue
		}
		if isTestFunction(file, f) {
			tests = append(tests, f)
		}
		if isRequestHelper(file, f) {
			proof.requests[f.Name.Obj] = file.evidence(f)
		}
		if factory, ok := proof.proveServerFactory(f); ok {
			proof.factories[f.Name.Obj] = factory
		}
	}
	var links []TestLink
	for _, test := range tests {
		links = append(links, proof.linkTest(test, limit-len(links))...)
		if len(links) == limit {
			break
		}
	}
	return links
}

func isTestFunction(file *parsedFile, f *ast.FuncDecl) bool {
	suffix, ok := strings.CutPrefix(f.Name.Name, "Test")
	first, _ := utf8.DecodeRuneInString(suffix)
	if !ok || unicode.IsLower(first) || f.Type.Results != nil {
		return false
	}
	_, ok = testingParameters(file, f, 1)
	return ok
}

type serverBinding struct {
	serverProof
	position *ast.AssignStmt
	identity *ast.Ident
}

func (proof testProofs) linkTest(test *ast.FuncDecl, limit int) []TestLink {
	testing, _ := testingParameters(proof.file, test, 1)
	testingObject := testing[0].identifier.Obj
	if !stableTestObject(test.Body, testingObject) {
		return nil
	}
	servers := proof.serverBindings(test.Body, testingObject)
	if len(servers) == 0 || len(proof.requests) == 0 {
		return nil
	}
	var links []TestLink
	ast.Inspect(test.Body, func(n ast.Node) bool {
		if _, closure := n.(*ast.FuncLit); closure || len(links) == limit {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		link, ok := proof.linkRequest(call, testingObject, servers)
		if ok {
			link.Test = Symbol{
				PackagePath: proof.file.PackagePath, Name: test.Name.Name, Kind: "test_function",
			}
			link.TestDefinition = proof.file.evidence(test.Name)
			links = append(links, link)
		}
		return true
	})
	return links
}

func (proof testProofs) serverBindings(body *ast.BlockStmt, testing *ast.Object) map[*ast.Object]serverBinding {
	bindings := make(map[*ast.Object]serverBinding)
	for _, statement := range body.List {
		object, initialize := shortTestBinding(statement, 1)
		if object == nil {
			continue
		}
		factory, ok := proof.proveServerCall(initialize, testing)
		if ok {
			declaration := statement.(*ast.AssignStmt)
			bindings[object] = serverBinding{
				serverProof: factory, position: declaration, identity: declaration.Lhs[0].(*ast.Ident),
			}
		}
	}
	auditServerUses(body, bindings)
	return bindings
}

func (proof testProofs) proveServerCall(init *ast.CallExpr, testing *ast.Object) (serverProof, bool) {
	if factory, ok := proof.serveOnConstructor(init); ok {
		return factory, true
	}
	name, ok := ast.Unparen(init.Fun).(*ast.Ident)
	if !ok || len(init.Args) != 1 || !localIdent(init.Args[0], testing) {
		return serverProof{}, false
	}
	factory, ok := proof.factories[name.Obj]
	return factory, ok
}

func (proof testProofs) linkRequest(call *ast.CallExpr, testing *ast.Object,
	servers map[*ast.Object]serverBinding) (TestLink, bool) {
	if call.Ellipsis.IsValid() || len(call.Args) != 4 || !localIdent(call.Args[0], testing) {
		return TestLink{}, false
	}
	requestHelper, ok := proof.helperEvidence(call.Fun)
	if !ok {
		return TestLink{}, false
	}
	method, ok := httpMethod(proof.file, ast.Unparen(call.Args[1]))
	if !ok {
		return TestLink{}, false
	}
	target, ok := lexicalTestURL(proof.file, call.Args[2])
	if !ok {
		return TestLink{}, false
	}
	server, ok := servers[target.server]
	if !ok || server.position.End() > call.Pos() {
		return TestLink{}, false
	}
	pattern, ok := proof.constructors[server.constructor].match(method, target)
	if !ok {
		return TestLink{}, false
	}
	return TestLink{
		Constructor: server.constructor, Method: method, MuxPattern: pattern,
		RequestTargetShape: target.shape(), RequestTargetLiteral: target.path,
		Request: proof.file.evidence(call), TestServer: server.evidence, RequestHelper: requestHelper,
	}, true
}

func (proof testProofs) helperEvidence(expr ast.Expr) (Evidence, bool) {
	name, ok := ast.Unparen(expr).(*ast.Ident)
	if !ok || name.Obj == nil {
		return Evidence{}, false
	}
	evidence, ok := proof.requests[name.Obj]
	return evidence, ok
}
