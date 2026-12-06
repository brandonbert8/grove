package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brandonbert8/grove/packages/cli/ui"
	"github.com/spf13/cobra"
)

func wizardCommand(t *testing.T, answers string) (*cobra.Command, *strings.Builder) {
	t.Helper()
	cmd := &cobra.Command{}
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetIn(strings.NewReader(answers))
	return cmd, &out
}

func TestPrompterStringBoolInt(t *testing.T) {
	var out strings.Builder
	p := NewPrompter(strings.NewReader("\nmaybe\nyes\n70000\n8080\n"), &out)

	name, err := p.String("Name", "demo")
	if err != nil || name != "demo" {
		t.Fatalf("String = %q, %v", name, err)
	}
	ok, err := p.Bool("Docs", true)
	if err != nil || !ok {
		t.Fatalf("Bool = %v, %v", ok, err)
	}
	port, err := p.Int("Port", 3000, 1, 65535)
	if err != nil || port != 8080 {
		t.Fatalf("Int = %d, %v", port, err)
	}
	if !strings.Contains(out.String(), "Please answer y or n.") || !strings.Contains(out.String(), "between 1 and 65535") {
		t.Fatalf("prompt did not re-ask on invalid input:\n%s", out.String())
	}
}

func TestStdinIsTerminalFalseForReaders(t *testing.T) {
	cmd, _ := wizardCommand(t, "")
	if stdinIsTerminal(cmd) {
		t.Fatal("a strings.Reader must not count as a terminal")
	}
}

func TestNewWizardScaffoldsConfiguredProject(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// name, module (default), port, docs, isolation, install=no
	cmd, out := wizardCommand(t, "demo\n\n3001\ny\ny\nn\n")
	if err := runNewWizard(cmd, ui.New(out, ui.WithColor(false)), false, "v0.0.0-test"); err != nil {
		t.Fatalf("wizard: %v\n%s", err, out.String())
	}

	base := filepath.Join(dir, "demo")
	env, err := os.ReadFile(filepath.Join(base, ".env"))
	if err != nil || !strings.Contains(string(env), "PORT=3001") {
		t.Fatalf(".env = %q, err = %v", env, err)
	}
	goMod, err := os.ReadFile(filepath.Join(base, "go.mod"))
	if err != nil || !strings.Contains(string(goMod), "module demo") {
		t.Fatalf("go.mod = %q, err = %v", goMod, err)
	}
	main, err := os.ReadFile(filepath.Join(base, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"openapi.Mount", "app.EnableModuleIsolation()", `Title:   "demo"`} {
		if !strings.Contains(string(main), want) {
			t.Fatalf("main.go missing %q:\n%s", want, main)
		}
	}
	if !strings.Contains(out.String(), "http://localhost:3001") {
		t.Fatalf("next steps missing configured port:\n%s", out.String())
	}
}

func TestNewWizardCustomModuleAndMinimalMain(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	// name, module path, port, docs=no, isolation=no, install=no
	cmd, out := wizardCommand(t, "demo\ngithub.com/acme/api\n3000\nn\nn\nn\n")
	if err := runNewWizard(cmd, ui.New(out, ui.WithColor(false)), false, "v0.0.0-test"); err != nil {
		t.Fatalf("wizard: %v\n%s", err, out.String())
	}

	base := filepath.Join(dir, "demo")
	goMod, err := os.ReadFile(filepath.Join(base, "go.mod"))
	if err != nil || !strings.Contains(string(goMod), "module github.com/acme/api") {
		t.Fatalf("go.mod = %q, err = %v", goMod, err)
	}
	main, err := os.ReadFile(filepath.Join(base, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(main), "openapi.Mount") {
		t.Fatalf("docs disabled but main mounts OpenAPI:\n%s", main)
	}
	if strings.Contains(string(main), "\n\tapp.EnableModuleIsolation()") {
		t.Fatalf("isolation disabled but main enables it:\n%s", main)
	}
}

func TestNewWizardCancelsOnClosedInput(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	cmd, out := wizardCommand(t, "")
	if err := runNewWizard(cmd, ui.New(out, ui.WithColor(false)), false, "v0.0.0-test"); err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(filepath.Join(dir, "grove-app")); err == nil {
		t.Fatal("cancelled wizard must not create a project")
	}
}
