package astgen_test

import (
	"go/ast"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/banditmoscow1337/astgen"
)

const sampleModel = `package models

import (
	"strconv"
	"time"
)

//ggdb:persist=wal,snapshot
//ggdb:version=2
type Passport struct {
	Name       int64     ` + "`ggdb:\"index,migrate=NameToInt64\" json:\"name\"`" + `
	Number     string    ` + "`ggdb:\"unique\"`" + `
	Photo      []byte
	CreatedAt  time.Time ` + "`ggdb:\"range,readonly\"`" + `
	CachedHash []byte    ` + "`ggdb:\"-\" benc:\"-\"`" + `
	LegacySkip string    //benc:ignore
}

func NameToInt64(old string) (int64, error) {
	return strconv.ParseInt(old, 10, 64)
}

func BadMigrator(old string) float64 {
	return 0
}
`

func TestGoParserTagsDirectivesAndMigrator(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "passport.go")
	if err := os.WriteFile(path, []byte(sampleModel), 0644); err != nil {
		t.Fatal(err)
	}

	ctx := astgen.NewContext(path)
	if err := (astgen.GoParser{}).Parse(ctx); err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if ctx.PkgName != "models" {
		t.Fatalf("PkgName = %q, want models", ctx.PkgName)
	}
	if len(ctx.Types) != 1 {
		t.Fatalf("len(Types) = %d, want 1", len(ctx.Types))
	}

	dirs := ctx.TypeDirectives("Passport", "ggdb")
	if dirs["persist"] != "wal,snapshot" || dirs["version"] != "2" {
		t.Fatalf("TypeDirectives = %v, want persist=wal,snapshot and version=2", dirs)
	}

	st := ctx.Types[0].Type.(*ast.StructType)
	nameField := st.Fields.List[0]
	ggdbTag := astgen.FieldTag(nameField, "ggdb")
	if !ggdbTag.Has("index") {
		t.Fatalf("expected index flag on Name")
	}
	migRaw, ok := ggdbTag.Get("migrate")
	if !ok || migRaw != "NameToInt64" {
		t.Fatalf("migrate option = %q (%v), want NameToInt64", migRaw, ok)
	}

	spec, err := astgen.ParseMigrate(migRaw)
	if err != nil {
		t.Fatalf("ParseMigrate failed: %v", err)
	}
	resolved, err := ctx.ResolveMigrator(nameField, spec)
	if err != nil {
		t.Fatalf("ResolveMigrator failed: %v", err)
	}
	if ctx.ExprToString(resolved.OldType) != "string" || !resolved.ReturnsErr {
		t.Fatalf("resolved migrator = (%s, err=%v), want (string, err=true)", ctx.ExprToString(resolved.OldType), resolved.ReturnsErr)
	}

	badSpec, _ := astgen.ParseMigrate("v1:BadMigrator")
	if badSpec.FromVersion != 1 {
		t.Fatalf("FromVersion = %d, want 1", badSpec.FromVersion)
	}
	if _, err := ctx.ResolveMigrator(nameField, badSpec); err == nil {
		t.Fatalf("expected error for mismatched return type in BadMigrator")
	}

	cachedField := st.Fields.List[4]
	if !astgen.FieldTag(cachedField, "ggdb").Ignored() || !astgen.FieldTag(cachedField, "benc").Ignored() {
		t.Fatalf("expected CachedHash to be ignored by both ggdb and benc")
	}

	legacyField := st.Fields.List[5]
	if !astgen.FieldTag(legacyField, "benc").Ignored() {
		t.Fatalf("expected //benc:ignore comment fallback to be recognized")
	}
}

func TestDeriveAndOutputCollision(t *testing.T) {
	ctx := astgen.NewContext("passport.go")
	synth := &ast.TypeSpec{
		Name: ast.NewIdent("passportV1"),
		Type: &ast.StructType{Fields: &ast.FieldList{}},
	}
	derived := ctx.Derive(synth)
	if len(ctx.Types) != 0 {
		t.Fatalf("original context mutated: len=%d", len(ctx.Types))
	}
	if _, ok := derived.TypeSpecs["passportV1"]; !ok {
		t.Fatalf("derived context missing synthetic type")
	}

	out := astgen.NewOutput()
	if err := out.Emit("a.go", []byte("package a\n")); err != nil {
		t.Fatal(err)
	}
	// Identical re-emission is allowed (e.g. ts delegating to js).
	if err := out.Emit("a.go", []byte("package a\n")); err != nil {
		t.Fatalf("identical emit failed: %v", err)
	}
	// Conflicting content must fail.
	if err := out.Emit("a.go", []byte("package b\n")); err == nil || !strings.Contains(err.Error(), "collision") {
		t.Fatalf("expected collision error, got %v", err)
	}
}

type stubGen struct {
	name      string
	valErr    error
	genCalled bool
}

func (s *stubGen) Name() string                  { return s.name }
func (s *stubGen) Validate(*astgen.Context) error { return s.valErr }
func (s *stubGen) Generate(_ *astgen.Context, out *astgen.Output) error {
	s.genCalled = true
	return out.Emit(s.name+".txt", []byte(s.name))
}

func TestPipelineFailFastValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "m.go")
	if err := os.WriteFile(path, []byte("package m\ntype A struct { X int }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	g1 := &stubGen{name: "first"}
	g2 := &stubGen{name: "second", valErr: os.ErrInvalid}
	p := astgen.Pipeline{
		Parsers:    []astgen.Parser{astgen.GoParser{}},
		Generators: []astgen.Generator{g1, g2},
	}
	if err := p.Run(path); err == nil {
		t.Fatalf("expected validation error")
	}
	if g1.genCalled {
		t.Fatalf("first generator should not run when second fails validation")
	}
}
