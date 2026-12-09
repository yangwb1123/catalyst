package golexicalhttp

import (
	"go/ast"
	"path"
	"strings"
)

const httpPackage = "net/http"

type registration struct {
	pattern string
	handler *ast.FuncDecl
	source  Evidence
}

func registrationsFor(file *parsedFile, index declarationIndex, fn *ast.FuncDecl) []registration {
	if !index.unique(file, fn.Name.Name) || fn.Recv != nil || fn.Body == nil ||
		len(fn.Body.List) < 3 || fn.Type.TypeParams != nil ||
		!returnsHTTPHandler(file, fn.Type.Results) {
		return nil
	}
	statements := fn.Body.List
	mux, create := newLocalCall(statements[0])
	if mux == nil || len(create.Args) != 0 || !file.selector(create.Fun, httpPackage, "NewServeMux") ||
		!returnsBoundMux(file, index, returnedExpression(statements[len(statements)-1]), mux) {
		return nil
	}
	params := namedParameters(fn.Type.Params)
	result := make([]registration, 0, len(statements)-2)
	seen := make(map[string]bool)
	for _, statement := range statements[1 : len(statements)-1] {
		call := expressionCall(statement)
		if call == nil {
			return nil
		}
		if direct, ok := parseRegistration(file, index, call, mux, params); ok {
			if seen[direct.pattern] {
				return nil
			}
			seen[direct.pattern] = true
			result = append(result, direct)
			continue
		}
		indirect := registrationHelper(file, index, call, mux, params)
		if len(indirect) == 0 {
			return nil
		}
		for _, registered := range indirect {
			if seen[registered.pattern] {
				return nil
			}
			seen[registered.pattern] = true
		}
		result = append(result, indirect...)
	}
	return result
}

func returnsHTTPHandler(file *parsedFile, results *ast.FieldList) bool {
	return results != nil && len(results.List) == 1 && results.NumFields() == 1 &&
		file.selector(results.List[0].Type, httpPackage, "Handler")
}

func returnsBoundMux(file *parsedFile, index declarationIndex, expr ast.Expr, mux *ast.Object) bool {
	if localIdent(expr, mux) {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || !localIdent(call.Args[0], mux) {
		return false
	}
	wrapper := index.function(file, call.Fun)
	if wrapper == nil || !returnsHTTPHandler(file, wrapper.Type.Results) {
		return false
	}
	params := namedParameters(wrapper.Type.Params)
	if len(params) != 1 || !file.selector(params[0].typ, httpPackage, "Handler") {
		return false
	}
	convert, ok := singleReturn(wrapper.Body).(*ast.CallExpr)
	if !ok || len(convert.Args) != 1 || !file.selector(convert.Fun, httpPackage, "HandlerFunc") {
		return false
	}
	closure, ok := convert.Args[0].(*ast.FuncLit)
	return ok && closureForwardsHTTP(file, closure, params[0].identifier.Obj)
}

func closureForwardsHTTP(file *parsedFile, closure *ast.FuncLit, wrapped *ast.Object) bool {
	params, ok := httpHandlerParams(file, closure.Type)
	body := closure.Body.List
	if !ok || len(params) != 2 || len(body) == 0 {
		return false
	}
	for _, stmt := range body[:len(body)-1] {
		deferred, ok := stmt.(*ast.DeferStmt)
		if !ok || !safeDeferredClosure(deferred.Call, wrapped) {
			return false
		}
	}
	call := expressionCall(body[len(body)-1])
	return call != nil && len(call.Args) == 2 && methodOf(call, wrapped, "ServeHTTP") &&
		localIdent(call.Args[0], params[0].identifier.Obj) &&
		localIdent(call.Args[1], params[1].identifier.Obj)
}

func safeDeferredClosure(call *ast.CallExpr, wrapped *ast.Object) bool {
	function, ok := ast.Unparen(call.Fun).(*ast.FuncLit)
	return ok && len(call.Args) == 0 && function.Type.Params.NumFields() == 0 &&
		function.Type.Results == nil && !referencesBinding(function.Body, wrapped)
}

func referencesBinding(body ast.Node, object *ast.Object) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		identifier, ok := node.(*ast.Ident)
		found = found || ok && identifier.Obj == object
		return !found
	})
	return found
}

