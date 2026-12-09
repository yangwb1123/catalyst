package golexicalhttp

import (
	"fmt"
	"go/ast"
	"sort"
)

type methodKey struct {
	object *ast.Object
	name   string
}

type methodTarget struct {
	receiver string
	field    *ast.Field
}

func lexicalCalls(file *parsedFile, index declarationIndex, params []parameter,
	branch *ast.CaseClause, maximum int) ([]CallRef, error) {
	declarations := interfaceMethods(file, index, params)
	calls := make([]CallRef, 0)
	overflow := false
	for _, stmt := range branch.Body {
		ast.Inspect(stmt, func(node ast.Node) bool {
			if overflow {
				return false
			}
			switch current := node.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				call, ok := resolveCall(file, index, current, declarations)
				if ok {
					if len(calls) == maximum {
						overflow = true
						return false
					}
					calls = append(calls, call)
				}
			}
			return true
		})
		if overflow {
			return nil, fmt.Errorf("call-reference budget exhausted while scanning a method case")
		}
	}
	sort.Slice(calls, func(i, j int) bool { return calls[i].Use.StartByte < calls[j].Use.StartByte })
	return calls, nil
}

func interfaceMethods(file *parsedFile, index declarationIndex,
	params []parameter) map[methodKey]methodTarget {
	result := make(map[methodKey]methodTarget)
	for _, param := range params {
		name, ok := param.typ.(*ast.Ident)
		if !ok || name.Obj == nil || !index.unique(file, name.Name) {
			continue
		}
		decl, ok := name.Obj.Decl.(*ast.TypeSpec)
		if !ok || decl.Assign.IsValid() || decl.TypeParams != nil {
			continue
		}
		iface, ok := decl.Type.(*ast.InterfaceType)
		if !ok {
			continue
		}
		for _, field := range iface.Methods.List {
			if len(field.Names) != 1 || field.Names[0].Name == "_" {
				continue
			}
			method := methodKey{param.identifier.Obj, field.Names[0].Name}
			if _, repeated := result[method]; repeated {
				result[method] = methodTarget{}
				continue
			}
			result[method] = methodTarget{name.Name, field}
		}
	}
	return result
}

func resolveCall(file *parsedFile, index declarationIndex, node *ast.CallExpr,
	iface map[methodKey]methodTarget) (CallRef, bool) {
	if fn := index.function(file, node.Fun); fn != nil {
		return CallRef{
			Declaration: functionSymbol(file, fn),
			Use:         file.evidence(node), Definition: file.evidence(fn.Name),
		}, true
	}
	selector, ok := node.Fun.(*ast.SelectorExpr)
	if !ok {
		return CallRef{}, false
	}
	name, ok := selector.X.(*ast.Ident)
	if !ok {
		return CallRef{}, false
	}
	target := iface[methodKey{name.Obj, selector.Sel.Name}]
	if target.field == nil {
		return CallRef{}, false
	}
	return CallRef{
		Declaration: Symbol{
			PackagePath: file.PackagePath, Kind: "interface_method",
			Name: selector.Sel.Name, Receiver: target.receiver,
		},
		Use: file.evidence(node), Definition: file.evidence(target.field),
	}, true
}
