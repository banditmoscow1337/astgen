package astgen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Output buffers generated files in memory before flushing them to disk.
// Identical duplicate emissions (for example when TypeScript delegates to the
// JavaScript generator in the same run) are allowed; conflicting content for
// the same filename returns an error.
type Output struct {
	files map[string][]byte
}

// NewOutput creates an empty in-memory Output buffer.
func NewOutput() *Output {
	return &Output{files: make(map[string][]byte)}
}

// Emit stores file contents under a relative filename.
func (o *Output) Emit(filename string, data []byte) error {
	clean := filepath.Clean(filename)
	if clean == "." || clean == "" || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
		return fmt.Errorf("invalid output filename %q", filename)
	}
	copied := append([]byte(nil), data...)
	if prev, exists := o.files[clean]; exists {
		if bytes.Equal(prev, copied) {
			return nil
		}
		return fmt.Errorf("output filename collision for %q with differing content", clean)
	}
	o.files[clean] = copied
	return nil
}

// Files returns a copy of all emitted files keyed by relative filename.
func (o *Output) Files() map[string][]byte {
	out := make(map[string][]byte, len(o.files))
	for k, v := range o.files {
		out[k] = append([]byte(nil), v...)
	}
	return out
}

// Flush writes all emitted files into dir in deterministic filename order.
func (o *Output) Flush(dir string) error {
	names := make([]string, 0, len(o.files))
	for name := range o.files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(full, o.files[name], 0644); err != nil {
			return err
		}
	}
	return nil
}

// DefaultFilename builds `<base>_<suffix>.<ext>` while normalizing leading
// underscores/dots on suffix and ext.
func DefaultFilename(baseName, suffix, ext string) string {
	return baseName + "_" + strings.TrimPrefix(suffix, "_") + "." + strings.TrimPrefix(ext, ".")
}
