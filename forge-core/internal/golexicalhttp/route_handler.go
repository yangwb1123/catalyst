package golexicalhttp

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
)

type methodProof struct {
	method string
	source Evidence
	calls  []CallRef
}

type methodCase struct {
	method string
	clause *ast.CaseClause
}

type routeScanner struct {
	index                    declarationIndex
	methods                  map[*ast.FuncDecl][]methodProof
	patternsLeft, routesLeft int
	callRefsLeft             int
}

func (scan *routeScanner) scanConstructor(file *parsedFile, fn *ast.FuncDecl) (
	[]Route, []routeRegistration, error,
) {
	registered := registrationsFor(file, scan.index, fn)
	if len(registered) != 0 && !validConstructorSelector(file.PackagePath, fn.Name.Name) {
		return nil, nil, fmt.Errorf("lexical route constructor exceeds selector bounds")
	}
	if len(registered) > scan.patternsLeft {
		return nil, nil, fmt.Errorf("literal registrations exceed lexical graph bound")
	}
	scan.patternsLeft -= len(registered)
	var result []Route
	var registrations []routeRegistration
	constructor := functionSymbol(file, fn)
	for _, item := range registered {
		handler := functionSymbol(file, item.handler)
		registrations = append(registrations, routeRegistration{
			Constructor: constructor, Handler: handler,
			MuxPattern: item.pattern, Source: item.source,
		})
		proofs, err := scan.proofsFor(file, item.handler)
		if err != nil {
			return nil, nil, err
		}
		if len(proofs) > scan.routesLeft {
			return nil, nil, fmt.Errorf("method routes exceed lexical graph bound")
		}
		scan.routesLeft -= len(proofs)
		for _, method := range proofs {
			if len(method.calls) > scan.callRefsLeft {
				return nil, nil, fmt.Errorf("method call references exceed lexical graph bound")
			}
			scan.callRefsLeft -= len(method.calls)
			result = append(result, Route{
				Constructor: constructor, Handler: handler,
				ConstructorDefinition: file.evidence(fn.Name),
				HandlerDefinition:     file.evidence(item.handler.Name),
				Method:                method.method, MuxPattern: item.pattern,
				Registration: item.source, Branch: method.source, Calls: method.calls,
			})
		}
	}
	return result, registrations, nil
}

func (scan *routeScanner) proofsFor(file *parsedFile, handler *ast.FuncDecl) ([]methodProof, error) {
	if proofs, cached := scan.methods[handler]; cached {
		return proofs, nil
	}
	params, ok := httpHandlerParams(file, handler.Type)
	if !ok {
		return nil, nil
	}
	cases := collectMethodCases(file, methodDispatch(handler.Body, params[1].identifier.Obj))
	if len(cases) > scan.routesLeft {
		return nil, fmt.Errorf("method routes exceed lexical graph bound")
	}
	proofs := make([]methodProof, 0, len(cases))
	clauseCalls := make(map[*ast.CaseClause][]CallRef)
	remaining := scan.callRefsLeft
	for _, item := range cases {
		calls, cached := clauseCalls[item.clause]
		if !cached {
			var err error
			calls, err = lexicalCalls(file, scan.index, params[2:], item.clause, remaining)
			if err != nil {
				return nil, err
			}
			clauseCalls[item.clause] = calls
		}
		if len(calls) > remaining {
			return nil, fmt.Errorf("method call references exceed lexical graph bound")
		}
		remaining -= len(calls)
		proofs = append(proofs, methodProof{item.method, file.evidence(item.clause), calls})
	}
	scan.methods[handler] = proofs
	return proofs, nil
}

func collectMethodCases(file *parsedFile, dispatch *ast.SwitchStmt) []methodCase {
	if dispatch == nil {
		return nil
	}
	seen := make(map[string]bool)
	var result []methodCase
	for _, item := range dispatch.Body.List {
		clause := item.(*ast.CaseClause)
		if containsFallthrough(clause) {
			return nil
		}
		for _, value := range clause.List {
			method, known := httpMethod(file, value)
			if !known || seen[method] {
				return nil
			}
			seen[method] = true
			result = append(result, methodCase{method, clause})
		}
	}
	return result
}

func containsFallthrough(clause *ast.CaseClause) bool {
	found := false
	ast.Inspect(clause, func(node ast.Node) bool {
		branch, ok := node.(*ast.BranchStmt)
		found = found || ok && branch.Tok == token.FALLTHROUGH
		return !found
	})
	return found
}

func methodDispatch(body *ast.BlockStmt, request *ast.Object) *ast.SwitchStmt {
	var result *ast.SwitchStmt
	for _, stmt := range body.List {
		if candidate, ok := stmt.(*ast.SwitchStmt); ok && requestMethod(candidate.Tag, request) {
			if candidate.Init != nil || result != nil {
				return nil
			}
			result = candidate
			continue
		}
		if result == nil {
			if _, returned := stmt.(*ast.ReturnStmt); returned {
				return nil
			}
			if writesBinding(stmt, request) || !readsOnlyRequestFields(stmt, request) {
				return nil
			}
		}
	}
	return result
}

func readsOnlyRequestFields(node ast.Node, request *ast.Object) bool {
	safe := true
	ast.Inspect(node, func(current ast.Node) bool {
		if !safe {
			return false
		}
		if selectExpr, ok := current.(*ast.SelectorExpr); ok && readsRequestString(selectExpr, request) {
			return false
		}
		if id, ok := current.(*ast.Ident); ok && id.Obj == request {
			safe = false
		}
		return safe
	})
	return safe
}

func readsRequestString(expr *ast.SelectorExpr, request *ast.Object) bool {
	if requestMethod(expr, request) {
		return true
	}
	url, ok := expr.X.(*ast.SelectorExpr)
	if !ok || url.Sel.Name != "URL" || !localIdent(url.X, request) {
		return false
	}
	switch expr.Sel.Name {
	case "Path", "RawPath", "RawQuery", "Scheme", "Host", "Fragment":
		return true
	}
	return false
}

func requestMethod(expr ast.Expr, request *ast.Object) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Method" && localIdent(sel.X, request)
}

func writesBinding(node ast.Node, request *ast.Object) bool {
	found := false
	ast.Inspect(node, func(current ast.Node) bool {
		if found {
			return false
		}
		switch item := current.(type) {
		case *ast.AssignStmt:
			found = slices.ContainsFunc(item.Lhs, func(expr ast.Expr) bool {
				return basedOnBinding(expr, request)
			})
		case *ast.IncDecStmt:
			found = basedOnBinding(item.X, request)
		case *ast.RangeStmt:
			found = basedOnBinding(item.Key, request) || basedOnBinding(item.Value, request)
		case *ast.UnaryExpr:
			found = item.Op == token.AND && basedOnBinding(item.X, request)
		}
		return !found
	})
	return found
}

func basedOnBinding(expr ast.Expr, object *ast.Object) bool {
	for {
		switch item := expr.(type) {
		case *ast.Ident:
			return object != nil && item.Obj == object
		case *ast.SelectorExpr:
			expr = item.X
		case *ast.StarExpr:
			expr = item.X
		case *ast.IndexExpr:
			expr = item.X
		case *ast.ParenExpr:
			expr = item.X
		default:
			return false
		}
	}
}
