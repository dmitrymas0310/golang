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
		{"grpc transport", "internal/transport/grpc", []string{"ledger/internal/domain", "ledger/internal/service", "ledger/ledger/v1"}, false, false},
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
						allowed = false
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
