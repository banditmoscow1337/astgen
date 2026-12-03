package goemit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/banditmoscow1337/astgen"
	"github.com/banditmoscow1337/astgen/goemit"
)

type demoSpec struct{}

func (demoSpec) Name() string                      { return "demo" }
func (demoSpec) Suffix() string                    { return "demo" }
func (demoSpec) Validate(*astgen.Context) error    { return nil }
func (demoSpec) Imports(*astgen.Context) []goemit.Import {
	return []goemit.Import{{Path: "fmt"}}
}
func (demoSpec) GenerateBody(ctx *astgen.Context, w *goemit.Writer) error {
	for _, ts := range ctx.Types {
		w.Printf("func (%s) DemoName() string { return fmt.Sprintf(%q) }\n", ts.Name.Name, ts.Name.Name)
	}
	return nil
}
func (demoSpec) TestImports(*astgen.Context) []goemit.Import {
	return []goemit.Import{{Path: "testing"}}
}
func (demoSpec) GenerateGeneralTest(_ *astgen.Context, w *goemit.Writer) error {
	w.Printf("func TestDemoGeneral(t *testing.T) {}\n")
	return nil
}
func (demoSpec) GenerateAdditionalTests(_ *astgen.Context, w *goemit.Writer) error {
	w.Printf("func TestDemoExtra(t *testing.T) {}\n")
	return nil
}
func (demoSpec) GenerateBenchmarks(_ *astgen.Context, w *goemit.Writer) error {
	w.Printf("func BenchmarkDemo(b *testing.B) {}\n")
	return nil
}

func TestGoEmitAdapter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "item.go")
	if err := os.WriteFile(path, []byte("package sample\ntype Item struct { ID int64 }\n"), 0644); err != nil {
		t.Fatal(err)
	}

	p := astgen.Pipeline{
		Parsers:    []astgen.Parser{astgen.GoParser{}},
		Generators: []astgen.Generator{goemit.New(demoSpec{})},
		WithTests:  true,
	}
	ctx := astgen.NewContext(path)
	if err := p.Parse(ctx); err != nil {
		t.Fatal(err)
	}
	out, err := p.Execute(ctx)
	if err != nil {
		t.Fatal(err)
	}

	files := out.Files()
	body := string(files["item_demo.go"])
	if !strings.Contains(body, "func (Item) DemoName() string") {
		t.Fatalf("unexpected generated body:\n%s", body)
	}
	tests := string(files["item_demo_test.go"])
	for _, want := range []string{"TestDemoGeneral", "TestDemoExtra", "BenchmarkDemo"} {
		if !strings.Contains(tests, want) {
			t.Fatalf("missing %s in generated tests:\n%s", want, tests)
		}
	}
}
