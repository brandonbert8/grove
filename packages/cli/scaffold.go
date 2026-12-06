package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/brandonbert8/grove/packages/cli/ui"
)

// ExistsError reports a taken destination. Commands map it to an
// actionable block (choose another name or --force).
type ExistsError struct {
	Path string
}

// Error implements error.
func (e *ExistsError) Error() string {
	return fmt.Sprintf("directory %s already exists", e.Path)
}

// ScaffoldOptions tunes the generated project. The zero value reproduces
// the minimal scaffold (port 3000, no docs, no isolation, no .env).
type ScaffoldOptions struct {
	// ModulePath overrides the module path derived from name. The
	// destination directory is still derived from name.
	ModulePath string
	// Port is written to .env.example/.env (and used in next steps).
	Port int
	// OpenAPI mounts a JSON spec at /openapi.json.
	OpenAPI bool
	// Isolation enables NestJS-style module encapsulation.
	Isolation bool
	// WriteEnv also writes a ready-to-run .env (gitignored).
	WriteEnv bool
}

// Scaffold creates a minimal Grove project returning every file written
// as CREATE changes (sorted, stable output).
//
// name accepts three shapes (like `go` tooling):
//   - plain "myapp" → dir parent/myapp, module "myapp";
//   - module path "github.com/foo/bar" → dir parent/bar, module "github.com/foo/bar";
//   - absolute "/tmp/myapp" → dir as given, module "myapp".
//
// groveVersion is the resolved framework version for go.mod (see
// ResolveGroveVersion). Without force, an existing directory aborts
// with *ExistsError; --force replaces it.
func Scaffold(parentDir, name string, force bool, groveVersion string) (string, []ui.FileChange, error) {
	return ScaffoldWithOptions(parentDir, name, force, groveVersion, ScaffoldOptions{})
}

// ScaffoldWithOptions is Scaffold plus the wizard's configuration
// choices (module path, port, docs, isolation).
func ScaffoldWithOptions(parentDir, name string, force bool, groveVersion string, opts ScaffoldOptions) (string, []ui.FileChange, error) {
	base, modPath, err := resolveBase(parentDir, name)
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(opts.ModulePath) != "" {
		modPath = strings.TrimSpace(opts.ModulePath)
	}
	port := opts.Port
	if port <= 0 {
		port = 3000
	}
	if _, err := os.Stat(base); err == nil {
		if !force {
			return "", nil, &ExistsError{Path: base}
		}
		if err := os.RemoveAll(base); err != nil {
			return "", nil, err
		}
	}
	dirs := []string{
		base,
		filepath.Join(base, "modules", "hello"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", nil, err
		}
	}
	modName := filepath.Base(base)
	env := fmt.Sprintf("PORT=%d\nLOG_LEVEL=info\n", port)
	files := map[string]string{
		"go.mod":                      scaffoldGoMod(modPath, groveVersion),
		"main.go":                     scaffoldMain(modPath, opts),
		".env.example":                env,
		".gitignore":                  ".env\n",
		"modules/hello/module.go":     scaffoldHelloModule(),
		"modules/hello/service.go":    scaffoldHelloService(),
		"modules/hello/controller.go": scaffoldHelloController(),
		"grove.arch.yaml":             scaffoldArchYAML(),
		"README.md":                   scaffoldREADME(modName),
	}
	if opts.WriteEnv {
		files[".env"] = env
	}
	changes, err := writeFilesCollect(base, files)
	if err != nil {
		return "", nil, err
	}
	return base, rebase(base, changes), nil
}

