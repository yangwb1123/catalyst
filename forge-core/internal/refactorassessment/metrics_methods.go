package refactorassessment

import (
	"go/ast"
	"go/token"
	"sort"
)

func receiverMethods(file *ast.File, receiver *ast.Object, slots []dependencySlot, tokens *token.File) ([]methodFact, error) {
	fields := make(map[string]struct{}, len(slots))
	for _, slot := range slots {
		fields[slot.Name] = struct{}{}
	}
	methods := make([]methodFact, 0)
	seen := make(map[string]struct{})
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name == "_" || fn.Recv == nil {
			continue
		}
		if len(fn.Recv.List) != 1 {
			return nil, nil
		}
		recv := fn.Recv.List[0]
		base := metricReceiverRoot(recv.Type)
		if base == nil {
			// A receiver defined across files or through an unsupported alias
			// could belong to the selected type. Do not publish an undercount.
			return nil, nil
		}
		if base != receiver {
			continue
		}
		if len(methods) >= maxMetricMethods {
			return nil, errMetricBounds
		}
		if _, exists := seen[fn.Name.Name]; exists || fn.Body == nil || len(recv.Names) > 1 {
			return nil, nil
		}
		var obj *ast.Object
		if len(recv.Names) == 1 && recv.Names[0].Name != "_" {
			obj = recv.Names[0].Obj
		}
		methods = append(methods, observeMetricMethod(fn, obj, fields, tokens))
		seen[fn.Name.Name] = struct{}{}
	}
	sort.Slice(methods, func(i, j int) bool { return methods[i].Name < methods[j].Name })
	return methods, nil
}

func metricReceiverRoot(expr ast.Expr) *ast.Object {
	seen := make(map[*ast.Object]struct{})
	pointer := false
	for len(seen) < maxMetricNesting {
		expr = ast.Unparen(expr)
		if ptr, ok := expr.(*ast.StarExpr); ok && !pointer {
			pointer = true
			expr = ast.Unparen(ptr.X)
		}
		name, instantiated := metricReceiverIdent(expr)
		if name == nil || name.Obj == nil || name.Obj.Kind != ast.Typ {
			return nil
		}
		spec, ok := name.Obj.Decl.(*ast.TypeSpec)
		if !ok {
			return nil
		}
		if !spec.Assign.IsValid() {
			if (spec.TypeParams != nil) != instantiated {
				return nil
			}
			return name.Obj
		}
		if _, duplicate := seen[name.Obj]; duplicate || instantiated || spec.TypeParams != nil {
			return nil
		}
		seen[name.Obj] = struct{}{}
		expr = spec.Type
	}
	return nil
}

func metricReceiverIdent(expr ast.Expr) (*ast.Ident, bool) {
	switch n := expr.(type) {
	case *ast.IndexExpr:
		name, _ := ast.Unparen(n.X).(*ast.Ident)
		return name, true
	case *ast.IndexListExpr:
		name, _ := ast.Unparen(n.X).(*ast.Ident)
		return name, true
	default:
		name, _ := expr.(*ast.Ident)
		return name, false
	}
}

func observeMetricMethod(fn *ast.FuncDecl, obj *ast.Object, fields map[string]struct{}, tokens *token.File) methodFact {
	uses := make(map[string]struct{})
	branches := 0
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if sel, ok := node.(*ast.SelectorExpr); ok && directlyBoundMetricReceiver(sel.X, obj) {
			if _, found := fields[sel.Sel.Name]; found {
				uses[sel.Sel.Name] = struct{}{}
			}
		}
		if branchingMetricNode(node) {
			branches++
		}
		return true
	})
	return methodFact{
		BranchCountProxy: branches, Definition: metricSpan(tokens, fn),
		Dependencies: sortedMetricNames(uses), Name: fn.Name.Name,
	}
}

func directlyBoundMetricReceiver(expr ast.Expr, obj *ast.Object) bool {
	expr = ast.Unparen(expr)
	if pointer, ok := expr.(*ast.StarExpr); ok {
		expr = ast.Unparen(pointer.X)
	}
	return boundMetricIdent(expr, obj)
}

// Count syntactic branch/control nodes, including lexically nested function
// literals. This is not a control-flow graph or a cyclomatic complexity score.
func branchingMetricNode(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
		return true
	case *ast.CaseClause:
		return len(n.List) != 0
	case *ast.CommClause:
		return n.Comm != nil
	case *ast.BinaryExpr:
		return n.Op == token.LAND || n.Op == token.LOR
	default:
		return false
	}
}

// This co-use proxy counts pairs with a shared direct constructor-slot read or
// write. It is neither behavioral cohesion nor a measure of historical change.
func (metrics *metricsEvidence) measureMethodProxies() {
	count := len(metrics.Methods)
	metrics.MethodPairCount = count * (count - 1) / 2
	for i, method := range metrics.Methods {
		metrics.BranchCountProxy += method.BranchCountProxy
		for _, other := range metrics.Methods[i+1:] {
			if sharedMetricDependency(method.Dependencies, other.Dependencies) {
				metrics.SharedDependencyPairCount++
			}
		}
	}
}

func sharedMetricDependency(left, right []string) bool {
	for i, j := 0, 0; i < len(left) && j < len(right); {
		switch {
		case left[i] == right[j]:
			return true
		case left[i] < right[j]:
			i++
		default:
			j++
		}
	}
	return false
}
