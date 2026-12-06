package ledger_test

import (
	"go/ast"
	"strconv"
	"testing"
)

// Внутренние слои обслуживают операции с контекстом вызывающего кода.
// Новый Background/TODO здесь незаметно оборвал бы отмену HTTP-запроса.
func TestRequestLayersPreserveContext(t *testing.T) {
	for _, dir := range []string{"internal/service", "internal/repository", "internal/db"} {
		t.Run(dir, func(t *testing.T) {
			walkProductionGo(t, dir, func(path string, file *ast.File) {
				contextName := ""
				for _, spec := range file.Imports {
					importPath, err := strconv.Unquote(spec.Path.Value)
					if err != nil {
						t.Fatal(err)
					}
					if importPath == "context" {
						contextName = "context"
						if spec.Name != nil {
							contextName = spec.Name.Name
						}
						if contextName == "." {
							t.Errorf("%s: dot import hides context creation", path)
						}
					}
				}
				ast.Inspect(file, func(node ast.Node) bool {
					call, ok := node.(*ast.CallExpr)
					if !ok {
						return true
					}
					selector, ok := call.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					qualifier, ok := selector.X.(*ast.Ident)
					if ok && qualifier.Name == contextName && (selector.Sel.Name == "Background" || selector.Sel.Name == "TODO") {
						t.Errorf("%s: derive context from the caller instead of context.%s()", path, selector.Sel.Name)
					}
					return true
				})
			})
		})
	}
}