// resolveBase computes the destination dir and module path without
// touching disk. Commands use it to fail fast (e.g. existing dir)
// before slow steps like version resolution.
func resolveBase(parentDir, name string) (base, modPath string, err error) {
	if strings.TrimSpace(name) == "" {
		return "", "", &UsageError{Msg: "project name must not be empty"}
	}
	if parentDir == "" {
		parentDir, err = os.Getwd()
		if err != nil {
			return "", "", err
		}
	}
	switch {
	case filepath.IsAbs(name):
		base, modPath = name, filepath.Base(name)
	case strings.Contains(name, "/"):
		modPath = strings.TrimSuffix(name, "/")
		base = filepath.Join(parentDir, filepath.Base(modPath))
	default:
		base, modPath = filepath.Join(parentDir, name), name
	}
	if modPath == "" || modPath == "." || modPath == "/" ||
		filepath.VolumeName(modPath) != "" || hasParentRef(modPath) ||
		isFilesystemRoot(base) {
		return "", "", &UsageError{Msg: fmt.Sprintf("invalid project name %q", name)}
	}
	if !filepath.IsAbs(name) && !withinDir(parentDir, base) {
		return "", "", &UsageError{Msg: fmt.Sprintf("project %q escapes the parent directory", name)}
	}
	return base, modPath, nil
}

// hasParentRef reports whether path contains a ".." element, which would
// let a relative project name walk outside its parent (and a --force run
// delete an unrelated directory).
func hasParentRef(path string) bool {
	for _, part := range strings.FieldsFunc(path, func(r rune) bool {
		return r == '/' || r == '\\'
	}) {
		if part == ".." {
			return true
		}
	}
	return false
}

// isFilesystemRoot rejects destinations whose parent is themselves, such
// as "/", `C:\`, or a UNC share root. Scaffolding into a root would make
// --force remove far more than the project directory.
func isFilesystemRoot(path string) bool {
	clean := filepath.Clean(path)
	return clean == "" || filepath.Dir(clean) == clean
}

