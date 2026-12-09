package golexicalhttp

import (
	"go/ast"
	"go/token"
)

type parameter struct {
	identifier *ast.Ident
	typ        ast.Expr
}

func namedParameters(fields *ast.FieldList) []parameter {
	if fields == nil {
		return nil
	}
	result := make([]parameter, 0, fields.NumFields())
	for _, field := range fields.List {
		if len(field.Names) == 0 {
			return nil
		}
		for _, name := range field.Names {
			if name.Obj == nil || name.Name == "_" {
				return nil
			}
			result = append(result, parameter{name, field.Type})
		}
	}
	return result
}

func methodOf(call *ast.CallExpr, object *ast.Object, method string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == method && localIdent(sel.X, object)
}

func expressionCall(stmt ast.Stmt) *ast.CallExpr {
	if expr, ok := stmt.(*ast.ExprStmt); ok {
		call, _ := expr.X.(*ast.CallExpr)
		return call
	}
	return nil
}

func newLocalCall(stmt ast.Stmt) (*ast.Object, *ast.CallExpr) {
	assign, ok := stmt.(*ast.AssignStmt)
	if !ok || assign.Tok != token.DEFINE || len(assign.Lhs) != 1 || len(assign.Rhs) != 1 {
		return nil, nil
	}
	name, ok := assign.Lhs[0].(*ast.Ident)
	call, callOK := assign.Rhs[0].(*ast.CallExpr)
	if !ok || !callOK || name.Obj == nil || name.Obj.Decl != assign {
		return nil, nil
	}
	return name.Obj, call
}

func singleReturn(body *ast.BlockStmt) ast.Expr {
	if body == nil || len(body.List) != 1 {
		return nil
	}
	return returnedExpression(body.List[0])
}

func returnedExpression(stmt ast.Stmt) ast.Expr {
	if ret, ok := stmt.(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
		return ret.Results[0]
	}
	return nil
}

func selectorPointer(file *parsedFile, expr ast.Expr, importPath, member string) bool {
	star, ok := expr.(*ast.StarExpr)
	return ok && file.selector(star.X, importPath, member)
}

func functionSymbol(file *parsedFile, fn *ast.FuncDecl) Symbol {
	return Symbol{PackagePath: file.PackagePath, Name: fn.Name.Name, Kind: "function"}
}

type namedDeclaration struct {
	importPath, packageName, name string
}

type declarationIndex map[namedDeclaration]int

func declarationKey(file *parsedFile, name string) namedDeclaration {
	return namedDeclaration{file.PackagePath, file.AST.Name.Name, name}
}

func declarationsByName(files []*parsedFile) declarationIndex {
	index := make(declarationIndex)
	for _, file := range files {
		for name := range file.AST.Scope.Objects {
			index[declarationKey(file, name)]++
		}
	}
	return index
}

func (index declarationIndex) unique(file *parsedFile, name string) bool {
	return index[declarationKey(file, name)] == 1
}

func (index declarationIndex) function(file *parsedFile, expr ast.Expr) *ast.FuncDecl {
	name, ok := expr.(*ast.Ident)
	if !ok || name.Obj == nil || !index.unique(file, name.Name) {
		return nil
	}
	decl, ok := name.Obj.Decl.(*ast.FuncDecl)
	if !ok || decl.Recv != nil || decl.Body == nil || decl.Type.TypeParams != nil {
		return nil
	}
	return decl
}

func namedParameterReference(expr ast.Expr, parameters []parameter) bool {
	for _, param := range parameters {
		if localIdent(expr, param.identifier.Obj) {
			return true
		}
	}
	return false
}
