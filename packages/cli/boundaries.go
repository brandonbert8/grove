package cli

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// PackageBoundaryResult is the report produced by the framework package
// boundary check.
type PackageBoundaryResult struct {
	Problems []string
}

var frameworkPackageBoundaries = map[string]map[string]bool{
	"core":       {"middleware": true, "metrics": true, "pipes": true, "auth": true, "cli": true, "grovtest": true, "openapi": true},
	"router":     {"core": true, "di": true, "config": true},
	"di":         {"auth": true, "config": true, "core": true, "grovtest": true, "logger": true, "metrics": true, "middleware": true, "openapi": true, "pipes": true, "router": true, "validate": true},
	"config":     {"core": true, "di": true, "logger": true, "middleware": true, "metrics": true, "openapi": true, "pipes": true, "router": true, "validate": true},
	"logger":     {"core": true, "di": true, "middleware": true, "metrics": true, "openapi": true, "pipes": true, "router": true, "validate": true},
	"middleware": {"auth": true, "cli": true, "core": true, "grovtest": true, "metrics": true, "openapi": true, "pipes": true},
	"metrics":    {"auth": true, "cli": true, "config": true, "core": true, "di": true, "grovtest": true, "openapi": true, "pipes": true},
	"pipes":      {"auth": true, "cli": true, "config": true, "di": true, "core": true, "grovtest": true, "logger": true, "metrics": true, "middleware": true, "openapi": true},
	"auth":       {"cli": true, "config": true, "di": true, "grovtest": true, "logger": true, "metrics": true, "middleware": true, "openapi": true, "pipes": true},
	"grovtest":   {"auth": true, "cli": true, "logger": true, "metrics": true, "middleware": true, "openapi": true, "pipes": true},
	"openapi":    {"auth": true, "cli": true, "config": true, "di": true, "grovtest": true, "logger": true, "metrics": true, "middleware": true, "pipes": true},
	"cli":        {"auth": true, "config": true, "core": true, "di": true, "grovtest": true, "logger": true, "metrics": true, "middleware": true, "openapi": true, "pipes": true, "router": true},
}

// CheckPackageBoundaries verifies the framework's dependency direction using
// the import graph visible to Go tools, without requiring a build or a plugin.
func CheckPackageBoundaries(dir string) (PackageBoundaryResult, error) {
	_, module, err := findModuleRoot(dir)
	if err != nil {
		return PackageBoundaryResult{}, err
	}
	packagesDir := filepath.Join(dir, "packages")
	if _, err := os.Stat(packagesDir); err != nil {
		if os.IsNotExist(err) {
			return PackageBoundaryResult{}, nil
		}
		return PackageBoundaryResult{}, err
	}

	fset := token.NewFileSet()
	var problems []string
	err = filepath.WalkDir(packagesDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(packagesDir, path)
		if err != nil {
			return err
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		if len(parts) < 2 {
			return nil
		}
		from := parts[0]
		forbidden := frameworkPackageBoundaries[from]
		if len(forbidden) == 0 {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return nil
		}
		for _, spec := range file.Imports {
			importPath := strings.Trim(spec.Path.Value, `"`)
			prefix := module + "/packages/"
			if !strings.HasPrefix(importPath, prefix) {
				continue
			}
			to := strings.TrimPrefix(importPath, prefix)
			if strings.ContainsRune(to, '/') {
				to = strings.SplitN(to, "/", 2)[0]
			}
			if forbidden[to] {
				relPath, _ := filepath.Rel(dir, path)
				problems = append(problems, fmt.Sprintf("%s imports forbidden package %q (boundary: %s)", filepath.ToSlash(relPath), to, from))
			}
		}
		return nil
	})
	if err != nil {
		return PackageBoundaryResult{}, err
	}
	sort.Strings(problems)
	return PackageBoundaryResult{Problems: problems}, nil
}
