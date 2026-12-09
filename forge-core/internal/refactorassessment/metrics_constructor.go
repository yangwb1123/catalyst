package refactorassessment

import (
	"go/ast"
	"go/token"
	"sort"
)

type metricParameter struct {
	name *ast.Ident
	typ  *ast.Ident
}

func selectedReceiver(file *ast.File, name string) (*ast.Object, *ast.StructType) {
	obj := file.Scope.Lookup(name)
	if obj == nil || obj.Kind != ast.Typ {
		return nil, nil
	}
	spec, ok := obj.Decl.(*ast.TypeSpec)
	if !ok || spec.Assign.IsValid() || spec.TypeParams != nil {
		return nil, nil
	}
	structure, _ := spec.Type.(*ast.StructType)
	return obj, structure
}

func selectedConstructor(file *ast.File, name string) *ast.FuncDecl {
	obj := file.Scope.Lookup(name)
	if obj == nil || obj.Kind != ast.Fun {
		return nil
	}
	decl, ok := obj.Decl.(*ast.FuncDecl)
	if !ok || decl.Recv != nil || decl.Type.TypeParams != nil {
		return nil
	}
	return decl
}

func directConstructor(fn *ast.FuncDecl, receiver *ast.Object) *ast.CompositeLit {
	results := fn.Type.Results
	if results == nil || len(results.List) != 1 || len(results.List[0].Names) != 0 {
		return nil
	}
	ptr, ok := results.List[0].Type.(*ast.StarExpr)
	if !ok || !boundMetricIdent(ptr.X, receiver) || fn.Body == nil || len(fn.Body.List) != 1 {
		return nil
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return nil
	}
	addr, ok := ret.Results[0].(*ast.UnaryExpr)
	if !ok || addr.Op != token.AND {
		return nil
	}
	literal, ok := addr.X.(*ast.CompositeLit)
	if !ok || !boundMetricIdent(literal.Type, receiver) {
		return nil
	}
	return literal
}

func constructorSlots(fn *ast.FuncDecl, literal *ast.CompositeLit, structure *ast.StructType, tokens *token.File) ([]dependencySlot, error) {
	if fn.Type.Params.NumFields() > maxMetricSlots || len(literal.Elts) > maxMetricSlots {
		return nil, errMetricBounds
	}
	params := metricParameters(fn.Type.Params)
	fields := metricReceiverFields(structure)
	if params == nil || fields == nil || len(params) != len(literal.Elts) {
		return nil, nil
	}
	slots := make([]dependencySlot, 0, len(params))
	for _, elt := range literal.Elts {
		pair, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return nil, nil
		}
		key, ok := pair.Key.(*ast.Ident)
		if !ok {
			return nil, nil
		}
		param, ok := params[key.Name]
		if !ok || !sameMetricNamedType(fields[key.Name], param.typ) || !boundMetricIdent(pair.Value, param.name.Obj) {
			return nil, nil
		}
		delete(params, key.Name)
		slots = append(slots, dependencySlot{
			Definition: metricSpan(tokens, pair), Name: key.Name, Type: param.typ.Name,
		})
	}
	sort.Slice(slots, func(i, j int) bool { return slots[i].Name < slots[j].Name })
	return slots, nil
}

func metricParameters(fields *ast.FieldList) map[string]metricParameter {
	params := make(map[string]metricParameter, fields.NumFields())
	for _, field := range fields.List {
		typ, ok := field.Type.(*ast.Ident)
		if !ok || len(field.Names) == 0 {
			return nil
		}
		for _, ident := range field.Names {
			if ident.Name == "_" || ident.Obj == nil || params[ident.Name].name != nil {
				return nil
			}
			params[ident.Name] = metricParameter{name: ident, typ: typ}
		}
	}
	return params
}

func metricReceiverFields(structure *ast.StructType) map[string]*ast.Ident {
	fields := make(map[string]*ast.Ident)
	for _, field := range structure.Fields.List {
		typ, _ := field.Type.(*ast.Ident)
		for _, ident := range field.Names {
			if ident.Name == "_" {
				continue
			}
			if _, exists := fields[ident.Name]; exists {
				return nil
			}
			fields[ident.Name] = typ
		}
	}
	return fields
}

func sameMetricNamedType(field, param *ast.Ident) bool {
	return field != nil && field.Name == param.Name && field.Obj == param.Obj &&
		(field.Obj == nil || field.Obj.Kind == ast.Typ)
}

func boundMetricIdent(expr ast.Expr, obj *ast.Object) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && obj != nil && ident.Obj == obj
}
