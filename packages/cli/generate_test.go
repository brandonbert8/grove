package cli

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brandonbert8/grove/packages/cli/ui"
)

// setupProject creates a temp dir with a go.mod, returning its path.
func setupProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestGenerateModule(t *testing.T) {
	dir := setupProject(t)
	res, err := Generate(dir, "module", "billing")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Changes) != 3 {
		t.Fatalf("changes = %v, want 3 CREATE", res.Changes)
	}
	for _, c := range res.Changes {
		if c.Action != ui.Create {
			t.Fatalf("change = %+v, want CREATE", c)
		}
	}
	base := filepath.Join(dir, "modules", "billing")
	for _, f := range []string{"module.go", "service.go", "controller.go"} {
		data, err := os.ReadFile(filepath.Join(base, f))
		if err != nil {
			t.Fatalf("expected %s: %v", f, err)
		}
		if !strings.Contains(string(data), "package billing") {
			t.Fatalf("%s missing package clause", f)
		}
	}
	mod, _ := os.ReadFile(filepath.Join(base, "module.go"))
	if !strings.Contains(string(mod), "ModuleDef") || !strings.Contains(string(mod), "Build:") {
		t.Fatal("module.go should use the NestJS-style ModuleDef")
	}
	// Type and constructor names must agree across generated files.
	svc, _ := os.ReadFile(filepath.Join(base, "service.go"))
	hdl, _ := os.ReadFile(filepath.Join(base, "controller.go"))
	for _, f := range []string{string(svc), string(hdl), string(mod)} {
		if !strings.Contains(f, "BillingService") {
			t.Fatalf("expected reference to BillingService:\n%s", f)
		}
	}
	for _, f := range []string{string(svc), string(mod)} {
		if !strings.Contains(f, "NewBillingService") {
			t.Fatalf("expected constructor NewBillingService in:\n%s", f)
		}
	}
}

func TestGenerateControllerAndService(t *testing.T) {
	dir := setupProject(t)
	if _, err := Generate(dir, "module", "orders"); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "modules", "orders")
	for _, f := range []string{"controller.go", "service.go"} {
		if err := os.Remove(filepath.Join(base, f)); err != nil {
			t.Fatal(err)
		}
	}
	res, err := Generate(dir, "controller", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("controller must be picked up silently, got %v", res.Notices)
	}
	res, err = Generate(dir, "service", "orders")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("service must rewire silently, got %v", res.Notices)
	}
	for _, f := range []string{"controller.go", "service.go"} {
		if _, err := os.Stat(filepath.Join(base, f)); err != nil {
			t.Fatalf("expected %s: %v", f, err)
		}
	}
}

