package policy

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/packages"

	"go.vitalvas.com/yake/internal/config"
)

func boolPtr(v bool) *bool          { return &v }
func intPtr(v int) *int             { return &v }
func float64Ptr(v float64) *float64 { return &v }
func stringPtr(v string) *string    { return &v }
func nonASCIIFixtureWord() string   { return string([]byte{'c', 'a', 'f', 0xc3, 0xa9}) }

const validTestFile = `package test

import "testing"

func TestExample(t *testing.T) {}
`

const testFileWithoutTestingImport = `package test

func TestExample() {}
`

const testFileWithoutFunctions = `package test

import "testing"

var _ = testing.T{}
`

func Test_checkEntryPoints(t *testing.T) {
	t.Run("allows root main.go only", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		assert.NoError(t, err)
	})

	t.Run("allows cmd entry points only", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("cmd/app1", 0755))
		require.NoError(t, os.WriteFile("cmd/app1/main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		assert.NoError(t, err)
	})

	t.Run("allows nested cmd entry points", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("cmd/tools/migrate", 0755))
		require.NoError(t, os.WriteFile("cmd/tools/migrate/main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		assert.NoError(t, err)
	})

	t.Run("allows no main files (library)", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/pkg", 0755))
		require.NoError(t, os.WriteFile("internal/pkg/lib.go", []byte("package pkg\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		assert.NoError(t, err)
	})

	t.Run("rejects both root and cmd entry points", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.MkdirAll("cmd/app1", 0755))
		require.NoError(t, os.WriteFile("cmd/app1/main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "entry point violation")
	})

	t.Run("rejects root and nested cmd entry points", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.MkdirAll("cmd/tools/migrate", 0755))
		require.NoError(t, os.WriteFile("cmd/tools/migrate/main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "entry point violation")
	})

	t.Run("rejects package main in non-main.go file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.WriteFile("version.go", []byte("package main\n\nvar version = \"dev\"\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "version.go")
		assert.Contains(t, err.Error(), "package main only allowed in main.go")
	})

	t.Run("rejects package main in a test file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.WriteFile("main_test.go", []byte("package main\n\nimport \"testing\"\n\nfunc TestMain(t *testing.T) {}\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "main_test.go")
		assert.Contains(t, err.Error(), "package main only allowed in main.go")
	})

	t.Run("rejects package main in cmd non-main.go file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("cmd/app", 0755))
		require.NoError(t, os.WriteFile("cmd/app/main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.WriteFile("cmd/app/config.go", []byte("package main\n\nvar cfg = \"default\"\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "cmd/app/config.go")
		assert.Contains(t, err.Error(), "package main only allowed in main.go")
	})

	t.Run("allows non-main package files alongside main.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/pkg", 0755))
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))
		require.NoError(t, os.WriteFile("internal/pkg/lib.go", []byte("package pkg\n\nvar x = 1\n"), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		assert.NoError(t, err)
	})

	t.Run("rejects extra functions in main.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := "package main\n\nfunc main() {}\n\nfunc helper() {}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(content), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected function 'helper'")
	})

	t.Run("rejects init function in main.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := "package main\n\nfunc init() {}\n\nfunc main() {}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(content), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected function 'init'")
	})

	t.Run("rejects oversized main function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		lines := make([]string, 0, 32)
		lines = append(lines, "package main\n\nfunc main() {")
		for i := range 30 {
			lines = append(lines, fmt.Sprintf("\t_ = %d", i))
		}
		lines = append(lines, "}\n")

		require.NoError(t, os.WriteFile("main.go", []byte(strings.Join(lines, "\n")), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "main() is 30 lines")
	})

	t.Run("rejects extra functions in cmd main.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("cmd/app1", 0755))
		content := "package main\n\nfunc main() {}\n\nfunc run() {}\n"
		require.NoError(t, os.WriteFile("cmd/app1/main.go", []byte(content), 0644))

		err := checkEntryPoints(config.DefaultMaxMainLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "unexpected function 'run'")
		assert.Contains(t, err.Error(), "cmd/app1/main.go")
	})
}

func Test_validateMainFiles(t *testing.T) {
	t.Run("valid minimal main", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")
		require.NoError(t, os.WriteFile(path, []byte("package main\n\nfunc main() {}\n"), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		assert.Empty(t, violations)
	})

	t.Run("rejects helper function", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")
		content := "package main\n\nfunc main() {}\n\nfunc setup() {}\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "unexpected function 'setup'")
	})

	t.Run("rejects init function", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")
		content := "package main\n\nfunc init() {}\n\nfunc main() {}\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "unexpected function 'init'")
	})

	t.Run("rejects main exceeding max lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		lines := make([]string, 0, 32)
		lines = append(lines, "package main\n\nfunc main() {")
		for i := range 30 {
			lines = append(lines, fmt.Sprintf("\t_ = %d", i))
		}
		lines = append(lines, "}\n")

		require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "main() is 30 lines")
		assert.Contains(t, violations[0], fmt.Sprintf("maximum %d", config.DefaultMaxUncoveredFuncLines))
	})

	t.Run("allows main within max lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		lines := make([]string, 0, 22)
		lines = append(lines, "package main\n\nfunc main() {")
		for i := range 20 {
			lines = append(lines, fmt.Sprintf("\t_ = %d", i))
		}
		lines = append(lines, "}\n")

		require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		assert.Empty(t, violations)
	})

	t.Run("reports multiple violations", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")
		content := "package main\n\nfunc init() {}\n\nfunc main() {}\n\nfunc helper() {}\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		assert.Len(t, violations, 2)
	})

	t.Run("reports missing main function", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")
		require.NoError(t, os.WriteFile(path, []byte("package main\n"), 0644))

		violations := validateMainFiles([]string{path}, config.DefaultMaxMainLines)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing main()")
	})

	t.Run("empty paths returns no violations", func(t *testing.T) {
		violations := validateMainFiles(nil, config.DefaultMaxMainLines)

		assert.Empty(t, violations)
	})

}

func Test_checkStdlibWrappers(t *testing.T) {
	t.Run("passes with no wrappers", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "os"

func createFile(name string) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	return f.Close()
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		assert.NoError(t, err)
	})

	t.Run("detects stdlib wrapper", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "os"

func removeFile(name string) error {
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "wrapper around 'os.Remove'")
	})

	t.Run("detects golang.org/x wrapper", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "golang.org/x/text/transform"

func resetTransformer(t transform.Transformer) {
	return t.Reset()
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		// Will not detect since it's a method call on param, not a pkg.Func call
		err := checkStdlibWrappers()

		assert.NoError(t, err)
	})

	t.Run("allows third-party wrappers", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "github.com/some/pkg"

func wrap(name string) error {
	return pkg.DoSomething(name)
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		assert.NoError(t, err)
	})

	t.Run("skips test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "os"

func removeFile(name string) error {
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile("main_test.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		assert.NoError(t, err)
	})

	t.Run("allows functions with extra logic", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import (
	"fmt"
	"os"
)

func readFile(name string) ([]byte, error) {
	fmt.Println("reading file")
	return os.ReadFile(name)
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		assert.NoError(t, err)
	})

	t.Run("detects wrapper with hardcoded extra args", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

import "os"

func writeConfig(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStdlibWrappers()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "wrapper around 'os.WriteFile'")
	})
}

