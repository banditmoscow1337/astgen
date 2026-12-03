package astgen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/token"
	"path/filepath"
	"strings"
)

// Context holds the normalized Go AST and file metadata shared across parsers and generators.
type Context struct {
	InputFile string
	OutputDir string
	BaseName  string
	PkgName   string
	FileSet   *token.FileSet

	Types     []*ast.TypeSpec
	TypeSpecs map[string]*ast.TypeSpec
	TypeDocs  map[string]*ast.CommentGroup
	Imports   []*ast.ImportSpec
	Funcs     map[string]*ast.FuncDecl
}

// NewContext creates an empty generation context for inputFile.
func NewContext(inputFile string) *Context {
	return &Context{
		InputFile: inputFile,
		OutputDir: filepath.Dir(inputFile),
		BaseName:  strings.TrimSuffix(filepath.Base(inputFile), filepath.Ext(inputFile)),
		TypeSpecs: make(map[string]*ast.TypeSpec),
		TypeDocs:  make(map[string]*ast.CommentGroup),
		Funcs:     make(map[string]*ast.FuncDecl),
	}
}

// RebuildIndex synchronizes TypeSpecs from Types.
func (c *Context) RebuildIndex() {
	if c.TypeSpecs == nil {
		c.TypeSpecs = make(map[string]*ast.TypeSpec, len(c.Types))
	} else {
		clear(c.TypeSpecs)
	}
	for _, ts := range c.Types {
		if ts != nil && ts.Name != nil {
			c.TypeSpecs[ts.Name.Name] = ts
		}
	}
}

// Derive returns a shallow-cloned Context extended with synthetic TypeSpecs
// (for example, WAL wrappers or previous-version migration structs) without
// mutating the original Context.
func (c *Context) Derive(extraTypes ...*ast.TypeSpec) *Context {
	next := &Context{
		InputFile: c.InputFile,
		OutputDir: c.OutputDir,
		BaseName:  c.BaseName,
		PkgName:   c.PkgName,
		FileSet:   c.FileSet,
		Types:     make([]*ast.TypeSpec, 0, len(c.Types)+len(extraTypes)),
		TypeSpecs: make(map[string]*ast.TypeSpec, len(c.Types)+len(extraTypes)),
		TypeDocs:  make(map[string]*ast.CommentGroup, len(c.TypeDocs)),
		Imports:   append([]*ast.ImportSpec(nil), c.Imports...),
		Funcs:     make(map[string]*ast.FuncDecl, len(c.Funcs)),
	}
	for k, v := range c.TypeDocs {
		next.TypeDocs[k] = v
	}
	for k, v := range c.Funcs {
		next.Funcs[k] = v
	}
	for _, ts := range c.Types {
		next.Types = append(next.Types, ts)
		if ts != nil && ts.Name != nil {
			next.TypeSpecs[ts.Name.Name] = ts
		}
	}
	for _, ts := range extraTypes {
		if ts == nil || ts.Name == nil {
			continue
		}
		if _, exists := next.TypeSpecs[ts.Name.Name]; !exists {
			next.Types = append(next.Types, ts)
		}
		next.TypeSpecs[ts.Name.Name] = ts
	}
	return next
}

// ExprToString formats an AST expression back to Go source syntax.
func (c *Context) ExprToString(expr ast.Expr) string {
	if expr == nil {
		return ""
	}
	var b bytes.Buffer
	if err := format.Node(&b, token.NewFileSet(), expr); err != nil {
		return ""
	}
	return b.String()
}

// Problem formats an error with source position when available.
func (c *Context) Problem(pos token.Pos, pattern string, args ...any) error {
	loc := c.InputFile
	if c.FileSet != nil && pos.IsValid() {
		loc = c.FileSet.Position(pos).String()
	}
	return fmt.Errorf("%s: %s", loc, fmt.Sprintf(pattern, args...))
}

// OrderedTypes returns Types topologically ordered so referenced types precede
// their dependents (preserving declaration order when independent).
func (c *Context) OrderedTypes() []*ast.TypeSpec {
	if len(c.TypeSpecs) == 0 && len(c.Types) > 0 {
		c.RebuildIndex()
	}
	ordered := make([]*ast.TypeSpec, 0, len(c.Types))
	visited := make(map[string]bool, len(c.Types))
	var visit func(*ast.TypeSpec)
	visit = func(ts *ast.TypeSpec) {
		if ts == nil || ts.Name == nil || visited[ts.Name.Name] {
			return
		}
		visited[ts.Name.Name] = true
		ast.Inspect(ts.Type, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if dep, yes := c.TypeSpecs[id.Name]; yes {
					visit(dep)
				}
			}
			return true
		})
		ordered = append(ordered, ts)
	}
	for _, ts := range c.Types {
		visit(ts)
	}
	return ordered
}