func TestGenerateControllerNeedsModule(t *testing.T) {
	dir := setupProject(t)
	res, err := Generate(dir, "controller", "ghost")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "generate module ghost") {
		t.Fatalf("must guide toward module generation, got %v", res.Notices)
	}
	// The file is still created; only wiring needs a human.
	if _, err := os.Stat(filepath.Join(dir, "modules", "ghost", "controller.go")); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateServicePatchesProviders(t *testing.T) {
	dir := setupProject(t)
	if _, err := Generate(dir, "module", "billing"); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "modules", "billing")
	modPath := filepath.Join(base, "module.go")

	// Simulate a module written without the service.
	if err := os.Remove(filepath.Join(base, "service.go")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.Replace(string(data),
		"\t\tgrove.Singleton(NewBillingService),\n", "", 1)
	if stripped == string(data) {
		t.Fatal("fixture: provider line not found")
	}
	if err := os.WriteFile(modPath, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Generate(dir, "service", "billing")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Notices) != 0 {
		t.Fatalf("patch must be silent, got %v", res.Notices)
	}
	updated := false
	for _, c := range res.Changes {
		if strings.HasSuffix(c.Path, "module.go") {
			updated = true
		}
	}
	if !updated {
		t.Fatalf("module.go must be UPDATE, got %v", res.Changes)
	}
	patched, err := os.ReadFile(modPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(patched), "grove.Singleton(NewBillingService),"); n != 1 {
		t.Fatalf("provider line count = %d, want 1:\n%s", n, patched)
	}
	if !strings.Contains(string(patched), "// grove:providers") {
		t.Fatalf("anchor must survive patching:\n%s", patched)
	}
	if err := checkGoSyntax(filepath.Join(base, "service.go"), modPath); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateResource(t *testing.T) {
	dir := setupProject(t)
	res, err := Generate(dir, "resource", "billing")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range res.Changes {
		paths = append(paths, c.Path)
	}
	for _, want := range []string{"module.go", "service.go", "controller.go", "resource_test.go"} {
		found := false
		for _, p := range paths {
			if strings.HasSuffix(p, want) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("resource must create %s, got %v", want, paths)
		}
	}
	base := filepath.Join(dir, "modules", "billing")
	for _, f := range []string{"module.go", "service.go", "controller.go", "resource_test.go"} {
		data, err := os.ReadFile(filepath.Join(base, f))
		if err != nil {
			t.Fatalf("expected %s: %v", f, err)
		}
		if !strings.Contains(string(data), "package billing") {
			t.Fatalf("%s missing package clause", f)
		}
	}
	// New Controller naming (not legacy Handler).
	ctrl, _ := os.ReadFile(filepath.Join(base, "controller.go"))
	if !strings.Contains(string(ctrl), "BillingController") || !strings.Contains(string(ctrl), "NewBillingController") {
		t.Fatalf("controller.go must use BillingController:\n%s", ctrl)
	}
	mod, _ := os.ReadFile(filepath.Join(base, "module.go"))
	if !strings.Contains(string(mod), "NewBillingController") {
		t.Fatalf("module.go must wire NewBillingController:\n%s", mod)
	}
	if err := checkGoSyntax(
		filepath.Join(base, "module.go"),
		filepath.Join(base, "service.go"),
		filepath.Join(base, "controller.go"),
		filepath.Join(base, "resource_test.go"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateResourceCRUD(t *testing.T) {
	dir := setupProject(t)
	if _, err := GenerateWithOptions(dir, "resource", "billing", GenerateOptions{CRUD: true}); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "modules", "billing")
	for _, f := range []string{"module.go", "service.go", "controller.go", "resource_test.go"} {
		if _, err := os.Stat(filepath.Join(base, f)); err != nil {
			t.Fatalf("crud resource must create %s: %v", f, err)
		}
	}
	ctrl, _ := os.ReadFile(filepath.Join(base, "controller.go"))
	for _, want := range []string{
		"func (c *BillingController) Get",
		"func (c *BillingController) Create",
		"func (c *BillingController) Update",
		"func (c *BillingController) Delete",
		"type ItemParams struct",
	} {
		if !strings.Contains(string(ctrl), want) {
			t.Fatalf("controller missing %q:\n%s", want, ctrl)
		}
	}
	mod, _ := os.ReadFile(filepath.Join(base, "module.go"))
	for _, want := range []string{
		"pipes.HandlePath",
		"pipes.HandleBodyPath",
		"grove.HandleBodyCreate",
		`grove.PUT("/{id}"`,
		`grove.DELETE("/{id}"`,
	} {
		if !strings.Contains(string(mod), want) {
			t.Fatalf("module missing %q:\n%s", want, mod)
		}
	}
	svc, _ := os.ReadFile(filepath.Join(base, "service.go"))
	for _, want := range []string{"func (s *BillingService) Get", "Update", "Delete"} {
		if !strings.Contains(string(svc), want) {
			t.Fatalf("service missing %q:\n%s", want, svc)
		}
	}
	if err := checkGoSyntax(
		filepath.Join(base, "module.go"),
		filepath.Join(base, "service.go"),
		filepath.Join(base, "controller.go"),
		filepath.Join(base, "resource_test.go"),
	); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateIdempotentSkip(t *testing.T) {
	dir := setupProject(t)
	if _, err := Generate(dir, "module", "billing"); err != nil {
		t.Fatal(err)
	}
	res, err := Generate(dir, "module", "billing")
	if err != nil {
		t.Fatalf("re-generation must not fail: %v", err)
	}
	if len(res.Changes) != 3 {
		t.Fatalf("changes = %v, want 3 SKIP", res.Changes)
	}
	for _, c := range res.Changes {
		if c.Action != ui.Skip {
			t.Fatalf("change = %+v, want SKIP", c)
		}
	}
}

func TestGenerateInvalid(t *testing.T) {
	dir := setupProject(t)
	if _, err := Generate(dir, "module", "Bad-Name!"); err == nil {
		t.Fatal("expected invalid name error")
	} else if _, ok := err.(*UsageError); !ok {
		t.Fatalf("invalid name must be UsageError, got %T", err)
	}
	if _, err := Generate(dir, "repository", "users"); err == nil {
		t.Fatal("expected unknown kind error")
	} else if _, ok := err.(*UsageError); !ok {
		t.Fatalf("unknown kind must be UsageError, got %T", err)
	}
	if _, err := Generate(t.TempDir(), "module", "x"); err == nil {
		t.Fatal("expected no-go.mod error")
	}
}

// checkGoSyntax parses files, catching template/render regressions that
// produce invalid Go before any compile step runs.
func checkGoSyntax(paths ...string) error {
	for _, p := range paths {
		if _, err := parser.ParseFile(token.NewFileSet(), p, nil, 0); err != nil {
			return err
		}
	}
	return nil
}

func TestGenerateGuardPipeFilterInterceptor(t *testing.T) {
	dir := setupProject(t)
	cases := map[string]struct {
		file string
		want []string
	}{
		"guard":       {"guard.go", []string{"JwtGuard", "CanActivate", "UseGuard"}},
		"pipe":        {"pipe.go", []string{"RegisterJwtRule", "RegisterRule"}},
		"filter":      {"filter.go", []string{"JwtFilter", "Catch"}},
		"interceptor": {"interceptor.go", []string{"JwtInterceptor", "InterceptorFunc"}},
	}
	for kind, tc := range cases {
		res, err := Generate(dir, kind, "jwt")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if len(res.Changes) != 1 {
			t.Fatalf("%s: changes = %v, want 1 CREATE", kind, res.Changes)
		}
		p := filepath.Join(dir, "modules", "jwt", tc.file)
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		for _, w := range tc.want {
			if !strings.Contains(string(data), w) {
				t.Fatalf("%s: %s missing %q", kind, tc.file, w)
			}
		}
		if err := checkGoSyntax(p); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
}

func TestWireEmit(t *testing.T) {
	dir := setupProject(t)
	if _, err := Generate(dir, "module", "billing"); err != nil {
		t.Fatal(err)
	}
	files, _, err := WireEmit(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %v, want 1 wire_gen.go", files)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"WireBillingController", "WireBillingService", "di.ResolveAs", "DO NOT EDIT"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("wire_gen.go missing %q:\n%s", want, data)
		}
	}
	if err := checkGoSyntax(files[0]); err != nil {
		t.Fatal(err)
	}
}

func TestWireEmitValueReturns(t *testing.T) {
	dir := setupProject(t)
	writeGraphFixture(t, dir, map[string]string{
		"modules/value/service.go": `package value

type Service struct{}

func NewService() Service { return Service{} }

func NewServiceWith(dep *Service) Service { return *dep }
`,
	})
	files, notices, err := WireEmit(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %v notices = %v, want 1 wire_gen.go", files, notices)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "var zero Service") != 1 {
		// Only the constructor with params needs a zero value; emitting it
		// for a zero-arg constructor would be an unused variable.
		t.Fatalf("expected exactly one zero value declaration, got:\n%s", data)
	}
	if !strings.Contains(string(data), "return zero, err") {
		t.Fatalf("error path must return zero, got:\n%s", data)
	}
	if err := checkGoSyntax(files[0]); err != nil {
		t.Fatalf("generated wire_gen.go is invalid: %v\n%s", err, data)
	}
}
