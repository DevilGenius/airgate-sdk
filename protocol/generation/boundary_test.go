package generation

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Keep the shared surface deliberately small. Conversion state must never
// be part of the executor contract, including for callers outside Core.
func TestGenerationPrimitiveSurface(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() {
					continue
				}
				switch d.Name.Name {
				case "HTTPPaths", "OutputLimit", "TokenMeter", "NewSSEReader", "NewMediaSSEReader", "SSEData", "Read":
				default:
					t.Errorf("%s: review new SDK generation operation %s; protocol conversion belongs in Bridge", file, d.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if typ, ok := spec.(*ast.TypeSpec); ok && typ.Name.IsExported() && typ.Name.Name != "SSEReader" {
						t.Errorf("%s: unexpected SDK generation type %s", file, typ.Name)
					}
				}
			}
		}
	}
}
