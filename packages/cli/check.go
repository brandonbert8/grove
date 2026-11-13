package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"

	"github.com/spf13/cobra"
)

// FormatCheck returns .go files under dir that gofmt would rewrite.
// Paths are relative to dir and sorted for stable output.
func FormatCheck(dir string) ([]string, error) {
	c := exec.Command("gofmt", "-l", ".")
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gofmt: %v: %s", err, strings.TrimSpace(string(out)))
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}
	sort.Strings(files)
	return files, nil
}

// newCheckCommand builds `grove check`: the local/CI maintainability
// gate that combines formatting, vet, tests and the architecture audit.
func newCheckCommand(g *globalOpts) *cobra.Command {
	var skipTests bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Format, vet, test and audit the project",
		Long: "Run the maintainability gate in one pass: gofmt, go vet, go test\n" +
			"and grove doctor. Use it before committing or in CI.",
		Example: "  grove check\n  grove check --skip-tests",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := renderer(cmd, g)
			r.Header(CLIVersion())
			cwd, err := os.Getwd()
			if err != nil {
				return fail(r, 1, "Could not run check", err.Error(), "", err)
			}

			files, err := FormatCheck(cwd)
			if err != nil {
				return fail(r, 1, "Format check failed", err.Error(), "Run `gofmt -w .` and retry.", err)
			}
			if len(files) > 0 {
				for _, f := range files {
					r.Warning(f + " is not gofmt-formatted")
				}
				r.Failure(fmt.Sprintf("%d file(s) need formatting", len(files)), "Run `gofmt -w .` to fix formatting.", "")
				return &exitError{code: 1, err: errors.New("format check failed")}
			}
			r.Success("Format clean")

			r.Muted("go vet ./...")
			if err := runGo(cmd, cwd, "vet", "./..."); err != nil {
				return fail(r, 1, "Vet failed", err.Error(), "Fix the diagnostics above and rerun grove check.", err)
			}
			r.Success("Vet clean")

			if !skipTests {
				r.Muted("go test ./...")
				if err := runGo(cmd, cwd, "test", "./..."); err != nil {
					return fail(r, 1, "Tests failed", err.Error(), "Fix the failing tests and rerun grove check.", err)
				}
				r.Success("Tests passed")
			}

			res, err := AuditProject(cwd)
			if err != nil {
				return fail(r, 1, "Could not audit project", err.Error(), "Run inside a Grove project (a directory with go.mod).", err)
			}
			for _, p := range res.Problems {
				r.Warning(p)
			}
			if len(res.Problems) > 0 {
				r.Failure(fmt.Sprintf("%d architecture problem(s)", len(res.Problems)), "Fix the warnings above, then rerun grove check.", "")
				return &exitError{code: 1, err: errors.New("check found problems")}
			}
			r.Success(fmt.Sprintf("Check clean: %d module(s), %d provider(s)", res.Modules, res.Providers))
			return nil
		},
	}
	cmd.Flags().BoolVar(&skipTests, "skip-tests", false, "skip go test (fast local/CI architecture gate)")
	return cmd
}