func Test_findStdlibWrappers(t *testing.T) {
	t.Run("detects simple wrapper", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `package main

import "os"

func remove(name string) error {
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "os.Remove")
	})

	t.Run("ignores methods", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `package main

import "os"

type myType struct{}

func (m *myType) remove(name string) error {
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		assert.Empty(t, violations)
	})

	t.Run("returns nil for non-existent file", func(t *testing.T) {
		violations := findStdlibWrappers("/nonexistent/file.go")

		assert.Nil(t, violations)
	})

	t.Run("ignores multi-statement functions", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `package main

import (
	"log"
	"os"
)

func remove(name string) error {
	log.Println(name)
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		assert.Empty(t, violations)
	})

	t.Run("skips function with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `package main

import "strings"

// IsEncrypted checks if a value has the encrypted prefix.
//
//yake:skip-test
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, "ENC:")
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		assert.Empty(t, violations)
	})

	t.Run("skips file with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `//yake:skip-test
package main

import "os"

func remove(name string) error {
	return os.Remove(name)
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		assert.Empty(t, violations)
	})

	t.Run("detects aliased stdlib import", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := `package main

import myos "os"

func remove(name string) error {
	return myos.Remove(name)
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStdlibWrappers(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "myos.Remove")
	})
}

func Test_isStdlibImport(t *testing.T) {
	t.Run("standard library", func(t *testing.T) {
		assert.True(t, isStdlibImport("fmt"))
		assert.True(t, isStdlibImport("os"))
		assert.True(t, isStdlibImport("net/http"))
		assert.True(t, isStdlibImport("encoding/json"))
	})

	t.Run("golang.org/x packages", func(t *testing.T) {
		assert.True(t, isStdlibImport("golang.org/x/text/transform"))
		assert.True(t, isStdlibImport("golang.org/x/sync/errgroup"))
	})

	t.Run("third-party packages", func(t *testing.T) {
		assert.False(t, isStdlibImport("github.com/some/pkg"))
		assert.False(t, isStdlibImport("go.uber.org/zap"))
	})
}

func Test_isParamForwarding(t *testing.T) {
	t.Run("all params forwarded", func(t *testing.T) {
		code := `package main

import "os"

func remove(name string) error {
	return os.Remove(name)
}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", code, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		retStmt := fn.Body.List[0].(*ast.ReturnStmt)
		call := retStmt.Results[0].(*ast.CallExpr)

		assert.True(t, isParamForwarding(fn, call))
	})

	t.Run("all params forwarded with extra args", func(t *testing.T) {
		code := `package main

import "os"

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", code, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		retStmt := fn.Body.List[0].(*ast.ReturnStmt)
		call := retStmt.Results[0].(*ast.CallExpr)

		assert.True(t, isParamForwarding(fn, call))
	})

	t.Run("no params forwarded", func(t *testing.T) {
		code := `package main

import "os"

func removeTemp(name string) error {
	return os.Remove("/tmp/file")
}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", code, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		retStmt := fn.Body.List[0].(*ast.ReturnStmt)
		call := retStmt.Results[0].(*ast.CallExpr)

		assert.False(t, isParamForwarding(fn, call))
	})

	t.Run("no params no args", func(t *testing.T) {
		code := `package main

import "os"

func hostname() (string, error) {
	return os.Hostname()
}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", code, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		retStmt := fn.Body.List[0].(*ast.ReturnStmt)
		call := retStmt.Results[0].(*ast.CallExpr)

		assert.True(t, isParamForwarding(fn, call))
	})
}

func Test_checkStringConcat(t *testing.T) {
	t.Run("passes with no string concatenation", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nfunc main() {\n\tx := fmt.Sprintf(\"%s %s\", \"hello\", \"world\")\n\t_ = x\n}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStringConcat()

		assert.NoError(t, err)
	})

	t.Run("detects string literal concatenation", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nvar x = \"hello\" + \" world\"\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStringConcat()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "string concatenation with '+'")
	})

	t.Run("detects variable plus string literal", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nfunc main() {\n\tx := \"prefix\"\n\ty := x + \".go\"\n\t_ = y\n}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStringConcat()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "string concatenation with '+'")
	})

	t.Run("allows += operator", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nfunc main() {\n\tx := \"hello\"\n\tx += \" world\"\n\t_ = x\n}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStringConcat()

		assert.NoError(t, err)
	})

	t.Run("allows integer addition", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nfunc main() {\n\tx := 1 + 2\n\t_ = x\n}\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkStringConcat()

		assert.NoError(t, err)
	})

	t.Run("checks test files too", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nimport \"testing\"\n\nfunc TestFoo(t *testing.T) {\n\tx := \"a\" + \"b\"\n\t_ = x\n}\n"
		require.NoError(t, os.WriteFile("main_test.go", []byte(code), 0644))

		err := checkStringConcat()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "string concatenation with '+'")
	})

	t.Run("skips vendor directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("vendor/lib", 0755))
		code := "package lib\n\nvar x = \"a\" + \"b\"\n"
		require.NoError(t, os.WriteFile("vendor/lib/lib.go", []byte(code), 0644))

		err := checkStringConcat()

		assert.NoError(t, err)
	})

	t.Run("skips .pb.go files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nvar x = \"a\" + \"b\"\n"
		require.NoError(t, os.WriteFile("msg.pb.go", []byte(code), 0644))

		err := checkStringConcat()

		assert.NoError(t, err)
	})
}

func Test_findStringConcatenations(t *testing.T) {
	t.Run("finds concatenation with string literal", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte("package main\n\nvar x = \"a\" + \"b\"\n"), 0644))

		violations := findStringConcatenations(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "string concatenation with '+'")
	})

	t.Run("returns empty for integer addition", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte("package main\n\nvar x = 1 + 2\n"), 0644))

		violations := findStringConcatenations(path)

		assert.Empty(t, violations)
	})

	t.Run("returns nil for non-existent file", func(t *testing.T) {
		violations := findStringConcatenations("/nonexistent/file.go")

		assert.Nil(t, violations)
	})

	t.Run("detects multiple concatenations", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := "package main\n\nvar x = \"a\" + \"b\"\nvar y = \"c\" + \"d\"\n"
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStringConcatenations(path)

		assert.Len(t, violations, 2)
	})

	t.Run("reports chained concat only once", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := "package main\n\nvar x = \"a\" + \"b\" + \"c\"\n"
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findStringConcatenations(path)

		assert.Len(t, violations, 1)
	})
}

func Test_checkASCIIOnly(t *testing.T) {
	t.Run("passes with ASCII Go source", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := "package main\n\nconst greeting = \"hello\"\n"
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkASCIIOnly()

		assert.NoError(t, err)
	})

	t.Run("detects non-ASCII characters", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := fmt.Sprintf("package main\n\nconst greeting = %q\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkASCIIOnly()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "ASCII-only violations")
		assert.Contains(t, err.Error(), "main.go:3:22")
		assert.Contains(t, err.Error(), "U+00E9")
	})

	t.Run("allows non-ASCII characters in test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := fmt.Sprintf("package main\n\nfunc TestCafe() { _ = %q }\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile("main_test.go", []byte(code), 0644))

		err := checkASCIIOnly()

		assert.NoError(t, err)
	})

	t.Run("skips vendor directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("vendor/lib", 0755))
		code := fmt.Sprintf("package lib\n\nconst greeting = %q\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile("vendor/lib/lib.go", []byte(code), 0644))

		err := checkASCIIOnly()

		assert.NoError(t, err)
	})

	t.Run("skips .pb.go files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := fmt.Sprintf("package main\n\nconst greeting = %q\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile("msg.pb.go", []byte(code), 0644))

		err := checkASCIIOnly()

		assert.NoError(t, err)
	})
}

func Test_findNonASCIIChars(t *testing.T) {
	t.Run("returns empty for ASCII source", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte("package main\n\nconst value = \"ascii\"\n"), 0644))

		violations := findNonASCIIChars(path)

		assert.Empty(t, violations)
	})

	t.Run("reports non-ASCII rune location", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := fmt.Sprintf("package main\n\nconst value = %q\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findNonASCIIChars(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "test.go:3:19")
		assert.Contains(t, violations[0], "U+00E9")
	})

	t.Run("reports invalid non-ASCII bytes", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		data := append([]byte("package main\n\nvar value = \""), 0xff)
		data = append(data, []byte("\"\n")...)
		require.NoError(t, os.WriteFile(path, data, 0644))

		violations := findNonASCIIChars(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "test.go:3:14")
		assert.Contains(t, violations[0], "0xFF")
	})

	t.Run("skips line carrying skip-ascii directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := fmt.Sprintf("package main\n\nconst value = %q //yake:skip-ascii\n", nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findNonASCIIChars(path)

		assert.Empty(t, violations)
	})

	t.Run("directive does not leak to other lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "test.go")
		code := fmt.Sprintf("package main\n\nconst a = %q //yake:skip-ascii\nconst b = %q\n",
			nonASCIIFixtureWord(), nonASCIIFixtureWord())
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findNonASCIIChars(path)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "test.go:4:")
	})

	t.Run("returns nil for non-existent file", func(t *testing.T) {
		violations := findNonASCIIChars("/nonexistent/file.go")

		assert.Nil(t, violations)
	})
}

func Test_containsStringLit(t *testing.T) {
	t.Run("returns true for string literal", func(t *testing.T) {
		lit := &ast.BasicLit{Kind: token.STRING, Value: `"hello"`}

		assert.True(t, containsStringLit(lit))
	})

	t.Run("returns false for int literal", func(t *testing.T) {
		lit := &ast.BasicLit{Kind: token.INT, Value: "42"}

		assert.False(t, containsStringLit(lit))
	})

	t.Run("returns false for identifier", func(t *testing.T) {
		ident := &ast.Ident{Name: "x"}

		assert.False(t, containsStringLit(ident))
	})

	t.Run("returns true for nested string concat", func(t *testing.T) {
		inner := &ast.BinaryExpr{
			X:  &ast.Ident{Name: "x"},
			Op: token.ADD,
			Y:  &ast.BasicLit{Kind: token.STRING, Value: `"b"`},
		}

		assert.True(t, containsStringLit(inner))
	})

	t.Run("returns false for nested int addition", func(t *testing.T) {
		inner := &ast.BinaryExpr{
			X:  &ast.BasicLit{Kind: token.INT, Value: "1"},
			Op: token.ADD,
			Y:  &ast.BasicLit{Kind: token.INT, Value: "2"},
		}

		assert.False(t, containsStringLit(inner))
	})
}

func Test_isStandardTestFile(t *testing.T) {
	t.Run("example_test.go is standard by conventional name", func(t *testing.T) {
		assert.True(t, isStandardTestFile("example_test.go"))
	})

	t.Run("external_test.go is standard by conventional name", func(t *testing.T) {
		assert.True(t, isStandardTestFile("external_test.go"))
	})

	t.Run("service_test.go is not standard by name alone", func(t *testing.T) {
		assert.False(t, isStandardTestFile("service_test.go"))
	})

	t.Run("regular file is not standard", func(t *testing.T) {
		assert.False(t, isStandardTestFile("main.go"))
	})

	t.Run("example-only file is standard regardless of name", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "reverse_test.go")
		content := "package reverse\n\nimport \"fmt\"\n\nfunc ExampleReverse() {\n\tfmt.Println(\"x\")\n\t// Output: x\n}\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		assert.True(t, isStandardTestFile(path))
	})

	t.Run("file with a Test function is not an example file", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "client_example_test.go")
		content := "package client\n\nimport (\n\t\"fmt\"\n\t\"testing\"\n)\n\nfunc ExampleClient() {\n\tfmt.Println(\"x\")\n\t// Output: x\n}\n\nfunc TestClient(t *testing.T) {}\n"
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		assert.False(t, isStandardTestFile(path))
	})
}

func Test_isExampleFuncName(t *testing.T) {
	cases := map[string]bool{
		"Example":          true,
		"ExampleReverse":   true,
		"ExampleT_M":       true,
		"Example_suffix":   true,
		"Examplething":     false,
		"TestExample":      false,
		"NotAnExample":     false,
		"ExampleReverse_m": true,
	}

	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, want, isExampleFuncName(name))
		})
	}
}

func Test_isTestFuncName(t *testing.T) {
	t.Run("bare prefix is an entry point", func(t *testing.T) {
		assert.True(t, isTestFuncName("Test", "Test"))
	})

	t.Run("upper-case continuation is an entry point", func(t *testing.T) {
		assert.True(t, isTestFuncName("TestReverse", "Test"))
		assert.True(t, isTestFuncName("BenchmarkReverse", "Benchmark"))
		assert.True(t, isTestFuncName("FuzzReverse", "Fuzz"))
	})

	t.Run("lower-case continuation is not an entry point", func(t *testing.T) {
		assert.False(t, isTestFuncName("Testing", "Test"))
	})

	t.Run("different prefix is not an entry point", func(t *testing.T) {
		assert.False(t, isTestFuncName("ExampleReverse", "Test"))
	})
}

func Test_validateTestFileName(t *testing.T) {
	t.Run("valid test file with source", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("service_test.go")
		assert.Empty(t, violations)
	})

	t.Run("valid e2e test file with source", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_e2e_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("service_e2e_test.go")
		assert.Empty(t, violations)
	})

	t.Run("test file missing source", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("orphan_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("orphan_test.go")
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing source file")
	})

	t.Run("test file missing testing import", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_test.go", []byte(testFileWithoutTestingImport), 0644))

		violations := validateTestFileName("service_test.go")
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing 'testing' package import")
	})

	t.Run("skips test file without functions", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("empty_test.go", []byte(testFileWithoutFunctions), 0644))

		violations := validateTestFileName("empty_test.go")
		assert.Empty(t, violations)
	})

	t.Run("invalid unit test naming pattern", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_unit_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("service_unit_test.go")
		require.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "invalid naming pattern")
	})

	t.Run("invalid bench test naming pattern", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_bench_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("service_bench_test.go")
		require.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "invalid naming pattern")
	})

	t.Run("invalid integration test naming pattern", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package test"), 0644))
		require.NoError(t, os.WriteFile("service_integration_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("service_integration_test.go")
		require.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "invalid naming pattern")
	})

	t.Run("allows example_test.go without source file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("example_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("example_test.go")
		assert.Empty(t, violations)
	})

	t.Run("allows example_test.go without testing import", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		exampleFile := "package test\n\nimport \"fmt\"\n\nfunc ExampleHello() {\n\tfmt.Println(\"hello\")\n\t// Output: hello\n}\n"
		require.NoError(t, os.WriteFile("example_test.go", []byte(exampleFile), 0644))

		violations := validateTestFileName("example_test.go")
		assert.Empty(t, violations)
	})

	t.Run("allows external_test.go without source file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("external_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName("external_test.go")
		assert.Empty(t, violations)
	})

	t.Run("allows example-only file without source or testing import", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		// A per-type example file carries Example funcs, no origin, no testing import.
		exampleFile := "package test\n\nimport \"fmt\"\n\nfunc ExampleClient() {\n\tfmt.Println(\"hello\")\n\t// Output: hello\n}\n"
		require.NoError(t, os.WriteFile("client_example_test.go", []byte(exampleFile), 0644))

		violations := validateTestFileName("client_example_test.go")
		assert.Empty(t, violations)
	})

	t.Run("example-named file with a Test function still needs source and import", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		// Despite the _example_test.go name, a Test function makes this a regular
		// test file that must have an origin source and import testing.
		mixedFile := "package test\n\nimport \"testing\"\n\nfunc TestClient(t *testing.T) {}\n"
		require.NoError(t, os.WriteFile("client_example_test.go", []byte(mixedFile), 0644))

		violations := validateTestFileName("client_example_test.go")
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing source file")
	})

	t.Run("test file in subdirectory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("pkg/service", 0755))
		require.NoError(t, os.WriteFile("pkg/service/handler.go", []byte("package service"), 0644))
		require.NoError(t, os.WriteFile("pkg/service/handler_test.go", []byte(validTestFile), 0644))

		violations := validateTestFileName(filepath.Join("pkg", "service", "handler_test.go"))
		assert.Empty(t, violations)
	})

	t.Run("collects multiple violations", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("orphan_test.go", []byte(testFileWithoutTestingImport), 0644))

		violations := validateTestFileName("orphan_test.go")
		require.Len(t, violations, 2)
	})
}

func Test_validateSourceFile(t *testing.T) {
	t.Run("valid source file with test", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package main\nfunc Foo() {}"), 0644))
		require.NoError(t, os.WriteFile("service_test.go", []byte(validTestFile), 0644))

		violations := validateSourceFile("service.go")
		assert.Empty(t, violations)
	})

	t.Run("main.go skips test requirement", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {}\n"), 0644))

		violations := validateSourceFile("main.go")
		assert.Empty(t, violations)
	})

	t.Run("main.go with non-main package requires test", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package qwerty\n\nfunc Foo() {}\n"), 0644))

		violations := validateSourceFile("main.go")
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing test file")
	})

	t.Run("source file missing test", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("auth_cache.go", []byte("package main\nfunc Foo() {}"), 0644))

		violations := validateSourceFile("auth_cache.go")
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "missing test file")
		assert.Contains(t, violations[0], "auth_cache_test.go")
	})

	t.Run("source file with skip directive bypasses test requirement", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `//yake:skip-test
package main

func Foo() {}
`
		require.NoError(t, os.WriteFile("skipped.go", []byte(code), 0644))

		violations := validateSourceFile("skipped.go")
		assert.Empty(t, violations)
	})

	t.Run("platform-specific _GOOS file skips test requirement", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("pty_darwin.go", []byte("package main\nfunc Foo() {}"), 0644))

		violations := validateSourceFile("pty_darwin.go")
		assert.Empty(t, violations)
	})

	t.Run("platform-specific _GOARCH file skips test requirement", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("pty_amd64.go", []byte("package main\nfunc Foo() {}"), 0644))

		violations := validateSourceFile("pty_amd64.go")
		assert.Empty(t, violations)
	})

	t.Run("platform-specific _GOOS_GOARCH file skips test requirement", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("pty_linux_amd64.go", []byte("package main\nfunc Foo() {}"), 0644))

		violations := validateSourceFile("pty_linux_amd64.go")
		assert.Empty(t, violations)
	})
}

func Test_stripPlatformSuffix(t *testing.T) {
	tests := []struct {
		input    string
		expected string
		stripped bool
	}{
		{"pty_darwin", "pty", true},
		{"pty_linux", "pty", true},
		{"pty_windows", "pty", true},
		{"pty_linux_amd64", "pty", true},
		{"pty_darwin_arm64", "pty", true},
		{"conn_amd64", "conn", true},
		{"service", "service", false},
		{"auth_cache", "auth_cache", false},
		{"multi_word_service", "multi_word_service", false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, ok := stripPlatformSuffix(tt.input)
			assert.Equal(t, tt.expected, got)
			assert.Equal(t, tt.stripped, ok)
		})
	}
}

func Test_hasTestingImport(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected bool
	}{
		{"returns true when testing is imported", validTestFile, true},
		{"returns false when testing is not imported", testFileWithoutTestingImport, false},
		{"returns false for invalid go file", "not valid go code {{{", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "example.go")
			require.NoError(t, os.WriteFile(filePath, []byte(tt.content), 0644))
			assert.Equal(t, tt.expected, hasTestingImport(filePath))
		})
	}

	t.Run("returns false for non-existent file", func(t *testing.T) {
		assert.False(t, hasTestingImport("/non/existent/file.go"))
	})
}

func Test_hasFunctions(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		expected bool
	}{
		{"returns true when file has functions", validTestFile, true},
		{"returns false when file has no functions", testFileWithoutFunctions, false},
		{"returns false for invalid go file", "not valid go code {{{", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			filePath := filepath.Join(tmpDir, "example.go")
			require.NoError(t, os.WriteFile(filePath, []byte(tt.content), 0644))
			assert.Equal(t, tt.expected, hasFunctions(filePath))
		})
	}

	t.Run("returns false for non-existent file", func(t *testing.T) {
		assert.False(t, hasFunctions("/non/existent/file.go"))
	})
}

func Test_hasSkipDirective(t *testing.T) {
	t.Run("returns true when skip directive present", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `//yake:skip-test
package main

func main() {
	Execute()
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.True(t, hasSkipDirective(filePath))
	})

	t.Run("returns true when skip directive after other comments", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `// Some comment
//yake:skip-test
package main

func main() {}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.True(t, hasSkipDirective(filePath))
	})

	t.Run("returns false when skip directive after package", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `package main

//yake:skip-test
func main() {}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSkipDirective(filePath))
	})

	t.Run("returns false when no skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `package main

func main() {}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSkipDirective(filePath))
	})

	t.Run("returns false when directive has space after slashes", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `// yake:skip-test
package main

func main() {}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSkipDirective(filePath))
	})

	t.Run("returns false for non-existent file", func(t *testing.T) {
		assert.False(t, hasSkipDirective("/non/existent/file.go"))
	})
}

func Test_hasFuncSkipDirective(t *testing.T) {
	parseFunc := func(t *testing.T, code string) *ast.FuncDecl {
		t.Helper()

		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", code, parser.ParseComments)
		require.NoError(t, err)

		for _, decl := range node.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok {
				return fn
			}
		}

		t.Fatal("no function found in code")

		return nil
	}

	t.Run("returns true when skip directive present", func(t *testing.T) {
		code := `package main

//yake:skip-test
func Foo() {}
`
		fn := parseFunc(t, code)
		assert.True(t, hasFuncSkipDirective(fn))
	})

	t.Run("returns false when no skip directive", func(t *testing.T) {
		code := `package main

// Regular comment
func Foo() {}
`
		fn := parseFunc(t, code)
		assert.False(t, hasFuncSkipDirective(fn))
	})

	t.Run("returns false when Doc is nil", func(t *testing.T) {
		code := `package main

func Foo() {}
`
		fn := parseFunc(t, code)
		assert.False(t, hasFuncSkipDirective(fn))
	})

	t.Run("returns false when directive has space after slashes", func(t *testing.T) {
		code := `package main

// yake:skip-test
func Foo() {}
`
		fn := parseFunc(t, code)
		assert.False(t, hasFuncSkipDirective(fn))
	})
}

func Test_hasSignificantFunctions(t *testing.T) {
	t.Run("returns true for function with more than 5 lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := `package main

func Process() error {
	x := 1
	y := 2
	z := x + y
	w := z * 2
	v := w + 1
	return nil
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.True(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false for function with 5 or less lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `package main

func main() {
	core.Execute()
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false for file with only structs", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "models.go")

		code := `package main

type User struct {
	ID int
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false when significant function has skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := `package main

//yake:skip-test
func Process() error {
	x := 1
	y := 2
	z := x + y
	w := z * 2
	v := w + 1
	return nil
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false when blank lines inflate count to boundary", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `package main

func main() {
	x := 1
	y := 2

	z := x + y

	_ = z
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns true when code lines exceed threshold despite blanks", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := `package main

func Process() error {
	a := 1

	b := 2

	c := 3

	d := 4

	e := 5

	_ = a + b + c + d + e
	return nil
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.True(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false for exactly 5 code lines with blanks", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "main.go")

		code := `package main

import "os"

func main() {
	cmd := newCommand()
	cmd.Version = version

	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		assert.False(t, hasSignificantFunctions(filePath))
	})

	t.Run("returns false for non-existent file", func(t *testing.T) {
		assert.False(t, hasSignificantFunctions("/non/existent/file.go"))
	})
}

func Test_countCodeLines(t *testing.T) {
	t.Run("counts only non-blank lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "test.go")

		code := `package main

func foo() {
	a := 1

	b := 2

	_ = a + b
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		require.NoError(t, err)

		fn := node.Decls[0].(*ast.FuncDecl)
		lines := countCodeLines(fset, filePath, fn.Body.Lbrace, fn.Body.Rbrace)
		assert.Equal(t, 3, lines)
	})

	t.Run("counts all lines when no blanks", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "test.go")

		code := `package main

func foo() {
	a := 1
	b := 2
	c := 3
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		require.NoError(t, err)

		fn := node.Decls[0].(*ast.FuncDecl)
		lines := countCodeLines(fset, filePath, fn.Body.Lbrace, fn.Body.Rbrace)
		assert.Equal(t, 3, lines)
	})

	t.Run("returns zero for empty body", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "test.go")

		code := `package main

func foo() {
}
`
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		require.NoError(t, err)

		fn := node.Decls[0].(*ast.FuncDecl)
		lines := countCodeLines(fset, filePath, fn.Body.Lbrace, fn.Body.Rbrace)
		assert.Equal(t, 0, lines)
	})

	t.Run("returns zero for body with only blank lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "test.go")

		code := "package main\n\nfunc foo() {\n\n\n\n}\n"
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, filePath, nil, parser.ParseComments)
		require.NoError(t, err)

		fn := node.Decls[0].(*ast.FuncDecl)
		lines := countCodeLines(fset, filePath, fn.Body.Lbrace, fn.Body.Rbrace)
		assert.Equal(t, 0, lines)
	})
}

func generateLargeFunc(name string, lines int) string {
	var b strings.Builder

	fmt.Fprintf(&b, "func %s() {\n", name)

	for i := range lines {
		fmt.Fprintf(&b, "\t_ = %d\n", i)
	}

	b.WriteString("}\n")

	return b.String()
}

func generateLargeMethod(typeName, methodName string, lines int) string {
	var b strings.Builder

	fmt.Fprintf(&b, "func (t *%s) %s() {\n", typeName, methodName)

	for i := range lines {
		fmt.Fprintf(&b, "\t_ = %d\n", i)
	}

	b.WriteString("}\n")

	return b.String()
}

func Test_largeFunctions(t *testing.T) {
	t.Run("returns funcInfo for function with more than 25 lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := fmt.Sprintf("package main\n\n%s", generateLargeFunc("ProcessData", 30))
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		result := largeFunctions(filePath, config.DefaultMaxUncoveredFuncLines)
		require.Len(t, result, 1)
		assert.Equal(t, "ProcessData", result[0].Name)
		assert.Equal(t, 30, result[0].Lines)
		assert.Greater(t, result[0].StartLine, 0)
		assert.Greater(t, result[0].EndLine, result[0].StartLine)
	})

	t.Run("returns empty for function with 25 or fewer lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := fmt.Sprintf("package main\n\n%s", generateLargeFunc("SmallFunc", 25))
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		result := largeFunctions(filePath, config.DefaultMaxUncoveredFuncLines)
		assert.Empty(t, result)
	})

	t.Run("returns Type_Method format for methods", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := fmt.Sprintf("package main\n\ntype Service struct{}\n\n%s", generateLargeMethod("Service", "Handle", 30))
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		result := largeFunctions(filePath, config.DefaultMaxUncoveredFuncLines)
		require.Len(t, result, 1)
		assert.Equal(t, "Service_Handle", result[0].Name)
		assert.Equal(t, 30, result[0].Lines)
	})

	t.Run("returns multiple large functions", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := fmt.Sprintf("package main\n\n%s\n%s", generateLargeFunc("FuncA", 30), generateLargeFunc("FuncB", 30))
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		result := largeFunctions(filePath, config.DefaultMaxUncoveredFuncLines)
		require.Len(t, result, 2)
		assert.Equal(t, "FuncA", result[0].Name)
		assert.Equal(t, "FuncB", result[1].Name)
	})

	t.Run("skips functions with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")

		code := fmt.Sprintf("package main\n\n//yake:skip-test\n%s\n%s", generateLargeFunc("SkippedFunc", 30), generateLargeFunc("IncludedFunc", 30))
		require.NoError(t, os.WriteFile(filePath, []byte(code), 0644))

		result := largeFunctions(filePath, config.DefaultMaxUncoveredFuncLines)
		require.Len(t, result, 1)
		assert.Equal(t, "IncludedFunc", result[0].Name)
	})

	t.Run("returns nil for non-existent file", func(t *testing.T) {
		result := largeFunctions("/non/existent/file.go", config.DefaultMaxUncoveredFuncLines)
		assert.Nil(t, result)
	})
}

func Test_parseCoverProfile(t *testing.T) {
	t.Run("parses valid profile with module prefix stripped", func(t *testing.T) {
		profile := `mode: set
github.com/example/app/internal/service/handler.go:10.30,20.2 5 1
github.com/example/app/internal/service/handler.go:22.40,35.2 7 0
github.com/example/app/main.go:5.15,10.2 3 1
`
		result := parseCoverProfile(profile, "github.com/example/app")

		require.Len(t, result, 2)
		require.Len(t, result["internal/service/handler.go"], 2)
		assert.Equal(t, 10, result["internal/service/handler.go"][0].StartLine)
		assert.Equal(t, 20, result["internal/service/handler.go"][0].EndLine)
		assert.Equal(t, 1, result["internal/service/handler.go"][0].Count)
		assert.Equal(t, 0, result["internal/service/handler.go"][1].Count)
		require.Len(t, result["main.go"], 1)
		assert.Equal(t, 1, result["main.go"][0].Count)
	})

	t.Run("returns empty map for empty profile", func(t *testing.T) {
		result := parseCoverProfile("", "github.com/example/app")
		assert.Empty(t, result)
	})

	t.Run("returns empty map for mode-only profile", func(t *testing.T) {
		result := parseCoverProfile("mode: set\n", "github.com/example/app")
		assert.Empty(t, result)
	})

	t.Run("handles empty module path", func(t *testing.T) {
		profile := `mode: set
mypackage/handler.go:10.30,20.2 5 1
`
		result := parseCoverProfile(profile, "")

		require.Len(t, result, 1)
		require.Len(t, result["mypackage/handler.go"], 1)
	})
}

func Test_parseModulePath(t *testing.T) {
	t.Run("extracts module path from go.mod", func(t *testing.T) {
		goMod := `module github.com/example/app

go 1.21

require (
	github.com/stretchr/testify v1.9.0
)
`
		assert.Equal(t, "github.com/example/app", parseModulePath(goMod))
	})

	t.Run("returns empty string for empty content", func(t *testing.T) {
		assert.Equal(t, "", parseModulePath(""))
	})

	t.Run("returns empty string when no module line", func(t *testing.T) {
		assert.Equal(t, "", parseModulePath("go 1.21\n"))
	})
}

func Test_isFuncCovered(t *testing.T) {
	t.Run("returns true when block with count > 0 is in range", func(t *testing.T) {
		blocks := []coverBlock{
			{StartLine: 12, EndLine: 20, Count: 1},
		}
		fn := funcInfo{Name: "Process", Lines: 30, StartLine: 10, EndLine: 42}
		assert.True(t, isFuncCovered(blocks, fn))
	})

	t.Run("returns false when all blocks have count 0", func(t *testing.T) {
		blocks := []coverBlock{
			{StartLine: 12, EndLine: 20, Count: 0},
			{StartLine: 22, EndLine: 30, Count: 0},
		}
		fn := funcInfo{Name: "Process", Lines: 30, StartLine: 10, EndLine: 42}
		assert.False(t, isFuncCovered(blocks, fn))
	})

	t.Run("returns false when no blocks exist", func(t *testing.T) {
		fn := funcInfo{Name: "Process", Lines: 30, StartLine: 10, EndLine: 42}
		assert.False(t, isFuncCovered(nil, fn))
	})

	t.Run("returns false when block is outside function range", func(t *testing.T) {
		blocks := []coverBlock{
			{StartLine: 50, EndLine: 60, Count: 1},
		}
		fn := funcInfo{Name: "Process", Lines: 30, StartLine: 10, EndLine: 42}
		assert.False(t, isFuncCovered(blocks, fn))
	})
}

func Test_findUncoveredLargeFunctions(t *testing.T) {
	t.Run("detects uncovered large function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		code := fmt.Sprintf("package main\n\n%s", generateLargeFunc("BigProcess", 30))
		require.NoError(t, os.WriteFile("service.go", []byte(code), 0644))

		// Coverage profile with no coverage for service.go
		profile := "mode: set\ntestproject/other.go:1.10,5.2 3 1\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "BigProcess")
		assert.Contains(t, violations[0], "no test coverage")
	})

	t.Run("passes when large function is covered", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		code := fmt.Sprintf("package main\n\n%s", generateLargeFunc("BigProcess", 30))
		require.NoError(t, os.WriteFile("service.go", []byte(code), 0644))

		// Coverage profile with coverage inside the function body
		// Function starts at line 3 (func header), body starts at line 3, ends at line 34
		profile := "mode: set\ntestproject/service.go:4.10,33.2 30 1\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("skips files with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		code := fmt.Sprintf("//yake:skip-test\npackage main\n\n%s", generateLargeFunc("BigProcess", 30))
		require.NoError(t, os.WriteFile("service.go", []byte(code), 0644))

		profile := "mode: set\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("skips function with function-level skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		code := fmt.Sprintf("package main\n\n//yake:skip-test\n%s", generateLargeFunc("SkippedBigFunc", 30))
		require.NoError(t, os.WriteFile("service.go", []byte(code), 0644))

		profile := "mode: set\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("skips test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		code := fmt.Sprintf("package main\n\nimport \"testing\"\n\n%s", generateLargeFunc("TestBig", 30))
		require.NoError(t, os.WriteFile("service_test.go", []byte(code), 0644))

		profile := "mode: set\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		assert.Empty(t, violations)
	})
}

func Test_parseTestDurationOutput(t *testing.T) {
	t.Run("no violations when all packages within limit", func(t *testing.T) {
		data := `{"Action":"pass","Package":"github.com/example/pkg1","Elapsed":2.5}
{"Action":"pass","Package":"github.com/example/pkg2","Elapsed":5.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		assert.Empty(t, violations)
	})

	t.Run("detects package exceeding duration", func(t *testing.T) {
		data := `{"Action":"pass","Package":"github.com/example/fast","Elapsed":1.0}
{"Action":"pass","Package":"github.com/example/slow","Elapsed":15.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "github.com/example/slow")
	})

	t.Run("detects failed package exceeding duration", func(t *testing.T) {
		data := `{"Action":"fail","Package":"github.com/example/slow","Elapsed":12.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "github.com/example/slow")
	})

	t.Run("ignores non-pass/fail actions", func(t *testing.T) {
		data := `{"Action":"run","Package":"github.com/example/pkg","Test":"TestFoo"}
{"Action":"output","Package":"github.com/example/pkg","Output":"ok\n"}
{"Action":"pass","Package":"github.com/example/pkg","Elapsed":2.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		assert.Empty(t, violations)
	})

	t.Run("handles empty input", func(t *testing.T) {
		violations := parseTestDurationOutput([]byte{}, config.DefaultMaxTestDuration)
		assert.Empty(t, violations)
	})

	t.Run("handles invalid JSON lines", func(t *testing.T) {
		data := `not json
{"Action":"pass","Package":"github.com/example/pkg","Elapsed":2.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		assert.Empty(t, violations)
	})

	t.Run("detects exactly at boundary", func(t *testing.T) {
		data := `{"Action":"pass","Package":"github.com/example/pkg","Elapsed":10.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		assert.Empty(t, violations)
	})

	t.Run("detects multiple slow packages", func(t *testing.T) {
		data := `{"Action":"pass","Package":"github.com/example/slow1","Elapsed":11.0}
{"Action":"pass","Package":"github.com/example/slow2","Elapsed":20.0}
`
		violations := parseTestDurationOutput([]byte(data), config.DefaultMaxTestDuration)
		assert.Len(t, violations, 2)
	})
}

func Test_parseCoverageOutput(t *testing.T) {
	t.Run("parses coverage above threshold", func(t *testing.T) {
		output := "ok  \tgithub.com/example/pkg\t0.005s\tcoverage: 85.0% of statements"

		violations, err := parseCoverageOutput(output, "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("detects coverage below threshold", func(t *testing.T) {
		output := "ok  \tgithub.com/example/pkg\t0.005s\tcoverage: 50.0% of statements"

		violations, err := parseCoverageOutput(output, "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "50.0%")
		assert.Contains(t, violations[0], "github.com/example/pkg")
	})

	t.Run("detects no test files", func(t *testing.T) {
		output := "?\tgithub.com/example/nopkg\t[no test files]"

		violations, err := parseCoverageOutput(output, "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "no test files")
		assert.Contains(t, violations[0], "github.com/example/nopkg")
	})

	t.Run("handles multiple packages", func(t *testing.T) {
		output := `ok  	github.com/example/pkg1	0.005s	coverage: 90.0% of statements
ok  	github.com/example/pkg2	0.003s	coverage: 75.0% of statements
?	github.com/example/pkg3	[no test files]
ok  	github.com/example/pkg4	0.002s	coverage: 100.0% of statements`

		violations, err := parseCoverageOutput(output, "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		assert.Len(t, violations, 2)
	})

	t.Run("handles empty output", func(t *testing.T) {
		violations, err := parseCoverageOutput("", "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("handles cached coverage output", func(t *testing.T) {
		output := "ok  \tgithub.com/example/pkg\t(cached)\tcoverage: 75.0% of statements"

		violations, err := parseCoverageOutput(output, "", coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "75.0%")
	})

	t.Run("skips no test files for embed-only package", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkgDir := filepath.Join(tmpDir, "internal", "static")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))

		embedFile := `package static

import "embed"

//go:embed policy-builder.html
var FS embed.FS
`
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "embed.go"), []byte(embedFile), 0644))

		modulePath := "github.com/example/myapp"
		output := "?\tgithub.com/example/myapp/internal/static\t[no test files]"

		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("skips no test files for package with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkgDir := filepath.Join(tmpDir, "internal", "skipped")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))

		skippedFile := `//yake:skip-test
package skipped

func LargeFunction() string {
	a := "hello"
	b := "world"
	c := a + b
	d := c + "!"
	e := d + "?"
	f := e + "."
	return f
}
`
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "skipped.go"), []byte(skippedFile), 0644))

		modulePath := "github.com/example/myapp"
		output := "?\tgithub.com/example/myapp/internal/skipped\t[no test files]"

		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{minCoverage: config.DefaultMinCoverage})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})
}

func Test_isPackageExcluded(t *testing.T) {
	modulePath := "github.com/example/myapp"

	t.Run("excludes exact match with relative path", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/cmd", modulePath, []string{"internal/cmd"})
		assert.True(t, excluded)
	})

	t.Run("excludes subpackage", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/cmd/sub", modulePath, []string{"internal/cmd"})
		assert.True(t, excluded)
	})

	t.Run("does not exclude non-matching package", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/service", modulePath, []string{"internal/cmd"})
		assert.False(t, excluded)
	})

	t.Run("does not exclude partial prefix match", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/cmdutils", modulePath, []string{"internal/cmd"})
		assert.False(t, excluded)
	})

	t.Run("excludes with full package path", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/db", modulePath, []string{"github.com/example/myapp/internal/db"})
		assert.True(t, excluded)
	})

	t.Run("returns false with empty exclude list", func(t *testing.T) {
		excluded := isPackageExcluded("github.com/example/myapp/internal/cmd", modulePath, nil)
		assert.False(t, excluded)
	})

	t.Run("handles multiple exclude patterns", func(t *testing.T) {
		excludes := []string{"internal/cmd", "internal/database"}
		assert.True(t, isPackageExcluded("github.com/example/myapp/internal/cmd", modulePath, excludes))
		assert.True(t, isPackageExcluded("github.com/example/myapp/internal/database", modulePath, excludes))
		assert.False(t, isPackageExcluded("github.com/example/myapp/internal/service", modulePath, excludes))
	})
}

func Test_isDirExcluded(t *testing.T) {
	t.Run("excludes exact match", func(t *testing.T) {
		assert.True(t, isDirExcluded("internal/cmd", []string{"internal/cmd"}))
	})

	t.Run("excludes subdirectory", func(t *testing.T) {
		assert.True(t, isDirExcluded("internal/cmd/sub", []string{"internal/cmd"}))
	})

	t.Run("does not exclude non-matching directory", func(t *testing.T) {
		assert.False(t, isDirExcluded("internal/service", []string{"internal/cmd"}))
	})

	t.Run("does not exclude partial prefix", func(t *testing.T) {
		assert.False(t, isDirExcluded("internal/cmdutils", []string{"internal/cmd"}))
	})

	t.Run("returns false with empty exclude list", func(t *testing.T) {
		assert.False(t, isDirExcluded("internal/cmd", nil))
	})
}

func Test_packageMinCoverage(t *testing.T) {
	modulePath := "github.com/example/myapp"

	t.Run("returns default when no overrides", func(t *testing.T) {
		assert.Equal(t, 80.0, packageMinCoverage("github.com/example/myapp/internal/cmd", modulePath, 80.0, nil))
	})

	t.Run("returns override for matching relative path", func(t *testing.T) {
		overrides := map[string]float64{"internal/cmd": 40.0}
		assert.Equal(t, 40.0, packageMinCoverage("github.com/example/myapp/internal/cmd", modulePath, 80.0, overrides))
	})

	t.Run("returns override for matching full path", func(t *testing.T) {
		overrides := map[string]float64{"github.com/example/myapp/internal/cmd": 40.0}
		assert.Equal(t, 40.0, packageMinCoverage("github.com/example/myapp/internal/cmd", modulePath, 80.0, overrides))
	})

	t.Run("returns default for non-matching package", func(t *testing.T) {
		overrides := map[string]float64{"internal/cmd": 40.0}
		assert.Equal(t, 80.0, packageMinCoverage("github.com/example/myapp/internal/service", modulePath, 80.0, overrides))
	})
}

func Test_parseCoverageOutput_excludePackages(t *testing.T) {
	modulePath := "github.com/example/myapp"

	t.Run("excludes package from coverage check", func(t *testing.T) {
		output := "ok  \tgithub.com/example/myapp/internal/cmd\t0.005s\tcoverage: 42.0% of statements"

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:     config.DefaultMinCoverage,
			excludePackages: []string{"internal/cmd"},
		})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("excludes package from no test files check", func(t *testing.T) {
		output := "?\tgithub.com/example/myapp/internal/cmd\t[no test files]"

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:     config.DefaultMinCoverage,
			excludePackages: []string{"internal/cmd"},
		})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("still reports non-excluded packages", func(t *testing.T) {
		output := `ok  	github.com/example/myapp/internal/cmd	0.005s	coverage: 42.0% of statements
ok  	github.com/example/myapp/internal/service	0.003s	coverage: 50.0% of statements`

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:     config.DefaultMinCoverage,
			excludePackages: []string{"internal/cmd"},
		})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "internal/service")
	})

	t.Run("uses package override for specific package", func(t *testing.T) {
		output := "ok  \tgithub.com/example/myapp/internal/cmd\t0.005s\tcoverage: 42.0% of statements"

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:      config.DefaultMinCoverage,
			packageOverrides: map[string]float64{"internal/cmd": 40.0},
		})

		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("package override below coverage reports violation", func(t *testing.T) {
		output := "ok  \tgithub.com/example/myapp/internal/cmd\t0.005s\tcoverage: 42.0% of statements"

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:      config.DefaultMinCoverage,
			packageOverrides: map[string]float64{"internal/cmd": 50.0},
		})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "42.0%")
		assert.Contains(t, violations[0], "minimum 50%")
	})

	t.Run("non-overridden package uses default minimum", func(t *testing.T) {
		output := `ok  	github.com/example/myapp/internal/cmd	0.005s	coverage: 42.0% of statements
ok  	github.com/example/myapp/internal/service	0.003s	coverage: 50.0% of statements`

		violations, err := parseCoverageOutput(output, modulePath, coverageOptions{
			minCoverage:      config.DefaultMinCoverage,
			packageOverrides: map[string]float64{"internal/cmd": 40.0},
		})

		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "internal/service")
	})
}

func Test_findUncoveredLargeFunctions_excludePackages(t *testing.T) {
	t.Run("excludes directory from uncovered function check", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		pkgDir := filepath.Join(tmpDir, "internal", "cmd")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))

		code := fmt.Sprintf("package cmd\n\n%s", generateLargeFunc("BigProcess", 30))
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "service.go"), []byte(code), 0644))

		profile := "mode: set\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, []string{"internal/cmd"})
		require.NoError(t, err)
		assert.Empty(t, violations)
	})

	t.Run("reports when directory is not excluded", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		goMod := "module testproject\n\ngo 1.21\n"
		require.NoError(t, os.WriteFile("go.mod", []byte(goMod), 0644))

		pkgDir := filepath.Join(tmpDir, "internal", "cmd")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))

		code := fmt.Sprintf("package cmd\n\n%s", generateLargeFunc("BigProcess", 30))
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "service.go"), []byte(code), 0644))

		profile := "mode: set\n"
		profilePath := filepath.Join(tmpDir, "cover.out")
		require.NoError(t, os.WriteFile(profilePath, []byte(profile), 0644))

		violations, err := findUncoveredLargeFunctions(profilePath, config.DefaultMaxUncoveredFuncLines, nil)
		require.NoError(t, err)
		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "BigProcess")
	})
}

func Test_packageToDir(t *testing.T) {
	t.Run("strips module prefix", func(t *testing.T) {
		dir := packageToDir("github.com/example/myapp/internal/static", "github.com/example/myapp")
		assert.Equal(t, "internal/static", dir)
	})

	t.Run("returns dot for root package", func(t *testing.T) {
		dir := packageToDir("github.com/example/myapp", "github.com/example/myapp")
		assert.Equal(t, ".", dir)
	})

	t.Run("returns package name when no module match", func(t *testing.T) {
		dir := packageToDir("github.com/other/pkg", "github.com/example/myapp")
		assert.Equal(t, "github.com/other/pkg", dir)
	})
}

func Test_packageNeedsTests(t *testing.T) {
	t.Run("returns false for embed-only package", func(t *testing.T) {
		tmpDir := t.TempDir()

		embedFile := `package static

import "embed"

//go:embed data.html
var FS embed.FS
`
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "embed.go"), []byte(embedFile), 0644))

		assert.False(t, packageNeedsTests(tmpDir))
	})

	t.Run("returns true for package with significant functions", func(t *testing.T) {
		tmpDir := t.TempDir()

		goFile := `package mypkg

func BigFunction() string {
	a := "hello"
	b := "world"
	c := a + b
	d := c + "!"
	e := d + "?"
	f := e + "."
	return f
}
`
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "mypkg.go"), []byte(goFile), 0644))

		assert.True(t, packageNeedsTests(tmpDir))
	})

	t.Run("returns false for package with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()

		goFile := `//yake:skip-test
package mypkg

func BigFunction() string {
	a := "hello"
	b := "world"
	c := a + b
	d := c + "!"
	e := d + "?"
	f := e + "."
	return f
}
`
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "mypkg.go"), []byte(goFile), 0644))

		assert.False(t, packageNeedsTests(tmpDir))
	})

	t.Run("returns true for non-existent directory", func(t *testing.T) {
		assert.True(t, packageNeedsTests("/nonexistent/path"))
	})
}

func Test_checkTestFileNaming(t *testing.T) {
	t.Run("passes with valid test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package main"), 0644))
		require.NoError(t, os.WriteFile("service_test.go", []byte(validTestFile), 0644))
		require.NoError(t, os.WriteFile("handler.go", []byte("package main"), 0644))
		require.NoError(t, os.WriteFile("handler_e2e_test.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("fails with orphan test file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("orphan_test.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing source file")
	})

	t.Run("fails with test file missing testing import", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package main"), 0644))
		require.NoError(t, os.WriteFile("service_test.go", []byte(testFileWithoutTestingImport), 0644))

		err := checkTestFileNaming()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing 'testing' package import")
	})

	t.Run("skips vendor directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("vendor/pkg", 0755))
		require.NoError(t, os.WriteFile("vendor/pkg/orphan_test.go", []byte("package pkg"), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips .git directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll(".git/hooks", 0755))
		require.NoError(t, os.WriteFile(".git/hooks/orphan_test.go", []byte("package hooks"), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips test directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("test", 0755))
		require.NoError(t, os.WriteFile("test/orphan_test.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips tests directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("tests", 0755))
		require.NoError(t, os.WriteFile("tests/orphan_test.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips non-go files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("readme.md", []byte("# Test"), 0644))
		require.NoError(t, os.WriteFile("config.yaml", []byte("key: value"), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("fails with invalid naming pattern", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("service.go", []byte("package main"), 0644))
		require.NoError(t, os.WriteFile("service_unit_test.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid naming pattern")
	})

	t.Run("fails when non-test file imports testing", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("tests.go", []byte(validTestFile), 0644))

		err := checkTestFileNaming()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "imports 'testing' but is not named '{origin}_test.go' or '{origin}_e2e_test.go'")
	})

	t.Run("fails when source file with functions missing test file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		sourceCode := `package authcache

func AuthCache() error {
	cache := make(map[string]string)
	cache["key"] = "value"
	cache["key2"] = "value2"
	cache["key3"] = "value3"
	cache["key4"] = "value4"
	_ = cache
	return nil
}
`
		require.NoError(t, os.WriteFile("auth_cache.go", []byte(sourceCode), 0644))

		err := checkTestFileNaming()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing test file")
		assert.Contains(t, err.Error(), "auth_cache_test.go")
	})

	t.Run("skips source file with only structs no functions", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		sourceCode := `package main

type User struct {
	ID   int
	Name string
}

type Config struct {
	Host string
	Port int
}
`
		require.NoError(t, os.WriteFile("models.go", []byte(sourceCode), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips source file with small functions less than 5 lines", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		sourceCode := `package main

func main() {
	core.Execute()
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(sourceCode), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

	t.Run("skips source file with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		sourceCode := `//yake:skip-test
package main

func Process() error {
	x := 1
	y := 2
	z := x + y
	w := z * 2
	v := w + 1
	_ = v
	return nil
}
`
		require.NoError(t, os.WriteFile("processor.go", []byte(sourceCode), 0644))

		err := checkTestFileNaming()
		assert.NoError(t, err)
	})

}

func Test_extractPackageName(t *testing.T) {
	t.Run("extracts package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "service.go")
		require.NoError(t, os.WriteFile(filePath, []byte("package service\n"), 0644))

		assert.Equal(t, "service", extractPackageName(filePath))
	})

	t.Run("returns empty for invalid go file", func(t *testing.T) {
		tmpDir := t.TempDir()
		filePath := filepath.Join(tmpDir, "bad.go")
		require.NoError(t, os.WriteFile(filePath, []byte("not valid go {{{"), 0644))

		assert.Equal(t, "", extractPackageName(filePath))
	})

	t.Run("returns empty for non-existent file", func(t *testing.T) {
		assert.Equal(t, "", extractPackageName("/non/existent/file.go"))
	})
}

func Test_checkPackageNaming(t *testing.T) {
	t.Run("passes with valid package name matching directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/service", 0755))
		require.NoError(t, os.WriteFile("internal/service/handler.go", []byte("package service\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("passes with numeric characters in package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/api2", 0755))
		require.NoError(t, os.WriteFile("internal/api2/handler.go", []byte("package api2\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("fails when package name too short", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/db", 0755))
		require.NoError(t, os.WriteFile("internal/db/store.go", []byte("package db\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})

	t.Run("fails when package name contains uppercase", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/myService", 0755))
		require.NoError(t, os.WriteFile("internal/myService/handler.go", []byte("package myService\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})

	t.Run("fails when package name contains underscore", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/my_service", 0755))
		require.NoError(t, os.WriteFile("internal/my_service/handler.go", []byte("package my_service\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})

	t.Run("fails when package name contains hyphen", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/myservice", 0755))
		// Go doesn't allow hyphens in package names, so this uses underscore in package but hyphen in dir
		require.NoError(t, os.WriteFile("internal/myservice/handler.go", []byte("package my_service\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})

	t.Run("fails when package name too long", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		longName := "abcdefghijklmnopqrstuvwxyz1234567"
		require.NoError(t, os.MkdirAll(filepath.Join("internal", longName), 0755))
		require.NoError(t, os.WriteFile(filepath.Join("internal", longName, "handler.go"), fmt.Appendf(nil, "package %s\n", longName), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match")
	})

	t.Run("fails when directory name does not match package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/handler", 0755))
		require.NoError(t, os.WriteFile("internal/handler/handler.go", []byte("package service\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match directory name 'handler'")
	})

	t.Run("skips main package", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("main.go", []byte("package main\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("skips test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/service", 0755))
		require.NoError(t, os.WriteFile("internal/service/handler.go", []byte("package service\n"), 0644))
		require.NoError(t, os.WriteFile("internal/service/handler_test.go", []byte("package service_test\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("skips vendor directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("vendor/badpkg", 0755))
		require.NoError(t, os.WriteFile("vendor/badpkg/file.go", []byte("package BADPKG\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("skips pb.go files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/proto", 0755))
		require.NoError(t, os.WriteFile("internal/proto/message.pb.go", []byte("package proto\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("passes with 3 character package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/api", 0755))
		require.NoError(t, os.WriteFile("internal/api/handler.go", []byte("package api\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("passes with 32 character package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		name32 := "abcdefghijklmnopqrstuvwxyz123456"
		require.NoError(t, os.MkdirAll(filepath.Join("internal", name32), 0755))
		require.NoError(t, os.WriteFile(filepath.Join("internal", name32, "handler.go"), fmt.Appendf(nil, "package %s\n", name32), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("passes when root package name matches directory name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		pkgDir := filepath.Join(tmpDir, "xqueue")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "chunk.go"), []byte("package xqueue\n"), 0644))

		os.Chdir(pkgDir)

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})

	t.Run("fails when root package name does not match directory name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		pkgDir := filepath.Join(tmpDir, "wrongname")
		require.NoError(t, os.MkdirAll(pkgDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "chunk.go"), []byte("package xqueue\n"), 0644))

		os.Chdir(pkgDir)

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not match directory name 'wrongname'")
	})

	t.Run("skips examples directory", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("examples/demo", 0755))
		require.NoError(t, os.WriteFile("examples/demo/main.go", []byte("package AB\n"), 0644))

		err := checkPackageNaming(config.DefaultPackageNamingPattern)
		assert.NoError(t, err)
	})
}

func TestRunGolangChecks(t *testing.T) {
	t.Run("passes with valid go project", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		createTestGoProject(t, tmpDir, 100)

		err := RunGolangChecks()
		assert.NoError(t, err)
	})

	t.Run("fails with low coverage", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		createTestGoProject(t, tmpDir, 50)

		err := RunGolangChecks()
		require.Error(t, err)
		assert.Contains(t, err.Error(), "coverage violations")
	})
}

func Test_checkCoverage(t *testing.T) {
	t.Run("passes with high coverage", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		createTestGoProject(t, tmpDir, 100)

		err := checkCoverage(coverageOptions{minCoverage: config.DefaultMinCoverage, maxUncoveredFuncLines: config.DefaultMaxUncoveredFuncLines})
		assert.NoError(t, err)
	})

	t.Run("fails with low coverage", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		createTestGoProject(t, tmpDir, 50)

		err := checkCoverage(coverageOptions{minCoverage: config.DefaultMinCoverage, maxUncoveredFuncLines: config.DefaultMaxUncoveredFuncLines})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "coverage violations")
	})

	t.Run("detects large uncovered function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		createTestGoProjectWithLargeFunc(t, tmpDir)

		err := checkCoverage(coverageOptions{minCoverage: config.DefaultMinCoverage, maxUncoveredFuncLines: config.DefaultMaxUncoveredFuncLines})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no test coverage")
		assert.Contains(t, err.Error(), "BigUntested")
	})
}

func createTestGoProject(t *testing.T, dir string, coveragePercent int) {
	t.Helper()

	goMod := `module testproject

go 1.21
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644))

	mainGo := `package main

import _ "testproject/internal/calc"

func main() {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0644))

	calcDir := filepath.Join(dir, "internal", "calc")
	require.NoError(t, os.MkdirAll(calcDir, 0755))

	calcGo := `package calc

func Add(a, b int) int {
	return a + b
}

func Subtract(a, b int) int {
	return a - b
}
`
	require.NoError(t, os.WriteFile(filepath.Join(calcDir, "calc.go"), []byte(calcGo), 0644))

	var testGo string

	if coveragePercent >= 80 {
		testGo = `package calc

import "testing"

func TestAdd(t *testing.T) {
	result := Add(2, 3)
	if result != 5 {
		t.Errorf("expected 5, got %d", result)
	}
}

func TestSubtract(t *testing.T) {
	result := Subtract(5, 3)
	if result != 2 {
		t.Errorf("expected 2, got %d", result)
	}
}
`
	} else {
		testGo = `package calc

import "testing"

func TestAdd(t *testing.T) {
	result := Add(2, 3)
	if result != 5 {
		t.Errorf("expected 5, got %d", result)
	}
}
`
	}

	require.NoError(t, os.WriteFile(filepath.Join(calcDir, "calc_test.go"), []byte(testGo), 0644))
}

func createTestGoProjectWithLargeFunc(t *testing.T, dir string) {
	t.Helper()

	goMod := `module testproject

go 1.21
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0644))

	mainGo := `package main

import _ "testproject/internal/calc"

func main() {}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0644))

	calcDir := filepath.Join(dir, "internal", "calc")
	require.NoError(t, os.MkdirAll(calcDir, 0755))

	var b strings.Builder

	b.WriteString("package calc\n\n")
	b.WriteString("func Add(a, b int) int { return a + b }\n\n")
	b.WriteString("func BigUntested() int {\n")

	for i := range 30 {
		fmt.Fprintf(&b, "\t_ = %d\n", i)
	}

	b.WriteString("\treturn 0\n}\n")

	require.NoError(t, os.WriteFile(filepath.Join(calcDir, "calc.go"), []byte(b.String()), 0644))

	testGo := `package calc

import "testing"

func TestAdd(t *testing.T) {
	result := Add(2, 3)
	if result != 5 {
		t.Errorf("expected 5, got %d", result)
	}
}
`
	require.NoError(t, os.WriteFile(filepath.Join(calcDir, "calc_test.go"), []byte(testGo), 0644))
}

func Test_checkFuncSignature(t *testing.T) {
	t.Run("passes with valid signatures", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

func doWork(a, b, c int, d string, e bool) (int, error) {
	return 0, nil
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.NoError(t, err)
	})

	t.Run("detects too many parameters", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

func doWork(a int, b int, c int, d string, e bool, f float64) int {
	return 0
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "function 'doWork' has 6 parameters (maximum 5)")
	})

	t.Run("detects too many return values", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

func doWork() (int, string, bool, error, float64, byte) {
	return 0, "", false, nil, 0.0, 0
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "function 'doWork' has 6 return values (maximum 5)")
	})

	t.Run("detects both violations", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

func doWork(a, b, c, d, e, f int) (int, string, bool, error, float64, byte) {
	return 0, "", false, nil, 0.0, 0
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "has 6 parameters")
		assert.Contains(t, err.Error(), "has 6 return values")
	})

	t.Run("skips test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

func doWork(a, b, c, d, e, f int) int {
	return 0
}
`
		require.NoError(t, os.WriteFile("main_test.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.NoError(t, err)
	})

	t.Run("skips with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `//yake:skip-test
package main

func doWork(a, b, c, d, e, f int) int {
	return 0
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.NoError(t, err)
	})

	t.Run("skips with func skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		code := `package main

//yake:skip-test
func doWork(a, b, c, d, e, f int) int {
	return 0
}
`
		require.NoError(t, os.WriteFile("main.go", []byte(code), 0644))

		err := checkFuncSignature(config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.NoError(t, err)
	})
}

func Test_findFuncSignatureViolations(t *testing.T) {
	t.Run("no violations", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		code := `package main

func doWork(a int) error {
	return nil
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findFuncSignatureViolations(path, config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.Empty(t, violations)
	})

	t.Run("grouped params counted individually", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		code := `package main

func doWork(a, b, c, d, e, f int) error {
	return nil
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findFuncSignatureViolations(path, config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "has 6 parameters")
	})

	t.Run("unnamed return values counted", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		code := `package main

func doWork() (int, string, bool, error, float64, byte) {
	return 0, "", false, nil, 0.0, 0
}
`
		require.NoError(t, os.WriteFile(path, []byte(code), 0644))

		violations := findFuncSignatureViolations(path, config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		require.Len(t, violations, 1)
		assert.Contains(t, violations[0], "has 6 return values")
	})

	t.Run("invalid go file", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "main.go")

		require.NoError(t, os.WriteFile(path, []byte("not go code"), 0644))

		violations := findFuncSignatureViolations(path, config.DefaultMaxFuncParams, config.DefaultMaxFuncResults)

		assert.Empty(t, violations)
	})
}

func Test_checkCompositeLiteral(t *testing.T) {
	t.Run("allows one field per line", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := `package test

type cfg struct {
	a int
	b int
	c int
}

func foo() cfg {
	return cfg{
		a: 1,
		b: 2,
		c: 3,
	}
}
`
		require.NoError(t, os.WriteFile("test.go", []byte(content), 0644))

		err := checkCompositeLiteral(config.DefaultMaxSingleLineFields)

		assert.NoError(t, err)
	})

	t.Run("detects multiple fields on same line", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := `package test

type cfg struct {
	a int
	b int
	c int
}

func foo() cfg {
	return cfg{
		a: 1, b: 2,
		c: 3,
	}
}
`
		require.NoError(t, os.WriteFile("test.go", []byte(content), 0644))

		err := checkCompositeLiteral(config.DefaultMaxSingleLineFields)

		assert.Error(t, err)
		assert.Contains(t, err.Error(), "2 fields on the same line")
	})

	t.Run("allows single field inline", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := `package test

type cfg struct {
	a int
}

func foo() cfg {
	return cfg{a: 1}
}
`
		require.NoError(t, os.WriteFile("test.go", []byte(content), 0644))

		err := checkCompositeLiteral(config.DefaultMaxSingleLineFields)

		assert.NoError(t, err)
	})

	t.Run("allows positional elements", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := `package test

func foo() []int {
	return []int{1, 2, 3}
}
`
		require.NoError(t, os.WriteFile("test.go", []byte(content), 0644))

		err := checkCompositeLiteral(config.DefaultMaxSingleLineFields)

		assert.NoError(t, err)
	})

	t.Run("skips file with skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		content := `//yake:skip-test
package test

type cfg struct {
	a int
	b int
}

func foo() cfg {
	return cfg{a: 1, b: 2}
}
`
		require.NoError(t, os.WriteFile("test.go", []byte(content), 0644))

		err := checkCompositeLiteral(config.DefaultMaxSingleLineFields)

		assert.NoError(t, err)
	})
}

func Test_findCompositeLiteralViolations(t *testing.T) {
	t.Run("allows all on single line", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
	c int
}

func foo() cfg {
	return cfg{a: 1, b: 2, c: 3}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, config.DefaultMaxSingleLineFields)

		assert.Empty(t, violations)
	})

	t.Run("detects multiple fields per line in multiline literal", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
	c int
}

func foo() cfg {
	return cfg{
		a: 1, b: 2,
		c: 3,
	}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, config.DefaultMaxSingleLineFields)

		assert.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "2 fields on the same line")
	})

	t.Run("no violations for proper formatting", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
}

func foo() cfg {
	return cfg{
		a: 1,
		b: 2,
	}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, config.DefaultMaxSingleLineFields)

		assert.Empty(t, violations)
	})

	t.Run("allows single line up to max fields", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
	c int
	d int
	e int
}

func foo() cfg {
	return cfg{a: 1, b: 2, c: 3, d: 4, e: 5}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, 5)

		assert.Empty(t, violations)
	})

	t.Run("rejects single line exceeding max fields", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
	c int
	d int
	e int
	f int
}

func foo() cfg {
	return cfg{a: 1, b: 2, c: 3, d: 4, e: 5, f: 6}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, 5)

		assert.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "6 fields on the same line")
	})

	t.Run("custom max allows fewer fields", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
	c int
}

func foo() cfg {
	return cfg{a: 1, b: 2, c: 3}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, 2)

		assert.NotEmpty(t, violations)
		assert.Contains(t, violations[0], "3 fields on the same line")
	})

	t.Run("custom max allows exact count", func(t *testing.T) {
		tmpDir := t.TempDir()

		content := `package test

type cfg struct {
	a int
	b int
}

func foo() cfg {
	return cfg{a: 1, b: 2}
}
`
		path := filepath.Join(tmpDir, "test.go")
		require.NoError(t, os.WriteFile(path, []byte(content), 0644))

		violations := findCompositeLiteralViolations(path, 2)

		assert.Empty(t, violations)
	})

	t.Run("nonexistent file returns nil", func(t *testing.T) {
		violations := findCompositeLiteralViolations("/non/existent/file.go", config.DefaultMaxSingleLineFields)

		assert.Nil(t, violations)
	})
}

func Test_countFields(t *testing.T) {
	tests := []struct {
		name   string
		fields *ast.FieldList
		want   int
	}{
		{
			name:   "nil fields",
			fields: nil,
			want:   0,
		},
		{
			name: "named fields",
			fields: &ast.FieldList{
				List: []*ast.Field{
					{Names: []*ast.Ident{{Name: "a"}, {Name: "b"}}},
					{Names: []*ast.Ident{{Name: "c"}}},
				},
			},
			want: 3,
		},
		{
			name: "unnamed fields",
			fields: &ast.FieldList{
				List: []*ast.Field{
					{},
					{},
				},
			},
			want: 2,
		},
		{
			name: "mixed fields",
			fields: &ast.FieldList{
				List: []*ast.Field{
					{Names: []*ast.Ident{{Name: "a"}, {Name: "b"}}},
					{},
				},
			},
			want: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := countFields(tt.fields)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_checkStuttering(t *testing.T) {
	t.Run("detects stuttering function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

func CustomerOrders() {}
`), 0644))

		err := checkStuttering()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "customer.CustomerOrders")
	})

	t.Run("detects stuttering type", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

type CustomerAddress struct{}
`), 0644))

		err := checkStuttering()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "customer.CustomerAddress")
	})

	t.Run("detects stuttering var", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

var CustomerDefault = "none"
`), 0644))

		err := checkStuttering()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "customer.CustomerDefault")
	})

	t.Run("allows type matching package name", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

type Customer struct{}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("allows non-stuttering exported names", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

func New() {}

type Address struct{}

func Orders() {}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("ignores unexported identifiers", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

func customerOrders() {}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("ignores methods", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

type Order struct{}

func (o *Order) CustomerName() string { return "" }
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("respects file skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`//yake:skip-test
package customer

func CustomerOrders() {}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("respects function skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

//yake:skip-test
func CustomerOrders() {}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("respects type skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/customer", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/customer/customer.go", []byte(`package customer

//yake:skip-test
type CustomerAddress struct{}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})

	t.Run("ignores main package", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("main.go", []byte(`package main

func main() {}
`), 0644))

		err := checkStuttering()

		assert.NoError(t, err)
	})
}

func Test_isStutteringName(t *testing.T) {
	tests := []struct {
		name     string
		ident    string
		pkgUpper string
		want     bool
	}{
		{name: "stutters", ident: "CustomerOrders", pkgUpper: "Customer", want: true},
		{name: "stutters type", ident: "CustomerAddress", pkgUpper: "Customer", want: true},
		{name: "exact match not stuttering", ident: "Customer", pkgUpper: "Customer", want: false},
		{name: "no prefix match", ident: "New", pkgUpper: "Customer", want: false},
		{name: "prefix but lowercase after", ident: "Customers", pkgUpper: "Customer", want: false},
		{name: "http stutters", ident: "HttpServer", pkgUpper: "Http", want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isStutteringName(tt.ident, tt.pkgUpper)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_checkGetterNaming(t *testing.T) {
	t.Run("detects getter with Get prefix", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

type User struct {
	name string
}

func (u *User) GetName() string {
	return u.name
}
`), 0644))

		err := checkGetterNaming()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "GetName")
		assert.Contains(t, err.Error(), "Name")
	})

	t.Run("allows getter with parameters", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

type User struct{}

func (u *User) GetField(name string) string {
	return ""
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})

	t.Run("allows getter with multiple return values", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

type User struct{}

func (u *User) GetName() (string, error) {
	return "", nil
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})

	t.Run("ignores non-method functions", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

func GetDefault() string {
	return ""
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})

	t.Run("ignores unexported methods", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

type User struct{ name string }

func (u *User) getName() string {
	return u.name
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})

	t.Run("respects skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`//yake:skip-test
package user

type User struct{ name string }

func (u *User) GetName() string {
	return u.name
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})

	t.Run("respects function skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/user", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/user/user.go", []byte(`package user

type User struct{ name string }

//yake:skip-test
func (u *User) GetName() string {
	return u.name
}
`), 0644))

		err := checkGetterNaming()

		assert.NoError(t, err)
	})
}

func Test_findStutteringViolations(t *testing.T) {
	t.Run("returns nil for unparseable file", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "bad.go")
		require.NoError(t, os.WriteFile(path, []byte("not valid go"), 0644))

		violations := findStutteringViolations(path)

		assert.Nil(t, violations)
	})
}

func Test_findGetterViolations(t *testing.T) {
	t.Run("returns nil for unparseable file", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "bad.go")
		require.NoError(t, os.WriteFile(path, []byte("not valid go"), 0644))

		violations := findGetterViolations(path)

		assert.Nil(t, violations)
	})
}

func Test_checkPrivateExportedMethods(t *testing.T) {
	t.Run("detects exported method on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/codec", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/codec/codec.go", []byte(`package codec

import "io"

type Packet interface{}

type codec struct{}

func (c *codec) WritePacket(w io.Writer, packet Packet, maxSize uint32) (int, error) {
	return 0, nil
}
`), 0644))

		err := checkPrivateExportedMethods()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "WritePacket")
		assert.Contains(t, err.Error(), "codec")
	})

	t.Run("allows unexported methods on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type service struct{}

func (s *service) run() error {
	return nil
}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("allows exported methods on public struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type Service struct{}

func (s *Service) Run() error {
	return nil
}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("allows String method on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type status struct {
	code int
}

func (s *status) String() string {
	return "ok"
}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("allows Error method on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type myError struct {
	msg string
}

func (e *myError) Error() string {
	return e.msg
}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("allows MarshalJSON on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type data struct{}

func (d *data) MarshalJSON() ([]byte, error) {
	return nil, nil
}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("allows ServeHTTP on private struct", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

import "net/http"

type handler struct{}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {}
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("detects multiple violations in same file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type worker struct{}

func (w *worker) Process() error { return nil }
func (w *worker) Execute() error { return nil }
func (w *worker) String() string { return "worker" }
`), 0644))

		err := checkPrivateExportedMethods()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "Process")
		assert.Contains(t, err.Error(), "Execute")
		assert.NotContains(t, err.Error(), "String")
	})

	t.Run("respects skip directive on file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`//yake:skip-test
package svc

type worker struct{}

func (w *worker) Start() error { return nil }
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("respects skip directive on function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type worker struct{}

//yake:skip-test
func (w *worker) Start() error { return nil }
`), 0644))

		err := checkPrivateExportedMethods()

		assert.NoError(t, err)
	})

	t.Run("handles value receiver", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/svc", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/svc/svc.go", []byte(`package svc

type worker struct{}

func (w worker) Process() error { return nil }
`), 0644))

		err := checkPrivateExportedMethods()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "Process")
	})
}

func Test_findPrivateExportedMethodViolations(t *testing.T) {
	t.Run("returns nil for unparseable file", func(t *testing.T) {
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "bad.go")
		require.NoError(t, os.WriteFile(path, []byte("not valid go"), 0644))

		violations := findPrivateExportedMethodViolations(path)

		assert.Nil(t, violations)
	})
}

func Test_extractReceiverTypeName(t *testing.T) {
	t.Run("pointer receiver", func(t *testing.T) {
		src := `package test
type foo struct{}
func (f *foo) Bar() {}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", src, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		assert.Equal(t, "foo", extractReceiverTypeName(fn))
	})

	t.Run("value receiver", func(t *testing.T) {
		src := `package test
type foo struct{}
func (f foo) Bar() {}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", src, 0)
		require.NoError(t, err)

		fn := node.Decls[1].(*ast.FuncDecl)
		assert.Equal(t, "foo", extractReceiverTypeName(fn))
	})

	t.Run("no receiver", func(t *testing.T) {
		src := `package test
func Bar() {}
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", src, 0)
		require.NoError(t, err)

		fn := node.Decls[0].(*ast.FuncDecl)
		assert.Equal(t, "", extractReceiverTypeName(fn))
	})
}

