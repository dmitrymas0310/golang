package ledger_test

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

// Проверяем production-код. Интеграционные тесты и testutil играют роль
// внешнего слоя сборки и могут импортировать инфраструктуру для подготовки БД.
func TestArchitectureDependencies(t *testing.T) {
	rules := []struct {
		name, dir    string
		allowedLocal []string
		sql, http    bool
	}{
		{"domain", "internal/domain", []string{"ledger/internal/domain"}, false, false},
		{"service", "internal/service", []string{"ledger/internal/domain", "ledger/internal/service"}, false, false},
		{"repository", "internal/repository", []string{"ledger/internal/domain", "ledger/internal/repository"}, true, false},
		{"gateway", "../gateway", []string{"gateway"}, false, true},
	}
	for _, rule := range rules {
		t.Run(rule.name, func(t *testing.T) {
			walkProductionGo(t, rule.dir, func(path string, file *ast.File) {
				for _, spec := range file.Imports {
					importPath, err := strconv.Unquote(spec.Path.Value)
					if err != nil {
						t.Fatal(err)
					}
					allowed := true
					if moduleImport(importPath, "ledger") || moduleImport(importPath, "gateway") {
						allowed = rule.name == "gateway" && importPath == "ledger"
						for _, prefix := range rule.allowedLocal {
							allowed = allowed || moduleImport(importPath, prefix)
						}
					}
					if !rule.sql && storageImport(importPath) {
						allowed = false
					}
					if !rule.http && moduleImport(importPath, "net/http") {
						allowed = false
					}
					if !allowed {
						t.Errorf("%s: %s layer must not import %s", path, rule.name, importPath)
					}
				}
				if rule.name == "gateway" {
					checkGatewayFacade(t, path, file)
				}
			})
		})
	}
	t.Run("ledger never imports gateway", func(t *testing.T) {
		walkProductionGo(t, ".", func(path string, file *ast.File) {
			for _, spec := range file.Imports {
				importPath, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				if moduleImport(importPath, "gateway") {
					t.Errorf("%s: Ledger must not depend on Gateway", path)
				}
			}
		})
	})
}

func moduleImport(path, prefix string) bool {
	return path == prefix || strings.HasPrefix(path, prefix+"/")
}

func storageImport(path string) bool {
	for _, prefix := range []string{"database/sql", "github.com/jackc/pgx", "github.com/redis/go-redis"} {
		if moduleImport(path, prefix) {
			return true
		}
	}
	return false
}

func checkGatewayFacade(t *testing.T, path string, file *ast.File) {
	t.Helper()
	alias := ""
	for _, spec := range file.Imports {
		if spec.Path.Value != `"ledger"` {
			continue
		}
		alias = "ledger"
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		if alias == "." {
			t.Errorf("%s: dot import hides Ledger dependencies", path)
			return
		}
	}
	if alias == "" {
		return
	}
	// Gateway использует только фабрику, интерфейс, типы данных и ошибки.
	allowed := map[string]bool{
		"Open": true, "Service": true,
		"Budget": true, "Transaction": true, "ReportSummary": true,
		"BulkImportResult": true, "BulkImportError": true,
		"DefaultImportWorkers": true, "MaxImportWorkers": true,
		"ErrValidation": true, "ErrBudgetExceeded": true, "ErrInvalidReportRange": true,
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		qualifier, ok := selector.X.(*ast.Ident)
		if ok && qualifier.Name == alias && !allowed[selector.Sel.Name] {
			t.Errorf("%s: Gateway must not access ledger.%s", path, selector.Sel.Name)
		}
		return true
	})
}

func walkProductionGo(t *testing.T, dir string, check func(string, *ast.File)) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == "testutil" || entry.Name() == "vendor" || strings.HasPrefix(entry.Name(), ".") && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		check(path, file)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
