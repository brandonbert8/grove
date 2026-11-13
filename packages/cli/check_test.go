package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatCheck(t *testing.T) {
	if _, err := exec.LookPath("gofmt"); err != nil {
		t.Skip("gofmt not in PATH")
	}
	dir := t.TempDir()
	src := "package demo\n\nfunc  Add( a int,b int )int{return a+b}\n"
	if err := os.WriteFile(filepath.Join(dir, "demo.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err := FormatCheck(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "demo.go" {
		t.Fatalf("files = %v, want [demo.go]", files)
	}
	w := exec.Command("gofmt", "-w", ".")
	w.Dir = dir
	if err := w.Run(); err != nil {
		t.Fatal(err)
	}
	files, err = FormatCheck(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("formatted files = %v, want none", files)
	}
}

func TestAuditProjectEmpty(t *testing.T) {
	dir := setupProject(t)
	res, err := AuditProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Modules != 0 {
		t.Fatalf("modules = %d, want 0", res.Modules)
	}
	if !hasProblem(res.Problems, "source graph is empty") {
		t.Fatalf("problems = %v, want empty-graph warning", res.Problems)
	}
}

func TestCheckHelp(t *testing.T) {
	stdout, code := run(t, "", "check", "--help")
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	for _, want := range []string{"gofmt", "go vet", "grove doctor", "--skip-tests"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("help missing %q:\n%s", want, stdout)
		}
	}
}

func hasProblem(problems []string, want string) bool {
	for _, p := range problems {
		if strings.Contains(p, want) {
			return true
		}
	}
	return false
}
