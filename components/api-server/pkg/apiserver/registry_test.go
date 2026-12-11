package apiserver

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const frameworkServerImport = "github.com/openshift-online/rh-trex-ai/components/api-server/pkg/server"

// The production server is built by this package, not by the framework's
// NewDefaultAPIServer, so a middleware registered with the framework's
// pkg/server RegisterPreAuthMiddleware never runs. The framework keeps that
// registry unexported, so check the source instead: no production file in
// this module may register there. Use apiserver.RegisterPreAuthMiddleware.
func TestNoProductionCodeUsesTheFrameworkPreAuthRegistry(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		checked++
		names := map[string]bool{}
		for _, imp := range file.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil || p != frameworkServerImport {
				continue
			}
			name := "server"
			if imp.Name != nil {
				name = imp.Name.Name
			}
			names[name] = true
		}
		if len(names) == 0 {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "RegisterPreAuthMiddleware" {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && names[x.Name] {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("%s:%d registers with the framework's pkg/server RegisterPreAuthMiddleware, which the HyperShell server ignores; use apiserver.RegisterPreAuthMiddleware",
					rel, fset.Position(sel.Pos()).Line)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked == 0 {
		t.Fatalf("no Go files found under %s", root)
	}
}
