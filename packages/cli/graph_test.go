package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeGraphFixture(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGraphSourceModules(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"main.go": `package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"example.com/demo/modules/users"
)

func main() {
	app := grove.New()
	app.MustRegister(users.UsersModule.AsModule(), grove.HealthModule("").AsModule())
}
`,
		"modules/users/module.go": `package users

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"example.com/demo/modules/auth"
)

var UsersModule = &grove.ModuleDef{
	Name: "users",
	Imports: []*grove.ModuleDef{auth.AuthModule},
}
`,
		"modules/auth/module.go": `package auth

import grove "github.com/brandonbert8/grove/packages/core"

var AuthModule = &grove.ModuleDef{Name: "auth"}
`,
	})

	res, err := Graph(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(res.Modules))
	for _, m := range res.Modules {
		names = append(names, m.Name)
	}
	want := []string{"auth", "health", "users"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("modules = %v, want %v", names, want)
	}
	if len(res.Edges) != 1 || res.Edges[0] != (GraphEdge{From: "users", To: "auth"}) {
		t.Fatalf("edges = %+v, want users -> auth", res.Edges)
	}
}

func TestGraphRenderers(t *testing.T) {
	res := GraphResult{
		Modules: []GraphModule{{Name: "users", Imports: []string{"auth"}}, {Name: "auth"}},
		Edges:   []GraphEdge{{From: "users", To: "auth"}},
	}
	if got := RenderGraphMermaid(res); !strings.Contains(got, `users["users"]`) || !strings.Contains(got, "users --> auth") {
		t.Fatalf("mermaid:\n%s", got)
	}
	if got := RenderGraphDOT(res); !strings.Contains(got, `"users" -> "auth"`) {
		t.Fatalf("dot:\n%s", got)
	}
	got, err := RenderGraphJSON(res)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"from": "users"`) || !strings.Contains(got, `"to": "auth"`) {
		t.Fatalf("json:\n%s", got)
	}
}

func TestGraphCycleProblems(t *testing.T) {
	res := GraphResult{
		Modules: []GraphModule{{Name: "a"}, {Name: "b"}},
		Edges:   []GraphEdge{{From: "a", To: "b"}, {From: "b", To: "a"}},
	}
	problems := graphCycleProblems(res)
	if len(problems) != 1 || !strings.Contains(problems[0], "module import cycle") {
		t.Fatalf("problems = %v, want one cycle", problems)
	}
}

func TestGraphMissingGoMod(t *testing.T) {
	if _, err := Graph(t.TempDir()); err == nil {
		t.Fatal("Graph() = nil, want missing go.mod error")
	}
}

func TestGraphCommandJSON(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"modules/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var UsersModule = &grove.ModuleDef{Name: "users"}
`,
	})
	stdout, code := run(t, dir, "graph", "--format", "json")
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	if !strings.Contains(stdout, `"name": "users"`) {
		t.Fatalf("output:\n%s", stdout)
	}
}

func TestGraphCommandUnknownFormat(t *testing.T) {
	dir := setupProject(t)
	_, code := run(t, dir, "graph", "--format", "yaml")
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
}

func TestDoctorCommandClean(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"modules/users/module.go": `package users

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/di"
)

var UsersModule = &grove.ModuleDef{
	Name: "users",
	Providers: []grove.Provider{grove.Provide0(di.Singleton, NewService)},
}

func NewService() string { return "users" }
`,
	})
	stdout, code := run(t, dir, "doctor")
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "Doctor clean") {
		t.Fatalf("output:\n%s", stdout)
	}
}

func TestDoctorCommandFindsDocsProblems(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"modules/users/controller.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var routes = grove.GET("/users", nil)
`,
	})
	stdout, code := run(t, dir, "doctor")
	if code != 1 {
		t.Fatalf("exit = %d, want 1\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "controller without grove.WithSummary") {
		t.Fatalf("output:\n%s", stdout)
	}
}

func TestGraphPackageScopedModuleVars(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"main.go": `package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"example.com/demo/modules/billing"
	"example.com/demo/modules/users"
)

func main() {
	app := grove.New()
	app.MustRegister(users.Module.AsModule(), billing.Module.AsModule())
}
`,
		"modules/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "users"}
`,
		"modules/billing/module.go": `package billing

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "billing"}
`,
	})

	res, err := Graph(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range res.Modules {
		names = append(names, m.Name)
	}
	if got, want := strings.Join(names, ","), "billing,users"; got != want {
		t.Fatalf("modules = %v, want %s (phantom/ambiguous nodes leaked)", names, want)
	}
	for _, n := range res.Notices {
		if strings.Contains(n, "ambiguous") {
			t.Fatalf("unexpected ambiguity notice: %v", res.Notices)
		}
	}
}