func Test_collectPrivateTypes(t *testing.T) {
	t.Run("collects private types only", func(t *testing.T) {
		src := `package test
type foo struct{}
type Bar struct{}
type baz int
`
		fset := token.NewFileSet()
		node, err := parser.ParseFile(fset, "test.go", src, 0)
		require.NoError(t, err)

		types := collectPrivateTypes(node)

		assert.True(t, types["foo"])
		assert.True(t, types["baz"])
		assert.False(t, types["Bar"])
	})
}

func Test_checkNoInit(t *testing.T) {
	t.Run("detects init function", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg.go", []byte(`package cfg

func init() {
	_ = 1
}
`), 0644))

		err := checkNoInit()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "init() function is forbidden")
		assert.Contains(t, err.Error(), "internal/cfg/cfg.go")
	})

	t.Run("allows files without init", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg.go", []byte(`package cfg

func Load() error {
	return nil
}
`), 0644))

		err := checkNoInit()

		assert.NoError(t, err)
	})

	t.Run("ignores test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg_test.go", []byte(`package cfg

func init() {
	_ = 1
}
`), 0644))

		err := checkNoInit()

		assert.NoError(t, err)
	})

	t.Run("ignores method named init", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg.go", []byte(`package cfg

type srv struct{}

func (s *srv) init() {}
`), 0644))

		err := checkNoInit()

		assert.NoError(t, err)
	})

	t.Run("respects file skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg.go", []byte(`//yake:skip-test
package cfg

func init() {}
`), 0644))

		err := checkNoInit()

		assert.NoError(t, err)
	})

	t.Run("respects per-function skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.MkdirAll("internal/cfg", 0755))
		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n"), 0644))
		require.NoError(t, os.WriteFile("internal/cfg/cfg.go", []byte(`package cfg

//yake:skip-test
func init() {}
`), 0644))

		err := checkNoInit()

		assert.NoError(t, err)
	})
}
func Test_enabled(t *testing.T) {
	t.Run("nil section defaults to enabled", func(t *testing.T) {
		assert.True(t, enabled((*config.PolicyToggle)(nil)))
		assert.True(t, enabled((*config.CoveragePolicy)(nil)))
	})

	t.Run("nil enable flag defaults to enabled", func(t *testing.T) {
		assert.True(t, enabled(&config.PolicyToggle{}))
	})

	t.Run("explicit enable values", func(t *testing.T) {
		assert.True(t, enabled(&config.PolicyToggle{Enabled: boolPtr(true)}))
		assert.False(t, enabled(&config.PolicyToggle{Enabled: boolPtr(false)}))
	})

	t.Run("honors enable across section types", func(t *testing.T) {
		assert.False(t, enabled(&config.EntryPointsPolicy{Enabled: boolPtr(false)}))
		assert.False(t, enabled(&config.PackageNamingPolicy{Enabled: boolPtr(false)}))
		assert.False(t, enabled(&config.CompositeLiteralPolicy{Enabled: boolPtr(false)}))
		assert.False(t, enabled(&config.FuncSignaturePolicy{Enabled: boolPtr(false)}))
		assert.False(t, enabled(&config.TestDurationPolicy{Enabled: boolPtr(false)}))
		assert.False(t, enabled(&config.CoveragePolicy{Enabled: boolPtr(false)}))
	})
}

func Test_resolveMaxMainLines(t *testing.T) {
	assert.Equal(t, config.DefaultMaxMainLines, resolveMaxMainLines(nil))
	assert.Equal(t, config.DefaultMaxMainLines, resolveMaxMainLines(&config.EntryPointsPolicy{}))
	assert.Equal(t, 50, resolveMaxMainLines(&config.EntryPointsPolicy{MaxMainLines: intPtr(50)}))
}

func Test_resolvePackageNamingPattern(t *testing.T) {
	assert.Equal(t, config.DefaultPackageNamingPattern, resolvePackageNamingPattern(nil))
	assert.Equal(t, config.DefaultPackageNamingPattern, resolvePackageNamingPattern(&config.PackageNamingPolicy{}))
	assert.Equal(t, "^[a-z]+$", resolvePackageNamingPattern(&config.PackageNamingPolicy{Pattern: stringPtr("^[a-z]+$")}))
}

func Test_resolveMaxFuncParamsResults(t *testing.T) {
	assert.Equal(t, config.DefaultMaxFuncParams, resolveMaxFuncParams(nil))
	assert.Equal(t, config.DefaultMaxFuncResults, resolveMaxFuncResults(nil))

	p := &config.FuncSignaturePolicy{MaxParams: intPtr(8), MaxResults: intPtr(3)}
	assert.Equal(t, 8, resolveMaxFuncParams(p))
	assert.Equal(t, 3, resolveMaxFuncResults(p))
}

func Test_resolveMaxSingleLineFields(t *testing.T) {
	assert.Equal(t, config.DefaultMaxSingleLineFields, resolveMaxSingleLineFields(nil))
	assert.Equal(t, 3, resolveMaxSingleLineFields(&config.CompositeLiteralPolicy{MaxSingleLineFields: intPtr(3)}))
}

func Test_resolveCommentRatio(t *testing.T) {
	assert.Equal(t, config.DefaultMaxCommentRatio, resolveMaxCommentRatio(nil))
	assert.Equal(t, config.DefaultMinCommentRatioLines, resolveMinCommentRatioLines(nil))

	p := &config.CommentRatioPolicy{MaxRatio: float64Ptr(40.0), MinLines: intPtr(20)}
	assert.Equal(t, 40.0, resolveMaxCommentRatio(p))
	assert.Equal(t, 20, resolveMinCommentRatioLines(p))
}

func Test_resolveMaxTestDuration(t *testing.T) {
	assert.Equal(t, config.DefaultMaxTestDuration, resolveMaxTestDuration(nil))
	assert.Equal(t, config.DefaultMaxTestDuration, resolveMaxTestDuration(&config.TestDurationPolicy{MaxDuration: stringPtr("bad")}))
	assert.Equal(t, 30*time.Second, resolveMaxTestDuration(&config.TestDurationPolicy{MaxDuration: stringPtr("30s")}))
}

func Test_resolveCoverage(t *testing.T) {
	assert.Equal(t, config.DefaultMinCoverage, resolveMinCoverage(nil))
	assert.Equal(t, config.DefaultMaxUncoveredFuncLines, resolveMaxUncoveredFuncLines(nil))
	assert.Nil(t, resolveExcludePackages(nil))
	assert.Nil(t, resolvePackageOverrides(nil))

	p := &config.CoveragePolicy{
		MinCoverage:           float64Ptr(60.0),
		MaxUncoveredFuncLines: intPtr(40),
		ExcludePackages:       []string{"internal/cmd"},
		PackageOverrides:      map[string]float64{"internal/cmd": 40.0},
	}
	assert.Equal(t, 60.0, resolveMinCoverage(p))
	assert.Equal(t, 40, resolveMaxUncoveredFuncLines(p))
	assert.Equal(t, []string{"internal/cmd"}, resolveExcludePackages(p))
	assert.Equal(t, map[string]float64{"internal/cmd": 40.0}, resolvePackageOverrides(p))
}

// buildTypedPackage type-checks src as a single-file package and returns a
// packages.Package populated with the fields redundantConversions reads. The
// file is recorded under filename so tests can exercise .pb.go and skip
// directive handling without touching disk.
func buildTypedPackage(t *testing.T, filename, src string) *packages.Package {
	t.Helper()

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, filename, src, parser.ParseComments)
	require.NoError(t, err)

	info := &types.Info{
		Types: make(map[ast.Expr]types.TypeAndValue),
	}

	conf := types.Config{Importer: importer.Default()}

	_, err = conf.Check("example", fset, []*ast.File{file}, info)
	require.NoError(t, err)

	return &packages.Package{
		Fset:      fset,
		Syntax:    []*ast.File{file},
		TypesInfo: info,
	}
}

func Test_skipPolicyDir(t *testing.T) {
	skipped := []string{"vendor", ".git", ".tmp", "target", "test", "tests", "examples"}
	for _, name := range skipped {
		t.Run(fmt.Sprintf("skips %s", name), func(t *testing.T) {
			assert.True(t, skipPolicyDir(name))
		})
	}

	kept := []string{"internal", "cmd", "pkg", "tmp", "git"}
	for _, name := range kept {
		t.Run(fmt.Sprintf("keeps %s", name), func(t *testing.T) {
			assert.False(t, skipPolicyDir(name))
		})
	}
}

func Test_redundantConversions(t *testing.T) {
	t.Run("flags string conversion of a string operand", func(t *testing.T) {
		src := "package example\n\nvar test string = \"hello\"\n\nvar _ = string(test)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		got := redundantConversions(pkg)

		require.Len(t, got, 1)
		assert.Contains(t, got[0], "redundant conversion to 'string'")
	})

	t.Run("flags identity conversion of a numeric operand", func(t *testing.T) {
		src := "package example\n\nvar u uint8 = 1\n\nvar _ = uint8(u)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		got := redundantConversions(pkg)

		require.Len(t, got, 1)
		assert.Contains(t, got[0], "redundant conversion to 'uint8'")
	})

	t.Run("flags conversion of a named type to its underlying type", func(t *testing.T) {
		// uint8(AuthenStatusPass): the named constant converted to its own
		// underlying type is an unnecessary conversion the author can drop.
		src := "package example\n\ntype AuthenStatus uint8\n\nconst AuthenStatusPass AuthenStatus = 0x01\n\nvar _ = uint8(AuthenStatusPass)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		require.Len(t, redundantConversions(pkg), 1)
		assert.Contains(t, redundantConversions(pkg)[0], "redundant conversion to 'uint8'")
	})

	t.Run("flags conversion of a named type variable to its underlying type", func(t *testing.T) {
		src := "package example\n\ntype MyString string\n\nvar m MyString = \"x\"\n\nvar _ = string(m)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		require.Len(t, redundantConversions(pkg), 1)
		assert.Contains(t, redundantConversions(pkg)[0], "redundant conversion to 'string'")
	})

	t.Run("does not flag conversion from underlying type to a named type", func(t *testing.T) {
		// AuthenStatus(u) widens uint8 to the named type: it is required, not
		// removable.
		src := "package example\n\ntype AuthenStatus uint8\n\nvar u uint8 = 1\n\nvar _ = AuthenStatus(u)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag conversion between two named types", func(t *testing.T) {
		// Converting between distinct named types with the same underlying type
		// is required and cannot be dropped.
		src := "package example\n\ntype A uint8\n\ntype B uint8\n\nvar a A = 1\n\nvar _ = B(a)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion in a return", func(t *testing.T) {
		// return uint8(h.Version & 0x0F): the uint8 result type makes the
		// conversion required.
		src := "package example\n\ntype Version uint8\n\ntype Header struct{ Version Version }\n\nfunc (h *Header) Minor() uint8 { return uint8(h.Version & 0x0F) }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion stored in a byte slice", func(t *testing.T) {
		// buf[0] = byte(h.Version): the []byte element forces the conversion.
		src := "package example\n\ntype Version uint8\n\ntype Header struct{ Version Version }\n\nfunc (h *Header) enc(buf []byte) { buf[0] = byte(h.Version) }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion as a call argument", func(t *testing.T) {
		src := "package example\n\ntype Version uint8\n\nfunc sink(uint8) {}\n\nfunc use(v Version) { sink(uint8(v)) }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion assigned to a typed target", func(t *testing.T) {
		src := "package example\n\ntype Version uint8\n\nfunc use(v Version) { var x uint8; x = uint8(v); _ = x }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion in a comparison", func(t *testing.T) {
		// data[0] != byte(AuthenStatusPass): the conversion is required to compare
		// the named constant against the byte element.
		src := "package example\n\ntype AuthenStatus uint8\n\nconst AuthenStatusPass AuthenStatus = 0x01\n\nfunc check(data []byte) bool { return data[0] != byte(AuthenStatusPass) }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag named-to-underlying conversion through a unary wrapper", func(t *testing.T) {
		// -int64(time.Hour): the minus wraps the conversion, but the int64 field
		// in the composite literal still forces it. Dropping it fails to compile.
		src := "package example\n\nimport \"time\"\n\ntype entry struct{ v int64 }\n\nvar m = map[string]entry{}\n\nfunc f() { m[\"old\"] = entry{v: -int64(time.Hour)} }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag conversion pinning an untyped shift operand", func(t *testing.T) {
		// byte((1 << n) - 1): n is a variable, so the shift's untyped-constant
		// left operand adopts byte only because of the conversion. Dropping it
		// leaves an int, which breaks the following byte-and.
		src := "package example\n\nfunc f(n int, b byte) bool { mask := byte((1 << n) - 1); return (b & mask) == 0 }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag string to byte slice conversion", func(t *testing.T) {
		src := "package example\n\nvar s string = \"x\"\n\nvar _ = []byte(s)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag byte slice to string conversion", func(t *testing.T) {
		src := "package example\n\nvar b []byte\n\nvar _ = string(b)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag an ordinary function call", func(t *testing.T) {
		src := "package example\n\nfunc id(s string) string { return s }\n\nvar _ = id(\"x\")\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag conversion of an untyped constant literal", func(t *testing.T) {
		// byte('\n') pins the untyped rune's type; it is not redundant.
		src := "package example\n\nvar _ = byte('\\n')\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("does not flag conversion of a typed constant", func(t *testing.T) {
		// Constant operands are never flagged, even when already typed.
		src := "package example\n\nconst c byte = 2\n\nvar _ = byte(c)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("flags identity conversion of a named type to itself", func(t *testing.T) {
		src := "package example\n\ntype Celsius float64\n\nvar c Celsius = 1\n\nvar _ = Celsius(c)\n"
		pkg := buildTypedPackage(t, "example.go", src)

		require.Len(t, redundantConversions(pkg), 1)
		assert.Contains(t, redundantConversions(pkg)[0], "redundant conversion to 'example.Celsius'")
	})

	t.Run("skips generated protobuf files", func(t *testing.T) {
		src := "package example\n\nvar test string = \"hello\"\n\nvar _ = string(test)\n"
		pkg := buildTypedPackage(t, "service.pb.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})

	t.Run("honors the skip directive", func(t *testing.T) {
		src := "//yake:skip-test\npackage example\n\nvar test string = \"hello\"\n\nvar _ = string(test)\n"

		// hasSkipDirective reads the file from disk, so write it to a temp dir
		// and record that path in the package.
		dir := t.TempDir()
		path := filepath.Join(dir, "example.go")
		require.NoError(t, os.WriteFile(path, []byte(src), 0644))

		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, src, parser.ParseComments)
		require.NoError(t, err)

		info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}
		conf := types.Config{Importer: importer.Default()}
		_, err = conf.Check("example", fset, []*ast.File{file}, info)
		require.NoError(t, err)

		skipPkg := &packages.Package{Fset: fset, Syntax: []*ast.File{file}, TypesInfo: info}

		assert.Empty(t, redundantConversions(skipPkg))
	})

	t.Run("returns nil when type info is missing", func(t *testing.T) {
		assert.Nil(t, redundantConversions(&packages.Package{}))
	})
}

func Test_conversionViolation(t *testing.T) {
	t.Run("ignores a variadic spread call", func(t *testing.T) {
		src := "package example\n\nfunc variadic(xs ...int) {}\n\nfunc caller(xs []int) { variadic(xs...) }\n"
		pkg := buildTypedPackage(t, "example.go", src)

		assert.Empty(t, redundantConversions(pkg))
	})
}

func Test_checkRedundantConversion(t *testing.T) {
	t.Run("detects a redundant conversion in a real module", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.25\n"), 0644))
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\nfunc main() {\n\tvar s string = \"x\"\n\t_ = string(s)\n}\n"), 0644))

		err := checkRedundantConversion()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "redundant type conversion")
		assert.Contains(t, err.Error(), "main.go")
	})

	t.Run("detects a named type converted to its underlying type", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.25\n"), 0644))
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\ntype Status uint8\n\nconst StatusPass Status = 0x01\n\nfunc main() {\n\t_ = uint8(StatusPass)\n}\n"), 0644))

		err := checkRedundantConversion()

		require.Error(t, err)
		assert.Contains(t, err.Error(), "redundant conversion to 'uint8'")
	})

	t.Run("passes a module with only necessary conversions", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		require.NoError(t, os.WriteFile("go.mod", []byte("module example.com/test\n\ngo 1.25\n"), 0644))
		// Status(u) widens uint8 to the named type: a required conversion.
		require.NoError(t, os.WriteFile("main.go", []byte("package main\n\ntype Status uint8\n\nfunc main() {\n\tvar u uint8 = 1\n\t_ = Status(u)\n}\n"), 0644))

		assert.NoError(t, checkRedundantConversion())
	})
}

func Benchmark_redundantConversions(b *testing.B) {
	src := "package example\n\nvar test string = \"hello\"\n\nvar u uint8 = 1\n\nvar _ = string(test)\n\nvar _ = uint8(u)\n"

	fset := token.NewFileSet()

	file, err := parser.ParseFile(fset, "example.go", src, parser.ParseComments)
	if err != nil {
		b.Fatal(err)
	}

	info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}

	conf := types.Config{Importer: importer.Default()}
	if _, err := conf.Check("example", fset, []*ast.File{file}, info); err != nil {
		b.Fatal(err)
	}

	pkg := &packages.Package{Fset: fset, Syntax: []*ast.File{file}, TypesInfo: info}

	b.ReportAllocs()

	for b.Loop() {
		_ = redundantConversions(pkg)
	}
}

func Fuzz_redundantConversions(f *testing.F) {
	f.Add("package example\n\nvar test string = \"x\"\n\nvar _ = string(test)\n")
	f.Add("package example\n\nvar u uint8 = 1\n\nvar _ = uint8(u)\n")
	f.Add("package example\n\ntype T uint8\n\nvar _ = uint8(T(1))\n")

	f.Fuzz(func(_ *testing.T, src string) {
		fset := token.NewFileSet()

		file, err := parser.ParseFile(fset, "example.go", src, parser.ParseComments)
		if err != nil {
			return
		}

		info := &types.Info{Types: make(map[ast.Expr]types.TypeAndValue)}

		conf := types.Config{
			Importer: importer.Default(),
			Error:    func(error) {},
		}

		// Ignore type errors: fuzzing feeds arbitrary source, and partial type
		// info must never make redundantConversions panic.
		_, _ = conf.Check("example", fset, []*ast.File{file}, info)

		pkg := &packages.Package{Fset: fset, Syntax: []*ast.File{file}, TypesInfo: info}

		_ = redundantConversions(pkg)
	})
}

const overCommentedFile = `package store

import "strings"

// Separator delimits the segments of a storage key. Entity prefixes and
// their identifiers are joined with it, matching the slash-delimited schema in
// the design document. Identifiers that become key segments must not contain
// it, or prefix scans would mis-split the key.
const Separator = "/"

// Key joins segments into a single storage key with the slash separator. The
// first segment is the entity prefix (for example "doc" or "lock"); the rest
// are the identifying components in schema order.
func Key(segments ...string) []byte {
	return []byte(strings.Join(segments, Separator))
}

// SplitKey reverses Key, returning the ordered segments of a stored key.
func SplitKey(key []byte) []string {
	return strings.Split(string(key), Separator)
}
`

const skipDirectiveOverCommentedFile = `//yake:skip-test
package store

import "strings"

// Separator delimits the segments of a storage key. Entity prefixes and
// their identifiers are joined with it, matching the slash-delimited schema in
// the design document. Identifiers that become key segments must not contain
// it, or prefix scans would mis-split the key.
const Separator = "/"

// Key joins segments into a single storage key with the slash separator. The
// first segment is the entity prefix (for example "doc" or "lock"); the rest
// are the identifying components in schema order.
func Key(segments ...string) []byte {
	return []byte(strings.Join(segments, Separator))
}

// SplitKey reverses Key, returning the ordered segments of a stored key.
func SplitKey(key []byte) []string {
	return strings.Split(string(key), Separator)
}
`

const wellBalancedFile = `package store

import "strings"

const Separator = "/"

// Key joins segments into a single storage key.
func Key(segments ...string) []byte {
	return []byte(strings.Join(segments, Separator))
}

func SplitKey(key []byte) []string {
	return strings.Split(string(key), Separator)
}

func Join(a, b string) string {
	return strings.Join([]string{a, b}, Separator)
}
`

func Test_checkCommentRatio(t *testing.T) {
	t.Run("flags file with too many comments", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("store.go", []byte(overCommentedFile), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "store.go")
	})

	t.Run("allows well-balanced file", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("store.go", []byte(wellBalancedFile), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("exempts doc.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("doc.go", []byte(overCommentedFile), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("exempts test files", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("store_test.go", []byte(overCommentedFile), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("skips files below minimum line count", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("tiny.go", []byte("package store\n\n// a single documented constant\nconst A = 1\n"), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("honors the skip directive", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)
		require.NoError(t, os.WriteFile("store.go", []byte(skipDirectiveOverCommentedFile), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("counts inline comment lines as code", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		src := `package store

func A() int { return 1 } // one
func B() int { return 2 } // two
func C() int { return 3 } // three
func D() int { return 4 } // four
func E() int { return 5 } // five
func F() int { return 6 } // six
func G() int { return 7 } // seven
func H() int { return 8 } // eight
`

		require.NoError(t, os.WriteFile("store.go", []byte(src), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("flags package doc comment above package clause", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		src := `// Package config loads configuration from flags and an optional file only.
// Environment-variable configuration is intentionally not supported.
package config

func A() int { return 1 }
`

		require.NoError(t, os.WriteFile("store.go", []byte(src), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "package doc comment must live in doc.go")
	})

	t.Run("allows package doc comment in doc.go", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		src := `// Package config loads configuration from flags and an optional file only.
// Environment-variable configuration is intentionally not supported.
package config
`

		require.NoError(t, os.WriteFile("doc.go", []byte(src), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})

	t.Run("allows detached header comment above package", func(t *testing.T) {
		tmpDir := t.TempDir()
		originalDir, _ := os.Getwd()
		defer os.Chdir(originalDir)

		os.Chdir(tmpDir)

		src := `//go:build linux

package store

func A() int { return 1 }
`

		require.NoError(t, os.WriteFile("store.go", []byte(src), 0644))

		err := checkCommentRatio(config.DefaultMaxCommentRatio, config.DefaultMinCommentRatioLines)

		assert.NoError(t, err)
	})
}
