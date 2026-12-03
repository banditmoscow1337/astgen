package astgen

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// Parser populates a Context from a source file in a specific language.
type Parser interface {
	Extensions() []string
	Parse(ctx *Context) error
}

// GoParser parses Go source files into astgen.Context.
type GoParser struct {
	// ParsePackageFuncs also collects top-level function declarations from
	// sibling non-test .go files in the same directory (useful for resolving
	// migration helpers referenced in struct tags).
	ParsePackageFuncs bool
	// IncludeAllTypes collects all top-level type declarations (including defined
	// scalar types like `type UserID uint64`). When false, only structs and maps
	// are collected for backwards compatibility with benc.
	IncludeAllTypes bool
}

// Extensions implements Parser.
func (GoParser) Extensions() []string {
	return []string{".go"}
}

// Parse parses ctx.InputFile into ctx.
func (p GoParser) Parse(ctx *Context) error {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, ctx.InputFile, nil, parser.ParseComments)
	if err != nil {
		return err
	}

	ctx.FileSet = fset
	ctx.PkgName = node.Name.Name
	ctx.Imports = append(ctx.Imports[:0], node.Imports...)
	if ctx.TypeSpecs == nil {
		ctx.TypeSpecs = make(map[string]*ast.TypeSpec)
	}
	if ctx.TypeDocs == nil {
		ctx.TypeDocs = make(map[string]*ast.CommentGroup)
	}
	if ctx.Funcs == nil {
		ctx.Funcs = make(map[string]*ast.FuncDecl)
	}

	p.collectFile(ctx, node, true)

	if p.ParsePackageFuncs {
		dir := filepath.Dir(ctx.InputFile)
		base := filepath.Base(ctx.InputFile)
		entries, readErr := os.ReadDir(dir)
		if readErr == nil {
			for _, entry := range entries {
				name := entry.Name()
				if entry.IsDir() || name == base || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
					continue
				}
				sibling, parseErr := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.ParseComments)
				if parseErr != nil || sibling.Name.Name != ctx.PkgName {
					continue
				}
				p.collectFile(ctx, sibling, false)
			}
		}
	}

	return nil
}

func (p GoParser) collectFile(ctx *Context, node *ast.File, collectTypes bool) {
	for _, decl := range node.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if !collectTypes || d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if !p.IncludeAllTypes {
					switch ts.Type.(type) {
					case *ast.StructType, *ast.MapType:
					default:
						continue
					}
				}
				ctx.Types = append(ctx.Types, ts)
				if ts.Name != nil {
					ctx.TypeSpecs[ts.Name.Name] = ts
					if ts.Doc != nil {
						ctx.TypeDocs[ts.Name.Name] = ts.Doc
					} else if d.Doc != nil && len(d.Specs) == 1 {
						ctx.TypeDocs[ts.Name.Name] = d.Doc
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name != nil {
				ctx.Funcs[d.Name.Name] = d
			}
		}
	}
}
