package golexicalhttp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"forgeos/forge-core/internal/gopackagegraph"
)

const (
	maxASTSourceBytes = 512 << 10
	maxASTTokenCount  = 32_768
	maxASTNesting     = 96
)

type parsedFile struct {
	Path, ContentSHA256, PackagePath string
	AST                              *ast.File
	Tokens                           *token.File
	imports                          map[string]string
}

func parseSource(moduleDirectory, modulePath string, source SourceFile) (*parsedFile, error) {
	pkg, err := lexicalPackage(moduleDirectory, modulePath, source.Path)
	if err != nil {
		return nil, err
	}
	if !gopackagegraph.IsCanonicalImportPath(pkg) {
		return nil, fmt.Errorf("%q: selected package has no canonical import path", source.Path)
	}
	if err := preflightAST(source); err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, source.Path, source.Content, parser.DeclarationErrors)
	if err != nil {
		return nil, fmt.Errorf("parse %q: invalid Go syntax", source.Path)
	}
	imports, err := buildImportAliases(file)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", source.Path, err)
	}
	digest := sha256.Sum256(source.Content)
	return &parsedFile{
		Path: source.Path, ContentSHA256: hex.EncodeToString(digest[:]), PackagePath: pkg,
		AST: file, Tokens: set.File(file.Package), imports: imports,
	}, nil
}

func lexicalPackage(moduleDirectory, modulePath, filename string) (string, error) {
	rel := filename
	if moduleDirectory != "." {
		var ok bool
		rel, ok = strings.CutPrefix(filename, moduleDirectory+"/")
		if !ok {
			return "", fmt.Errorf("source lies outside selected module")
		}
	}
	if modulePath == "" || rel == "" || path.IsAbs(rel) || path.Clean(rel) != rel ||
		rel == ".." || strings.HasPrefix(rel, "../") || !strings.HasSuffix(rel, ".go") {
		return "", fmt.Errorf("not a canonical selected Go path")
	}
	return path.Join(modulePath, path.Dir(rel)), nil
}

func preflightAST(source SourceFile) error {
	if len(source.Content) == 0 || len(source.Content) > maxASTSourceBytes ||
		!utf8.Valid(source.Content) {
		return fmt.Errorf("%q: Go source bytes outside lexical bounds", source.Path)
	}
	var lex scanner.Scanner
	file := token.NewFileSet().AddFile(source.Path, -1, len(source.Content))
	var bad bool
	lex.Init(file, source.Content, func(token.Position, string) { bad = true }, 0)
	depth := 0
	for count := 0; count < maxASTTokenCount; count++ {
		_, tok, _ := lex.Scan()
		switch tok {
		case token.EOF:
			if bad || depth != 0 {
				return fmt.Errorf("%q: invalid Go tokens", source.Path)
			}
			return nil
		case token.LPAREN, token.LBRACE, token.LBRACK:
			depth++
		case token.RPAREN, token.RBRACE, token.RBRACK:
			depth--
		}
		if bad || depth < 0 || depth > maxASTNesting {
			return fmt.Errorf("%q: lexical token or nesting bound", source.Path)
		}
	}
	return fmt.Errorf("%q: lexical token count bound", source.Path)
}

func buildImportAliases(file *ast.File) (map[string]string, error) {
	imports := make(map[string]string)
	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil || !gopackagegraph.IsCanonicalImportPath(importPath) {
			return nil, fmt.Errorf("invalid import path")
		}
		name := path.Base(importPath)
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name == "." {
			return nil, fmt.Errorf("dot imports are outside the lexical binder")
		}
		if name == "_" {
			continue
		}
		if !token.IsIdentifier(name) || imports[name] != "" {
			return nil, fmt.Errorf("ambiguous default or aliased import name")
		}
		imports[name] = importPath
	}
	return imports, nil
}

func (file *parsedFile) selector(expr ast.Expr, importPath, member string) bool {
	selectExpr, ok := expr.(*ast.SelectorExpr)
	if !ok || selectExpr.Sel.Name != member {
		return false
	}
	name, ok := selectExpr.X.(*ast.Ident)
	return ok && name.Obj == nil && file.imports[name.Name] == importPath
}

func (file *parsedFile) evidence(node ast.Node) Evidence {
	return Evidence{
		Path: file.Path, ContentSHA256: file.ContentSHA256,
		StartByte: file.Tokens.Offset(node.Pos()), EndByte: file.Tokens.Offset(node.End()),
	}
}

func localIdent(expr ast.Expr, expected *ast.Object) bool {
	name, ok := expr.(*ast.Ident)
	return ok && expected != nil && name.Obj == expected
}

func stringLiteral(expr ast.Expr) (string, bool) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(lit.Value)
	return value, err == nil
}

var methodConstants = [...]string{
	"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "CONNECT", "OPTIONS", "TRACE",
}

func httpMethod(file *parsedFile, expr ast.Expr) (string, bool) {
	if value, ok := stringLiteral(expr); ok {
		for _, name := range methodConstants {
			if value == name {
				return name, true
			}
		}
	}
	names := [...]string{"Get", "Head", "Post", "Put", "Patch", "Delete", "Connect", "Options", "Trace"}
	for index, name := range names {
		if file.selector(expr, "net/http", "Method"+name) {
			return methodConstants[index], true
		}
	}
	return "", false
}