// withinDir guarantees that child stays strictly below parent.
func withinDir(parent, child string) bool {
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	childAbs, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writeFilesCollect writes files, reporting CREATE per new file and SKIP
// per existing one (never overwrites). Keys sort for stable output.
func writeFilesCollect(dir string, files map[string]string) ([]ui.FileChange, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []ui.FileChange
	for _, rel := range keys {
		p := filepath.Join(dir, rel)
		if _, err := os.Stat(p); err == nil {
			out = append(out, ui.FileChange{Action: ui.Skip, Path: rel})
			continue
		}
		if err := os.WriteFile(p, []byte(files[rel]), 0o644); err != nil {
			return nil, err
		}
		out = append(out, ui.FileChange{Action: ui.Create, Path: rel})
	}
	return out, nil
}

// scaffoldGoMod returns the go.mod for a scaffolded project, pinning a
// resolved framework version (see ResolveGroveVersion) — never a tag
// that might not exist.
func scaffoldGoMod(module, groveVersion string) string {
	return fmt.Sprintf(`module %s

go 1.26.0

require github.com/brandonbert8/grove %s
`, module, groveVersion)
}

// scaffoldMain returns main.go for a scaffolded project, importing the
// hello module through the project's own module path.
func scaffoldMain(module string, opts ScaffoldOptions) string {
	openapiImport := ""
	openapiMount := ""
	if opts.OpenAPI {
		openapiImport = "\n\t\"github.com/brandonbert8/grove/packages/openapi\""
		openapiMount = fmt.Sprintf("\n\topenapi.Mount(app, \"/openapi.json\", openapi.Info{\n\t\tTitle:   %q,\n\t\tVersion: \"1.0.0\",\n\t})\n", filepath.Base(module))
	}
	isolation := "\t// Opt into NestJS-style module encapsulation (default in v1):\n\t// app.EnableModuleIsolation()"
	if opts.Isolation {
		isolation = "\t// NestJS-style module encapsulation: modules only see their own\n" +
			"\t// providers, imports' exports and @Global exports.\n" +
			"\tapp.EnableModuleIsolation()"
	}
	return fmt.Sprintf(`package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/middleware"%s

	"%s/modules/hello"
	// grove:imports
)

// This file was generated by `+"`grove new`"+`. It wires the stock
// middleware chain and the example hello module with a /healthz probe.

func main() {
	// MustNew fails fast on unreadable/invalid configuration instead of
	// silently falling back to development defaults.
	app := grove.MustNew()
	app.Router.Use(middleware.DefaultChain(app.Logger)...)
	app.Router.Use(grove.RequestScope(app))
	// NestJS-style globals (the APP_GUARD / APP_INTERCEPTOR equivalent):
	// app.UseGuards(grove.GuardFunc(requireAuth))
	// app.UseInterceptors(grove.WrapData())

	// Robust boot defaults: audit the module graph, then eagerly build
	// every lazy singleton before the server accepts traffic. Wiring
	// problems become startup failures, never first-request 500s.
	app.ValidateOnStart()
	app.WarmProvidersOnStart()

	// v1 defaults: fail fast on duplicate providers and invalid exports,
	// version APIs under /v1 while keeping probes unprefixed (NestJS
	// setGlobalPrefix).
	app.EnableStrictProviders()
	app.EnableExportScoping()
%s
	app.SetGlobalPrefix("/v1", "/healthz", "/openapi.json")
	app.MustRegisterDefs(
		hello.Module,
		grove.HealthModule(""),
		// grove:modules
	)
	if err := app.VerifyExports(); err != nil {
		panic(err)
	}
%s
	if err := app.Listen(); err != nil {
		panic(err)
	}
}
`, openapiImport, module, isolation, openapiMount)
}

// scaffoldArchYAML returns a starter architecture contract. Keeping
// module imports explicit makes boundaries reviewable as the app grows.
func scaffoldArchYAML() string {
	return `# Architecture contract enforced by grove doctor and grove check.
# Document which modules may import which as the app grows, for example:
#
# modules:
#   hello:
#     allow_imports: [shared]
#
# Import cycles are rejected by default.
forbid_cycles: true
`
}

// scaffoldREADME describes the generated layout and the maintainability
// gate so new contributors know how to keep the project healthy.
func scaffoldREADME(modName string) string {
	return "# " + modName + "\n\n" +
		"Created with `grove new " + modName + "`.\n\n" +
		"## Layout\n\n" +
		"- `main.go` — boot, middleware and module registration.\n" +
		"- `modules/<name>/` — one package per feature (module, service, controller).\n" +
		"- `grove.arch.yaml` — architecture contract checked by `grove doctor`.\n\n" +
		"## Development\n\n" +
		"```\n" +
		"go mod tidy\n" +
		"go run .\n" +
		"grove check   # gofmt + vet + tests + architecture audit\n" +
		"```\n"
}

// scaffoldHelloModule returns the example module wiring.
func scaffoldHelloModule() string {
	return `// Package hello is an example Grove module.
package hello

import grove "github.com/brandonbert8/grove/packages/core"

// Module wires the hello service and controller.
var Module = &grove.ModuleDef{
	Name: "hello",
	Providers: []grove.Provider{
		grove.Singleton(NewService),
	},
	Build: grove.Build(NewController, func(ctrl *Controller) grove.ControllerDef {
		// Empty path mounts exactly at the prefix: GET /hello.
		return grove.Routes("/hello",
			grove.GET("", ctrl.Greet, grove.WithSummary("Greet")),
		).WithTags("hello")
	}),
}
`
}

// scaffoldHelloService returns the example service.
func scaffoldHelloService() string {
	return `package hello

// Service holds hello business logic.
type Service struct{ message string }

// NewService builds the hello Service.
func NewService() *Service { return &Service{message: "Hello Grove"} }

// Message returns the greeting.
func (s *Service) Message() string { return s.message }
`
}

// scaffoldHelloController returns the example controller
// (the @Controller() equivalent for the hello module).
func scaffoldHelloController() string {
	return `package hello

import "github.com/brandonbert8/grove/packages/router"

// Controller serves hello routes.
type Controller struct{ svc *Service }

// NewController builds a Controller with constructor injection.
func NewController(svc *Service) *Controller { return &Controller{svc: svc} }

// Greet answers GET /hello.
func (c *Controller) Greet(ctx router.Context) error {
	return ctx.JSON(200, map[string]string{"message": c.svc.Message()})
}
`
}