func registrationHelper(file *parsedFile, index declarationIndex, call *ast.CallExpr,
	mux *ast.Object, caller []parameter) []registration {
	helper := index.function(file, call.Fun)
	if helper == nil || helper.Type.Results != nil || len(call.Args) == 0 ||
		!localIdent(call.Args[0], mux) {
		return nil
	}
	params := namedParameters(helper.Type.Params)
	if len(params) != len(call.Args) || !selectorPointer(file, params[0].typ, httpPackage, "ServeMux") {
		return nil
	}
	for _, arg := range call.Args[1:] {
		if !namedParameterReference(arg, caller) {
			return nil
		}
	}
	result := make([]registration, 0, len(helper.Body.List))
	for _, stmt := range helper.Body.List {
		method := expressionCall(stmt)
		if method == nil {
			return nil
		}
		record, ok := parseRegistration(file, index, method, params[0].identifier.Obj, params[1:])
		if !ok {
			return nil
		}
		result = append(result, record)
	}
	return result
}

func parseRegistration(file *parsedFile, index declarationIndex, call *ast.CallExpr,
	mux *ast.Object, captures []parameter) (registration, bool) {
	if len(call.Args) != 2 || !methodOf(call, mux, "HandleFunc") {
		return registration{}, false
	}
	pattern, ok := stringLiteral(call.Args[0])
	if !ok || !validMuxPath(pattern) {
		return registration{}, false
	}
	handler := boundRegistrationHandler(file, index, call.Args[1], captures)
	if handler == nil {
		return registration{}, false
	}
	return registration{pattern: pattern, handler: handler, source: file.evidence(call)}, true
}

func validMuxPath(pattern string) bool {
	if !strings.HasPrefix(pattern, "/") || len(pattern) > 512 || strings.Contains(pattern, "//") {
		return false
	}
	core := pattern
	if pattern != "/" {
		core = strings.TrimSuffix(pattern, "/")
	}
	if core == "" || path.Clean(core) != core {
		return false
	}
	for _, c := range core {
		if !(c == '/' || c == '-' || c == '_' || c == '.' || c == '~' ||
			c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}

func boundRegistrationHandler(file *parsedFile, index declarationIndex, expr ast.Expr,
	captures []parameter) *ast.FuncDecl {
	if fn := index.function(file, expr); fn != nil {
		params, ok := httpHandlerParams(file, fn.Type)
		if ok && len(params) == 2 {
			return fn
		}
		return nil
	}
	closure, ok := expr.(*ast.FuncLit)
	if !ok || len(closure.Body.List) != 1 {
		return nil
	}
	params, ok := httpHandlerParams(file, closure.Type)
	call := expressionCall(closure.Body.List[0])
	if !ok || len(params) != 2 || call == nil || len(call.Args) < 2 ||
		!localIdent(call.Args[0], params[0].identifier.Obj) ||
		!localIdent(call.Args[1], params[1].identifier.Obj) {
		return nil
	}
	for _, arg := range call.Args[2:] {
		if !namedParameterReference(arg, captures) {
			return nil
		}
	}
	fn := index.function(file, call.Fun)
	if fn == nil {
		return nil
	}
	targetParams, ok := httpHandlerParams(file, fn.Type)
	if !ok || len(targetParams) != len(call.Args) {
		return nil
	}
	return fn
}

func httpHandlerParams(file *parsedFile, typ *ast.FuncType) ([]parameter, bool) {
	params := namedParameters(typ.Params)
	if len(params) < 2 || typ.Results != nil ||
		!file.selector(params[0].typ, httpPackage, "ResponseWriter") ||
		!selectorPointer(file, params[1].typ, httpPackage, "Request") {
		return nil, false
	}
	return params, true
}
