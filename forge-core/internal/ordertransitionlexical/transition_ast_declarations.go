package ordertransitionlexical

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
)

func transitionFileBindings(file *ast.File) map[string]transitionASTBinding {
	bindings := make(map[string]transitionASTBinding)
	for _, declaration := range file.Decls {
		switch node := declaration.(type) {
		case *ast.FuncDecl:
			if node.Recv == nil && node.Name.Name != "init" && !addTransitionFileBinding(bindings, node.Name, transitionASTBinding{decl: node}) {
				return nil
			}
		case *ast.GenDecl:
			if !collectTransitionGenDecl(bindings, node) {
				return nil
			}
		}
	}
	return bindings
}

func collectTransitionGenDecl(bindings map[string]transitionASTBinding, decl *ast.GenDecl) bool {
	for _, spec := range decl.Specs {
		entry := transitionASTBinding{decl: decl, spec: spec}
		switch value := spec.(type) {
		case *ast.TypeSpec:
			if !addTransitionFileBinding(bindings, value.Name, entry) {
				return false
			}
		case *ast.ValueSpec:
			for _, name := range value.Names {
				if !addTransitionFileBinding(bindings, name, entry) {
					return false
				}
			}
		}
	}
	return true
}

func addTransitionFileBinding(bindings map[string]transitionASTBinding, name *ast.Ident, value transitionASTBinding) bool {
	if name.Name == "_" {
		return true
	}
	if _, duplicate := bindings[name.Name]; duplicate {
		return false
	}
	bindings[name.Name] = value
	return true
}

func transitionNamedType(spec *ast.TypeSpec) bool {
	return !spec.Assign.IsValid() && spec.TypeParams == nil
}

func transitionStateField(aggregate *ast.TypeSpec, sel Selector) *ast.Ident {
	typeDecl, ok := aggregate.Type.(*ast.StructType)
	if !ok {
		return nil
	}
	var result *ast.Ident
	seen := make(map[string]bool)
	for _, field := range typeDecl.Fields.List {
		if len(field.Names) == 0 {
			return nil
		}
		for _, name := range field.Names {
			if name.Name != "_" && seen[name.Name] {
				return nil
			}
			seen[name.Name] = true
			if name.Name != sel.StateField {
				continue
			}
			if name.Name == "_" || len(field.Names) != 1 || field.Tag != nil || !isTransitionIdent(field.Type, sel.StatusType) {
				return nil
			}
			result = name
		}
	}
	return result
}

func collectTransitionStates(file *token.File, parsed *ast.File, status string) ([]stateFact, map[string]stateFact, bool) {
	byConstant := make(map[string]stateFact)
	values := make(map[string]bool)
	var states []stateFact
	// Inspect each declaration once, not just the name index: a typed blank
	// constant or mixed grouped declaration is not a selectable explicit state.
	for _, node := range parsed.Decls {
		decl, ok := node.(*ast.GenDecl)
		if !ok || decl.Tok != token.CONST {
			continue
		}
		for _, spec := range decl.Specs {
			state := spec.(*ast.ValueSpec)
			if !isTransitionIdent(state.Type, status) {
				continue
			}
			fact, ok := matchTransitionState(file, decl, state)
			if !ok || values[fact.Value] || len(states) >= maxTransitionStates {
				return nil, nil, false
			}
			values[fact.Value] = true
			byConstant[fact.Constant] = fact
			states = append(states, fact)
		}
	}
	slices.SortFunc(states, func(a, b stateFact) int { return cmp.Compare(a.Value, b.Value) })
	return states, byConstant, len(states) >= 2
}

func matchTransitionState(file *token.File, declaration *ast.GenDecl, state *ast.ValueSpec) (stateFact, bool) {
	if declaration.Lparen.IsValid() || len(declaration.Specs) != 1 || len(state.Names) != 1 || len(state.Values) != 1 {
		return stateFact{}, false
	}
	name := state.Names[0]
	if name.Name == "_" || name.Name == "current" || name.Name == "requested" {
		return stateFact{}, false
	}
	literal, ok := state.Values[0].(*ast.BasicLit)
	if !ok || literal.Kind != token.STRING {
		return stateFact{}, false
	}
	value, err := strconv.Unquote(literal.Value)
	if err != nil || !validTransitionLiteral(value) || strconv.Quote(value) != literal.Value {
		return stateFact{}, false
	}
	return stateFact{Constant: name.Name, Definition: transitionNodeSpan(file, name), Literal: transitionNodeSpan(file, literal), Value: value}, true
}

func validTransitionLiteral(value string) bool {
	if len(value) == 0 || len(value) > 64 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}
