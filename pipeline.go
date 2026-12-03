package astgen

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Generator is the core contract implemented by every code generator in a Pipeline.
type Generator interface {
	Name() string
	Validate(ctx *Context) error
	Generate(ctx *Context, out *Output) error
}

// TestGenerator is an optional interface implemented by generators that also emit tests.
type TestGenerator interface {
	GenerateTests(ctx *Context, out *Output) error
}

// Pipeline parses a single input file into a shared Go AST Context and executes
// a chain of generators against it.
type Pipeline struct {
	Parsers    []Parser
	Generators []Generator
	WithTests  bool
}

// Run parses inputFile, runs all generators in-memory, and flushes the results
// to ctx.OutputDir only if every stage succeeds.
func (p *Pipeline) Run(inputFile string) error {
	ctx := NewContext(inputFile)
	if err := p.Parse(ctx); err != nil {
		return err
	}
	out, err := p.Execute(ctx)
	if err != nil {
		return err
	}
	return out.Flush(ctx.OutputDir)
}

// Parse finds a matching Parser by file extension and populates ctx.
func (p *Pipeline) Parse(ctx *Context) error {
	ext := strings.ToLower(filepath.Ext(ctx.InputFile))
	for _, parser := range p.Parsers {
		for _, candidate := range parser.Extensions() {
			if strings.ToLower(candidate) == ext {
				if err := parser.Parse(ctx); err != nil {
					return err
				}
				ctx.RebuildIndex()
				return nil
			}
		}
	}
	return fmt.Errorf("unsupported input extension %q", ext)
}

// Execute validates and runs all generators against an already-populated Context,
// returning the buffered Output without touching disk.
func (p *Pipeline) Execute(ctx *Context) (*Output, error) {
	ctx.RebuildIndex()

	for _, gen := range p.Generators {
		if err := gen.Validate(ctx); err != nil {
			return nil, fmt.Errorf("%s validation failed: %w", gen.Name(), err)
		}
	}

	out := NewOutput()
	for _, gen := range p.Generators {
		if err := gen.Generate(ctx, out); err != nil {
			return nil, fmt.Errorf("%s generation failed: %w", gen.Name(), err)
		}
		if p.WithTests {
			if tg, ok := gen.(TestGenerator); ok {
				if err := tg.GenerateTests(ctx, out); err != nil {
					return nil, fmt.Errorf("%s test generation failed: %w", gen.Name(), err)
				}
			}
		}
	}

	return out, nil
}
