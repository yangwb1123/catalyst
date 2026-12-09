package ordertransitionlexical

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
)

const (
	maxTransitionASTBytes = 512 << 10
	maxTransitionStates   = 64
)

type transitionASTBinding struct {
	decl ast.Decl
	spec ast.Spec
}

// parseTransitionRule reads a single Go source preimage. Unsupported syntax
// publishes no partial rule; observation of this grammar is not typechecking,
// build selection, or execution of a package.
func parseTransitionRule(raw []byte, sel Selector) (*machineRule, error) {
	if len(raw) > maxTransitionASTBytes {
		return nil, nil
	}
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "selected.go", raw, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("parse selected Go transition source: %w", err)
	}
	if len(file.Imports) != 0 {
		return nil, nil
	}
	bindings := transitionFileBindings(file)
	if bindings == nil || transitionBuiltinShadowed(bindings) {
		return nil, nil
	}
	return matchTransitionRule(files.File(file.Pos()), file, bindings, sel), nil
}

func matchTransitionRule(file *token.File, parsed *ast.File, bindings map[string]transitionASTBinding, sel Selector) *machineRule {
	status, ok := bindings[sel.StatusType].spec.(*ast.TypeSpec)
	if !ok || !transitionNamedType(status) || !isTransitionIdent(status.Type, "string") {
		return nil
	}
	aggregate, ok := bindings[sel.AggregateType].spec.(*ast.TypeSpec)
	if !ok || !transitionNamedType(aggregate) {
		return nil
	}
	field := transitionStateField(aggregate, sel)
	fn, ok := bindings[sel.Function].decl.(*ast.FuncDecl)
	if field == nil || !ok || !matchesTransitionSignature(fn, sel.StatusType) {
		return nil
	}
	states, byConstant, ok := collectTransitionStates(file, parsed, sel.StatusType)
	if !ok {
		return nil
	}
	transitions, deny, ok := collectTransitionCases(file, fn, byConstant)
	if !ok {
		return nil
	}
	return &machineRule{
		AggregateDefinition: transitionNodeSpan(file, aggregate.Name), FunctionDefinition: transitionNodeSpan(file, fn.Name),
		StateFieldDefinition: transitionNodeSpan(file, field), DefaultDeny: deny,
		States: states, Transitions: transitions,
	}
}

func transitionBuiltinShadowed(bindings map[string]transitionASTBinding) bool {
	for _, name := range []string{"bool", "false", "string"} {
		if _, shadowed := bindings[name]; shadowed {
			return true
		}
	}
	return false
}

func isTransitionIdent(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func transitionNodeSpan(file *token.File, node ast.Node) sourceSpan {
	// Offset uses physical file positions, not //line-adjusted positions.
	return sourceSpan{StartByte: file.Offset(node.Pos()), EndByte: file.Offset(node.End())}
}

func matchesTransitionSignature(fn *ast.FuncDecl, status string) bool {
	shape := fn.Type
	if fn.Recv != nil || fn.Body == nil || shape.TypeParams != nil || shape.Results == nil || len(shape.Results.List) != 1 {
		return false
	}
	result := shape.Results.List[0]
	if len(result.Names) != 0 || !isTransitionIdent(result.Type, "bool") {
		return false
	}
	var args []string
	for _, field := range shape.Params.List {
		if !isTransitionIdent(field.Type, status) || len(field.Names) == 0 {
			return false
		}
		for _, name := range field.Names {
			args = append(args, name.Name)
		}
	}
	return slices.Equal(args, []string{"current", "requested"})
}

func collectTransitionCases(file *token.File, fn *ast.FuncDecl, constants map[string]stateFact) ([]transitionFact, sourceSpan, bool) {
	if len(fn.Body.List) != 1 {
		return nil, sourceSpan{}, false
	}
	statement, ok := fn.Body.List[0].(*ast.SwitchStmt)
	if !ok || statement.Init != nil || !isTransitionIdent(statement.Tag, "current") ||
		len(statement.Body.List) < 2 || len(statement.Body.List) > len(constants)+1 {
		return nil, sourceSpan{}, false
	}
	cases := statement.Body.List
	denial, ok := cases[len(cases)-1].(*ast.CaseClause)
	if !ok || len(denial.List) != 0 || !isTransitionIdent(transitionCaseResult(denial), "false") {
		return nil, sourceSpan{}, false
	}
	var transitions []transitionFact
	seen := make(map[string]bool)
	for _, branch := range cases[:len(cases)-1] {
		fact, ok := matchTransitionCase(file, branch, constants)
		if !ok || seen[fact.From] {
			return nil, sourceSpan{}, false
		}
		seen[fact.From] = true
		transitions = append(transitions, fact)
	}
	slices.SortFunc(transitions, func(a, b transitionFact) int { return cmp.Compare(a.From, b.From) })
	return transitions, transitionNodeSpan(file, transitionCaseResult(denial)), true
}

func matchTransitionCase(file *token.File, branch ast.Stmt, constants map[string]stateFact) (transitionFact, bool) {
	clause, ok := branch.(*ast.CaseClause)
	if !ok || len(clause.List) != 1 {
		return transitionFact{}, false
	}
	from, ok := clause.List[0].(*ast.Ident)
	if !ok {
		return transitionFact{}, false
	}
	comparison, ok := transitionCaseResult(clause).(*ast.BinaryExpr)
	if !ok || comparison.Op != token.EQL || !isTransitionIdent(comparison.X, "requested") {
		return transitionFact{}, false
	}
	to, ok := comparison.Y.(*ast.Ident)
	if !ok {
		return transitionFact{}, false
	}
	fromFact, hasFrom := constants[from.Name]
	toFact, hasTo := constants[to.Name]
	if !hasFrom || !hasTo {
		return transitionFact{}, false
	}
	return transitionFact{From: fromFact.Value, FromUse: transitionNodeSpan(file, from),
		ReturnExpression: transitionNodeSpan(file, comparison), To: toFact.Value, ToUse: transitionNodeSpan(file, to)}, true
}

func transitionCaseResult(clause *ast.CaseClause) ast.Expr {
	if len(clause.Body) != 1 {
		return nil
	}
	statement, ok := clause.Body[0].(*ast.ReturnStmt)
	if !ok || len(statement.Results) != 1 {
		return nil
	}
	return statement.Results[0]
}
