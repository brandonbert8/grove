package cli

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// LintResult is the `grove lint` report.
type LintResult struct {
	Warnings []string
}

// lintFile is one parsed source file plus the docs flags discovered while
// scanning it. Docs coverage is evaluated per package: route tables
// (module.go) and controllers (controller.go) often live in different
// files of the same package, so a per-file heuristic produced false
// positives for `grove generate`.
type lintFile struct {
	path      string
	pkgDir    string
	usesGrove bool
}

// docsFlags records which documentation helpers a package uses anywhere.
type docsFlags struct {
	summary   bool
	responses bool
}

// Lint audits the project: go.mod presence plus heuristic docs checks.
// A package that declares routes must document them with a summary and at
// least one response somewhere in the package (grove.WithSummary/
// WithOperation and grove.WithResponses / openapi.WithResponse / ...).
// It is a fast AST scan, not a full docs-coverage vet: use
// openapi.Lint(app) in tests for authoritative per-route coverage.
func Lint(dir string) (LintResult, error) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return LintResult{}, fmt.Errorf("no go.mod in %s", dir)
	}
	var out []string
	fset := token.NewFileSet()
	docs := make(map[string]*docsFlags)
	var files []lintFile
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if shouldSkipScanDir(dir, path, info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		pkgDir := filepath.Dir(path)
		flags := docs[pkgDir]
		if flags == nil {
			flags = &docsFlags{}
			docs[pkgDir] = flags
		}
		usesGrove := false
		ast.Inspect(src, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel == nil {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); ok && id.Name == "grove" {
				usesGrove = true
			}
			switch sel.Sel.Name {
			case "WithSummary":
				flags.summary = true
			case "WithOperation":
				// WithOperation bundles a summary and responses.
				flags.summary = true
				flags.responses = true
			case "WithResponses", "WithResponse", "WithResponseSchema":
				flags.responses = true
			}
			return true
		})
		files = append(files, lintFile{path: path, pkgDir: pkgDir, usesGrove: usesGrove})
		return nil
	})
	for _, f := range files {
		// Only controller-shaped files that actually import grove are
		// checked; docs may live in module.go of the same package.
		if !f.usesGrove || !strings.Contains(strings.ToLower(filepath.Base(f.path)), "controller") {
			continue
		}
		rel, _ := filepath.Rel(dir, f.path)
		flags := docs[f.pkgDir]
		if flags == nil || !flags.summary {
			out = append(out, rel+": controller without grove.WithSummary (docs coverage)")
		}
		if flags == nil || !flags.responses {
			out = append(out, rel+": controller without response docs (grove.WithResponses/openapi.WithResponse)")
		}
	}
	return LintResult{Warnings: out}, nil
}

// shouldSkipScanDir filters generated, vendored, and hidden directories so
// large projects are not scanned through dependencies or VCS metadata.
func shouldSkipScanDir(root, path, name string) bool {
	if path == root {
		return false
	}
	if skipGraphDir(name) {
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")
}

// WireResult is the `grove wire` report.
type WireResult struct {
	Providers int
	Warnings  []string
}

// WireCheck heuristically counts grove.Provide* wiring calls.
// It is a smoke scan (counts providers, warns when none found), not a
// duplicate-key prover: duplicate registration fails fast at runtime in
// ModuleDef.Register with module+provider names.
func WireCheck(dir string) (WireResult, error) {
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return WireResult{}, fmt.Errorf("no go.mod in %s", dir)
	}
	providers := 0
	var warnings []string
	fset := token.NewFileSet()
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		if info.IsDir() {
			if shouldSkipScanDir(dir, path, info.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return nil
		}
		ast.Inspect(src, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "grove" && isProviderCtor(sel.Sel.Name) {
					providers++
				}
			}
			return true
		})
		return nil
	})
	if providers == 0 {
		warnings = append(warnings, "no grove.Provide/Singleton/Transient calls found (nothing to wire)")
	}
	return WireResult{Providers: providers, Warnings: warnings}, nil
}

// isProviderCtor reports whether name is one of the package-level provider
// constructors (Provide*, Singleton, Transient, and their Err variants).
func isProviderCtor(name string) bool {
	if strings.HasPrefix(name, "Provide") {
		return true
	}
	switch name {
	case "Singleton", "SingletonErr", "Transient", "TransientErr":
		return true
	}
	return false
}
