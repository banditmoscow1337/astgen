package astgen

import (
	"fmt"
	"go/ast"
	"reflect"
	"strconv"
	"strings"
)

// Tag represents parsed options for a single generator namespace on a struct field.
type Tag struct {
	Found   bool
	Raw     string
	Flags   map[string]bool
	Options map[string]string
}

// Ignored reports whether the field is excluded via "-" or "ignore".
func (t Tag) Ignored() bool {
	if !t.Found {
		return false
	}
	return t.Flags["-"] || t.Flags["ignore"]
}

// Has reports whether a boolean flag is set in the tag.
func (t Tag) Has(flag string) bool {
	if !t.Found {
		return false
	}
	return t.Flags[flag]
}

// Get returns the value of a key=value option in the tag.
func (t Tag) Get(key string) (string, bool) {
	if !t.Found {
		return "", false
	}
	v, ok := t.Options[key]
	return v, ok
}

// FieldTag parses struct tag `namespace:"..."` on field and also merges
// fallback directives from `//namespace:...` comments (preserving compatibility
// with comment-based directives such as //benc:ignore and non-Go parsers).
func FieldTag(field *ast.Field, namespace string) Tag {
	tag := Tag{
		Flags:   make(map[string]bool),
		Options: make(map[string]string),
	}
	if field == nil || namespace == "" {
		return tag
	}

	if field.Tag != nil {
		if unquoted, err := strconv.Unquote(field.Tag.Value); err == nil {
			if raw, ok := reflect.StructTag(unquoted).Lookup(namespace); ok {
				tag.Found = true
				tag.Raw = raw
				parseTagItems(raw, &tag)
			}
		}
	}

	prefix := "//" + namespace + ":"
	checkGroup := func(cg *ast.CommentGroup) {
		if cg == nil {
			return
		}
		for _, cm := range cg.List {
			text := strings.TrimSpace(cm.Text)
			if idx := strings.Index(text, prefix); idx >= 0 {
				rest := strings.TrimSpace(text[idx+len(prefix):])
				if rest == "" {
					continue
				}
				tag.Found = true
				if tag.Raw == "" {
					tag.Raw = rest
				}
				parseTagItems(rest, &tag)
			}
		}
	}
	checkGroup(field.Doc)
	checkGroup(field.Comment)

	return tag
}

func parseTagItems(raw string, tag *Tag) {
	for _, part := range strings.Split(raw, ",") {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		if k, v, hasEq := strings.Cut(item, "="); hasEq {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k != "" {
				tag.Options[k] = v
			}
		} else {
			tag.Flags[item] = true
		}
	}
}

// TypeDirectives extracts `//namespace:key=value` or `//namespace:flag` comments
// attached to a type declaration.
func (c *Context) TypeDirectives(typeName, namespace string) map[string]string {
	out := make(map[string]string)
	cg := c.TypeDocs[typeName]
	if cg == nil || namespace == "" {
		return out
	}
	prefix := "//" + namespace + ":"
	for _, cm := range cg.List {
		text := strings.TrimSpace(cm.Text)
		if !strings.HasPrefix(text, prefix) {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(text, prefix))
		if rest == "" {
			continue
		}
		if k, v, hasEq := strings.Cut(rest, "="); hasEq {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		} else {
			out[rest] = "true"
		}
	}
	return out
}

// MigrateSpec describes a field migration function declared via `migrate=[vN:]FuncName`.
type MigrateSpec struct {
	FromVersion int    // 0 means previous schema version (currentVersion - 1)
	FuncName    string // Name of the conversion function in the same package
}

// ParseMigrate parses values like "NameToInt64" or "v1:NameToInt64".
func ParseMigrate(raw string) (MigrateSpec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return MigrateSpec{}, fmt.Errorf("empty migrate directive")
	}
	if left, right, hasColon := strings.Cut(raw, ":"); hasColon {
		left = strings.TrimSpace(left)
		right = strings.TrimSpace(right)
		if !strings.HasPrefix(left, "v") || right == "" {
			return MigrateSpec{}, fmt.Errorf("invalid migrate directive %q: expected [vN:]FuncName", raw)
		}
		v, err := strconv.Atoi(strings.TrimPrefix(left, "v"))
		if err != nil || v < 1 {
			return MigrateSpec{}, fmt.Errorf("invalid migrate version in %q", raw)
		}
		return MigrateSpec{FromVersion: v, FuncName: right}, nil
	}
	return MigrateSpec{FuncName: raw}, nil
}

// ResolvedMigrator contains validated AST details for a field conversion function.
type ResolvedMigrator struct {
	Spec       MigrateSpec
	OldType    ast.Expr
	NewType    ast.Expr
	ReturnsErr bool
}

// ResolveMigrator looks up spec.FuncName in ctx.Funcs and validates that it matches
// either `func(OldType) NewType` or `func(OldType) (NewType, error)` where NewType
// equals field.Type.
func (c *Context) ResolveMigrator(field *ast.Field, spec MigrateSpec) (*ResolvedMigrator, error) {
	if field == nil {
		return nil, fmt.Errorf("nil field")
	}
	fn, ok := c.Funcs[spec.FuncName]
	if !ok {
		return nil, c.Problem(field.Pos(), "migration function %q not found in package %s", spec.FuncName, c.PkgName)
	}
	if fn.Type == nil || fn.Type.Params == nil {
		return nil, c.Problem(fn.Pos(), "migration function %q must accept exactly 1 parameter", spec.FuncName)
	}

	var paramTypes []ast.Expr
	for _, p := range fn.Type.Params.List {
		count := len(p.Names)
		if count == 0 {
			count = 1
		}
		for range count {
			paramTypes = append(paramTypes, p.Type)
		}
	}
	if len(paramTypes) != 1 {
		return nil, c.Problem(fn.Pos(), "migration function %q must accept exactly 1 parameter, got %d", spec.FuncName, len(paramTypes))
	}

	var resultTypes []ast.Expr
	if fn.Type.Results != nil {
		for _, r := range fn.Type.Results.List {
			count := len(r.Names)
			if count == 0 {
				count = 1
			}
			for range count {
				resultTypes = append(resultTypes, r.Type)
			}
		}
	}
	if len(resultTypes) != 1 && len(resultTypes) != 2 {
		return nil, c.Problem(fn.Pos(), "migration function %q must return (T) or (T, error), got %d results", spec.FuncName, len(resultTypes))
	}

	returnsErr := false
	if len(resultTypes) == 2 {
		if c.ExprToString(resultTypes[1]) != "error" {
			return nil, c.Problem(fn.Pos(), "migration function %q second return value must be error, got %s", spec.FuncName, c.ExprToString(resultTypes[1]))
		}
		returnsErr = true
	}

	wantType := c.ExprToString(field.Type)
	gotType := c.ExprToString(resultTypes[0])
	if gotType != wantType {
		return nil, c.Problem(fn.Pos(), "migration function %q returns %s, want field type %s", spec.FuncName, gotType, wantType)
	}

	return &ResolvedMigrator{
		Spec:       spec,
		OldType:    paramTypes[0],
		NewType:    resultTypes[0],
		ReturnsErr: returnsErr,
	}, nil
}
