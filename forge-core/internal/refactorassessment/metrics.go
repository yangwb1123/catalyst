package refactorassessment

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"sort"
	"strconv"
	"unicode/utf8"
)

const (
	maxMetricSourceBytes = maxSourceBytes
	maxMetricTokens      = 32_768
	maxMetricNesting     = 96
	maxMetricMethods     = 128
	maxMetricSlots       = 64
	maxMetricImports     = 128
	maxMetricImportBytes = 1024
)

var (
	errMetricSyntax = errors.New("invalid Go syntax in selected source")
	errMetricBounds = errors.New("selected Go source exceeds lexical metric bounds")
)

type metricsEvidence struct {
	BranchCountProxy          int              `json:"branch_count_proxy"`
	ConstructorDefinition     sourceSpan       `json:"constructor_definition"`
	ConstructorSlots          []dependencySlot `json:"constructor_slots"`
	ImportPaths               []string         `json:"import_paths"`
	MethodPairCount           int              `json:"method_pair_count"`
	Methods                   []methodFact     `json:"methods"`
	PhysicalLines             int              `json:"physical_lines"`
	ReceiverDefinition        sourceSpan       `json:"receiver_definition"`
	SharedDependencyPairCount int              `json:"shared_dependency_pair_count"`
}

type dependencySlot struct {
	Definition sourceSpan `json:"definition"`
	Name       string     `json:"name"`
	Type       string     `json:"type"`
}

type methodFact struct {
	BranchCountProxy int        `json:"branch_count_proxy"`
	Definition       sourceSpan `json:"definition"`
	Dependencies     []string   `json:"dependencies"`
	Name             string     `json:"name"`
}

// projectMetrics observes a single source file. Unsupported constructor or
// receiver shapes do not yield partial metrics, and no type checking is done.
func projectMetrics(raw []byte, selector Selector) (*metricsEvidence, error) {
	if err := preflightMetrics(raw); err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "selected.go", raw, parser.DeclarationErrors)
	if err != nil {
		return nil, errMetricSyntax
	}
	tokens := set.File(file.Package)
	receiver, structure := selectedReceiver(file, selector.Receiver)
	constructor := selectedConstructor(file, selector.Constructor)
	if structure == nil || constructor == nil {
		return nil, nil
	}
	literal := directConstructor(constructor, receiver)
	if literal == nil {
		return nil, nil
	}
	slots, err := constructorSlots(constructor, literal, structure, tokens)
	if err != nil || slots == nil {
		return nil, err
	}
	methods, err := receiverMethods(file, receiver, slots, tokens)
	if err != nil || methods == nil {
		return nil, err
	}
	imports, err := metricImports(file)
	if err != nil {
		return nil, err
	}
	metrics := &metricsEvidence{
		ConstructorDefinition: metricSpan(tokens, constructor), ConstructorSlots: slots,
		ImportPaths: imports, Methods: methods, PhysicalLines: physicalMetricLines(raw),
		ReceiverDefinition: metricSpan(tokens, receiver.Decl.(*ast.TypeSpec)),
	}
	metrics.measureMethodProxies()
	return metrics, nil
}

func preflightMetrics(raw []byte) error {
	if len(raw) > maxMetricSourceBytes {
		return errMetricBounds
	}
	if !utf8.Valid(raw) {
		return errMetricSyntax
	}
	var lex scanner.Scanner
	bad := false
	file := token.NewFileSet().AddFile("selected.go", -1, len(raw))
	lex.Init(file, raw, func(token.Position, string) { bad = true }, 0)
	depth := 0
	for count := 0; count < maxMetricTokens; count++ {
		_, tok, _ := lex.Scan()
		if bad {
			return errMetricSyntax
		}
		switch tok {
		case token.EOF:
			if depth != 0 {
				return errMetricSyntax
			}
			return nil
		case token.LPAREN, token.LBRACE, token.LBRACK:
			depth++
		case token.RPAREN, token.RBRACE, token.RBRACK:
			depth--
		}
		if depth > maxMetricNesting {
			return errMetricBounds
		}
		if depth < 0 {
			return errMetricSyntax
		}
	}
	return errMetricBounds
}

func metricSpan(tokens *token.File, node ast.Node) sourceSpan {
	return sourceSpan{StartByte: tokens.Offset(node.Pos()), EndByte: tokens.Offset(node.End())}
}

func physicalMetricLines(raw []byte) int {
	lines := bytes.Count(raw, []byte{'\n'})
	if len(raw) != 0 && raw[len(raw)-1] != '\n' {
		lines++
	}
	return lines
}

func metricImports(file *ast.File) ([]string, error) {
	if len(file.Imports) > maxMetricImports {
		return nil, errMetricBounds
	}
	paths := make(map[string]struct{}, len(file.Imports))
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if len(importPath) > maxMetricImportBytes {
			return nil, errMetricBounds
		}
		if err != nil || importPath == "" || !safeAuthoredOrImportedText(importPath) {
			return nil, errMetricSyntax
		}
		paths[importPath] = struct{}{}
	}
	return sortedMetricNames(paths), nil
}

func sortedMetricNames(names map[string]struct{}) []string {
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	return sorted
}