func TestScansSkipVendorAndHiddenDirs(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"vendor/evil/controller.go": `package evil

import grove "github.com/brandonbert8/grove/packages/core"

var routes = grove.GET("/evil", nil)
`,
		"vendor/evil/module.go": `package evil

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{
	Name:      "evil",
	Providers: []grove.Provider{grove.Provide0(0, nil)},
}
`,
	})

	lintRes, err := Lint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(lintRes.Warnings) != 0 {
		t.Fatalf("lint scanned vendor: %v", lintRes.Warnings)
	}

	wireRes, err := WireCheck(dir)
	if err != nil {
		t.Fatal(err)
	}
	if wireRes.Providers != 0 {
		t.Fatalf("wire counted vendor providers: %d", wireRes.Providers)
	}
}

func TestLintDocsCoveragePerPackage(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"modules/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{
	Name: "users",
	Build: grove.Build(nil, func(*struct{}) grove.ControllerDef {
		return grove.ControllerDef{
			Prefix: "/users",
			Endpoints: []grove.Endpoint{
				grove.GET("", nil, grove.WithOperation("List users", map[int]string{200: "users"})),
			},
		}
	}),
}
`,
		"modules/users/controller.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var _ grove.BodyHandler[int]
`,
	})

	res, err := Lint(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("docs in module.go must cover controller.go, got %v", res.Warnings)
	}

	dir2 := setupProject(t)
	writeGraphFixture(t, dir2, map[string]string{
		"modules/orders/controller.go": `package orders

import grove "github.com/brandonbert8/grove/packages/core"

var routes = grove.GET("/orders", nil)
`,
	})
	res2, err := Lint(dir2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Warnings) == 0 || !strings.Contains(strings.Join(res2.Warnings, "\n"), "grove.WithSummary") {
		t.Fatalf("undocumented controller must warn, got %v", res2.Warnings)
	}
}

func TestGraphResolvesAliasedImports(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"main.go": `package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"example.com/demo/modules/billing"
	u1 "example.com/demo/modules/v1/users"
	u2 "example.com/demo/modules/v2/users"
)

func main() {
	app := grove.New()
	app.MustRegister(billing.Module.AsModule(), u1.Module.AsModule(), u2.Module.AsModule())
}
`,
		"modules/billing/module.go": `package billing

import (
	grove "github.com/brandonbert8/grove/packages/core"
	u1 "example.com/demo/modules/v1/users"
)

var Module = &grove.ModuleDef{
	Name:    "billing",
	Imports: []*grove.ModuleDef{u1.Module},
}
`,
		"modules/v1/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "users.v1"}
`,
		"modules/v2/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "users.v2"}
`,
	})

	res, err := Graph(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range res.Modules {
		names = append(names, m.Name)
	}
	if got, want := strings.Join(names, ","), "billing,users.v1,users.v2"; got != want {
		t.Fatalf("modules = %v, want %s", names, want)
	}
	wantEdge := GraphEdge{From: "billing", To: "users.v1"}
	found := false
	for _, e := range res.Edges {
		if e == wantEdge {
			found = true
		}
	}
	if !found {
		t.Fatalf("edges = %+v, want billing -> users.v1", res.Edges)
	}
	for _, n := range res.Notices {
		if strings.Contains(n, "ambiguous") || strings.Contains(n, ".Module") {
			t.Fatalf("unexpected notice: %v", res.Notices)
		}
	}
}

func TestGraphRecognizesMustRegisterDefs(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"main.go": `package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"example.com/demo/modules/billing"
	"example.com/demo/modules/users"
)

func main() {
	app := grove.New()
	app.MustRegisterDefs(users.Module, billing.Module)
}
`,
		"modules/users/module.go": `package users

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "users"}
`,
		"modules/billing/module.go": `package billing

import grove "github.com/brandonbert8/grove/packages/core"

var Module = &grove.ModuleDef{Name: "billing"}
`,
	})
	res, err := Graph(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range res.Modules {
		names = append(names, m.Name)
	}
	if got, want := strings.Join(names, ","), "billing,users"; got != want {
		t.Fatalf("modules = %v, want %s", names, want)
	}
}
