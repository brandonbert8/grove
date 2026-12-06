package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/brandonbert8/grove/packages/cli/ui"
)

// validName constrains generated package/module names to safe Go identifiers.
var validName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// GenerateResult is one generator run: file operations for the renderer
// plus warning notices (manual steps). Nothing prints here.
type GenerateResult struct {
	Changes []ui.FileChange
	Notices []string
}

// GenerateOptions tunes a generator. The zero value matches the classic
// output, so existing callers keep the same behavior.
type GenerateOptions struct {
	// CRUD expands `resource` into a full REST slice: list, get, create,
	// update and delete with path params, validation and a smoke test.
	CRUD bool
}

// Generate runs `grove generate <kind> <name>` with the default options.
func Generate(rootDir, kind, name string) (GenerateResult, error) {
	return GenerateWithOptions(rootDir, kind, name, GenerateOptions{})
}

// GenerateWithOptions runs one generator inside the project found above
// rootDir. Invalid names/kinds are UsageErrors (exit 2); anything else is
// a runtime error with hints added by the command layer.
func GenerateWithOptions(rootDir, kind, name string, opts GenerateOptions) (GenerateResult, error) {
	var res GenerateResult
	name = strings.ToLower(strings.TrimSpace(name))
	if !validName.MatchString(name) {
		return res, &UsageError{Msg: fmt.Sprintf("invalid name %q: use lowercase letters, digits, underscores", name)}
	}
	root, modPath, err := findModuleRoot(rootDir)
	if err != nil {
		return res, err
	}
	target := filepath.Join(root, "modules", name)
	switch strings.ToLower(kind) {
	case "guard":
		changes, err := writeFilesCollect(target, map[string]string{
			"guard.go": guardFile(name, title(name)),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		res.Notices = append(res.Notices,
			fmt.Sprintf("wire %sGuard with grove.WithGuards or app.UseGuards", title(name)))
	case "pipe":
		changes, err := writeFilesCollect(target, map[string]string{
			"pipe.go": pipeFile(name, title(name)),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		res.Notices = append(res.Notices,
			fmt.Sprintf("call Register%sRule() from module wiring, then use validate:\"%s\" in DTO tags", title(name), name))
	case "filter":
		changes, err := writeFilesCollect(target, map[string]string{
			"filter.go": filterFile(name, title(name)),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		res.Notices = append(res.Notices,
			fmt.Sprintf("register with app.UseFilters(%sFilter{})", title(name)))
	case "interceptor":
		changes, err := writeFilesCollect(target, map[string]string{
			"interceptor.go": interceptorFile(name, title(name)),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		res.Notices = append(res.Notices,
			fmt.Sprintf("register with app.UseInterceptors(%sInterceptor())", title(name)))
	case "module":
		changes, err := writeFilesCollect(target, moduleFiles(name))
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		if chg, notice := registerMainGo(root, modPath, name); chg != nil {
			res.Changes = append(res.Changes, *chg)
		} else if notice != "" {
			res.Notices = append(res.Notices, notice)
		}
	case "controller":
		changes, err := writeFilesCollect(target, map[string]string{
			"controller.go": controllerFile(name),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		if notice := wireController(target, name); notice != "" {
			res.Notices = append(res.Notices, notice)
		}
	case "resource":
		// The `nest generate resource` equivalent: a resource slice
		// (module + service + controller) plus a smoke test, wired
		// into main.go like `module`. --crud expands it to the full
		// REST surface (list/get/create/update/delete).
		files := resourceFiles(name)
		if opts.CRUD {
			files = crudResourceFiles(name)
		}
		changes, err := writeFilesCollect(target, files)
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		if chg, notice := registerMainGo(root, modPath, name); chg != nil {
			res.Changes = append(res.Changes, *chg)
		} else if notice != "" {
			res.Notices = append(res.Notices, notice)
		}
	case "service":
		changes, err := writeFilesCollect(target, map[string]string{
			"service.go": serviceFile(name, title(name)),
		})
		if err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, rebase(target, changes)...)
		if chg, notice := wireService(target, name); chg != nil {
			res.Changes = append(res.Changes, *chg)
		} else if notice != "" {
			res.Notices = append(res.Notices, notice)
		}
	default:
		return res, &UsageError{Msg: fmt.Sprintf("unknown generate kind %q: want module|controller|service|resource|guard|pipe|filter|interceptor", kind)}
	}
	// A fully-skipped run says so explicitly instead of a bare success.
	if len(res.Changes) > 0 {
		allSkip := true
		for _, c := range res.Changes {
			if c.Action != ui.Skip {
				allSkip = false
				break
			}
		}
		if allSkip {
			res.Notices = append(res.Notices,
				fmt.Sprintf("%s %q already exists — nothing to do", title(strings.ToLower(kind)), name))
		}
	}
	return res, nil
}

// rebase rewrites change paths (relative to dir) as cwd-relative display
// paths, e.g. module.go under modules/billing.
func rebase(dir string, changes []ui.FileChange) []ui.FileChange {
	for i, c := range changes {
		changes[i].Path = relPath(filepath.Join(dir, c.Path))
	}
	return changes
}

// moduleFiles returns the full file set for a new module.
func moduleFiles(name string) map[string]string {
	return map[string]string{
		"module.go":     genModuleFile(name),
		"service.go":    serviceFile(name, title(name)),
		"controller.go": controllerFile(name),
	}
}

// resourceFiles returns the full file set for `generate resource`: the
// module slice plus a compilable smoke test (the `nest g resource`
// equivalent).
func resourceFiles(name string) map[string]string {
	files := moduleFiles(name)
	files["resource_test.go"] = resourceTestFile(name)
	return files
}

// findModuleRoot walks up from dir to the directory holding go.mod,
// returning the root and the module path declared inside.
func findModuleRoot(dir string) (root, modPath string, err error) {
	if dir == "" {
		var e error
		dir, e = os.Getwd()
		if e != nil {
			return "", "", e
		}
	}
	d := dir
	for {
		gomod := filepath.Join(d, "go.mod")
		if data, e := os.ReadFile(gomod); e == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if path, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
					return d, strings.TrimSpace(path), nil
				}
			}
			return "", "", fmt.Errorf("go.mod has no module line: %s", gomod)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return "", "", fmt.Errorf("no go.mod found above %s: run inside a Grove project", dir)
		}
		d = parent
	}
}

// relPath shortens p for display.
func relPath(p string) string {
	if cwd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(cwd, p); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return p
}

// title capitalizes the first letter for type names.
func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// genModuleFile renders module.go wiring service + controller in the
// NestJS ModuleDef style: providers for DI, grove.Build resolving the
// controller with constructor injection.
func genModuleFile(name string) string {
	t := title(name)
	return fmt.Sprintf(`// Package %[1]s implements the %[1]s module.
package %[1]s

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/openapi"
)

// Module wires the %[1]s providers and controller. Register it with
// app.MustRegisterDefs(%[1]s.Module).
var Module = &grove.ModuleDef{
	Name: "%[1]s",
	Providers: []grove.Provider{
		grove.Singleton(New%[2]sService),
		// grove:providers
	},
	Build: grove.Build(New%[2]sController, func(ctrl *%[2]sController) grove.ControllerDef {
		// Empty paths mount exactly at the prefix: GET/POST /%[1]s.
		// Request/response schemas derive from the DTO types.
		return grove.Routes("/%[1]s",
			grove.GET("", ctrl.List,
				grove.WithSummary("List %[1]s"),
				openapi.WithResponse[[]string](200, "items")),
			grove.POST("", grove.HandleBody(ctrl.Create, 201),
				grove.WithSummary("Create %[1]s"),
				openapi.WithBody[CreateInput](),
				openapi.WithResponse[map[string]string](201, "created item")),
			// grove:endpoints
		).WithTags("%[1]s")
	}),
}
`, name, t)
}

// resourceTestFile renders a smoke test for a generated resource: it
// boots the module in-memory and drives GET/POST/422 through httptest,
// the Test.createTestingModule equivalent.
func resourceTestFile(name string) string {
	t := title(name)
	return fmt.Sprintf(`package %[1]s

import (
	"testing"

	"github.com/brandonbert8/grove/packages/grovtest"
)

// TestResourceSmoke boots the %[1]s module without a server and drives
// its list/create endpoints through httptest.
func TestResourceSmoke(t *testing.T) {
	app := grovtest.TestingModule(t, Module)

	cli := grovtest.New(app)
	grovtest.RequireStatus(t, cli.Get(t, "/%[1]s"), 200)
	grovtest.RequireStatus(t, cli.Post(t, "/%[1]s", map[string]string{"name": "%[2]s item"}), 201)
	// Short names violate validate:"min=2": expect a 422 naming the field.
	grovtest.RequireValidationError(t, cli.Post(t, "/%[1]s", map[string]string{"name": "x"}), "name")
}
`, name, t)
}
