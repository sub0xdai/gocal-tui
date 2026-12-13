package policy_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const modulePrefix = "github.com/sub0xdai/gocal-tui/"

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("go.mod not found above %s", wd)
		}
		dir = parent
	}
}

func walkGoFiles(t *testing.T, root string, fn func(relPath, absPath string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "bin" || name == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		fn(filepath.ToSlash(rel), path)
		return nil
	})
	if err != nil {
		t.Fatalf("walk go files: %v", err)
	}
}

func TestNoCommentsInGoCode(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	walkGoFiles(t, root, func(rel, abs string) {
		f, err := parser.ParseFile(fset, abs, nil, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if strings.HasPrefix(c.Text, "//go:") || strings.Contains(c.Text, "@waiver") {
					continue
				}
				pos := fset.Position(c.Pos())
				t.Errorf("%s:%d: comments are prohibited in Go code", rel, pos.Line)
			}
		}
	})
}

func TestDependencyDirection(t *testing.T) {
	allowed := map[string]map[string]bool{
		"internal/config":   {},
		"internal/model":    {},
		"internal/eventdoc": {"internal/model": true},
		"internal/nlp":      {"internal/model": true},
		"internal/store":    {"internal/model": true},
		"internal/todotxt":  {"internal/model": true},
		"internal/auth":     {"internal/config": true},
		"internal/gcal":     {"internal/model": true},
		"internal/sync":     {"internal/model": true},
		"internal/tui": {
			"internal/eventdoc": true,
			"internal/model":    true,
			"internal/nlp":      true,
			"internal/sync":     true,
		},
		"internal/policy": {},
	}

	root := repoRoot(t)
	fset := token.NewFileSet()
	walkGoFiles(t, root, func(rel, abs string) {
		if strings.HasSuffix(rel, "_test.go") {
			return
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		if pkg == "cmd/gocal" {
			return
		}
		perm, known := allowed[pkg]
		if !known {
			t.Errorf("%s: package %q is not registered in dependency rules", rel, pkg)
			return
		}
		f, err := parser.ParseFile(fset, abs, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if !strings.HasPrefix(p, modulePrefix) {
				continue
			}
			target := strings.TrimPrefix(p, modulePrefix)
			if !perm[target] {
				t.Errorf("%s: forbidden import %q from package %q", rel, target, pkg)
			}
		}
	})
}

func TestNoGoogleAPITypesEscapeGCal(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	walkGoFiles(t, root, func(rel, abs string) {
		if strings.HasSuffix(rel, "_test.go") {
			return
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		f, err := parser.ParseFile(fset, abs, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		if pkg != "internal/gcal" {
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if strings.HasPrefix(p, "google.golang.org/api/") {
					t.Errorf("%s: google API import %q must stay inside internal/gcal", rel, p)
				}
			}
			return
		}
		checkNoExternalCalendarTypesInExports(t, fset, rel, f)
	})
}

func checkNoExternalCalendarTypesInExports(
	t *testing.T,
	fset *token.FileSet,
	rel string,
	f *ast.File,
) {
	t.Helper()
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || !fn.Name.IsExported() {
			continue
		}
		ast.Inspect(fn.Type, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && id.Name == "calendar" {
				pos := fset.Position(sel.Pos())
				t.Errorf("%s:%d: exported func %s leaks calendar.%s", rel, pos.Line, fn.Name, sel.Sel)
			}
			return true
		})
	}
}

func TestFalliblePackagesExportTypedErrors(t *testing.T) {
	required := []string{
		"internal/config",
		"internal/eventdoc",
		"internal/model",
		"internal/nlp",
		"internal/store",
		"internal/todotxt",
		"internal/auth",
		"internal/gcal",
		"internal/tui",
	}
	found := make(map[string]bool, len(required))
	root := repoRoot(t)
	fset := token.NewFileSet()
	walkGoFiles(t, root, func(rel, abs string) {
		if strings.HasSuffix(rel, "_test.go") {
			return
		}
		pkg := filepath.ToSlash(filepath.Dir(rel))
		f, err := parser.ParseFile(fset, abs, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		if fileExportsSentinelError(f) {
			found[pkg] = true
		}
	})
	for _, pkg := range required {
		if !found[pkg] {
			t.Errorf("package %q must export at least one Err* sentinel error", pkg)
		}
	}
}

func fileExportsSentinelError(f *ast.File) bool {
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for _, name := range vs.Names {
				if strings.HasPrefix(name.Name, "Err") && name.IsExported() {
					return true
				}
			}
		}
	}
	return false
}

func TestNoPlanOrArchiveBloat(t *testing.T) {
	forbiddenDirs := map[string]bool{
		"plans":    true,
		"plan":     true,
		"archive":  true,
		"archives": true,
		"handoffs": true,
	}
	forbiddenFiles := map[string]bool{
		"handoff.md": true,
		"plan.md":    true,
		"prd.md":     true,
	}
	root := repoRoot(t)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		name := d.Name()
		lower := strings.ToLower(name)
		if d.IsDir() {
			if name == ".git" || name == "bin" || name == ".pi" {
				return filepath.SkipDir
			}
			if forbiddenDirs[lower] {
				rel, _ := filepath.Rel(root, path)
				t.Errorf("forbidden plan/archive directory: %s", rel)
				return filepath.SkipDir
			}
			return nil
		}
		if forbiddenFiles[lower] || strings.HasSuffix(lower, "_plan.md") ||
			strings.HasSuffix(lower, "-plan.md") {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("forbidden living plan/handoff file: %s", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repo: %v", err)
	}
}
