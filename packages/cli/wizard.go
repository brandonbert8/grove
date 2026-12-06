package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/brandonbert8/grove/packages/cli/ui"
	"github.com/spf13/cobra"
)

// stdinIsTerminal reports whether the command reads from a real terminal.
// Piped input (CI, tests, scripts) keeps `grove new` non-interactive so
// it never blocks waiting for answers that will not arrive.
func stdinIsTerminal(cmd *cobra.Command) bool {
	f, ok := cmd.InOrStdin().(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// runNewWizard is the create-next-app style flow: ask a few questions,
// scaffold, install dependencies and optionally start the server.
func runNewWizard(cmd *cobra.Command, r *ui.Renderer, force bool, groveVersion string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return fail(r, 1, "Could not create project", err.Error(), "", err)
	}
	out := cmd.OutOrStdout()
	p := NewPrompter(cmd.InOrStdin(), out)

	r.Header(CLIVersion())
	r.Muted("Create a new Grove app. Press Enter to accept the defaults.")
	fmt.Fprintln(out)

	name, base := "", ""
	for {
		name, err = p.String("Project name", "grove-app")
		if err != nil {
			return promptAbort(r, err)
		}
		base, _, err = resolveBase(cwd, name)
		if err == nil {
			break
		}
		r.Warning("Invalid project name: " + err.Error())
	}

	if _, statErr := os.Stat(base); statErr == nil && !force {
		replace, askErr := p.Bool(fmt.Sprintf("Directory %q already exists; replace it", displayPath(cwd, base)), false)
		if askErr != nil {
			return promptAbort(r, askErr)
		}
		if !replace {
			r.Muted("Setup cancelled.")
			return &exitError{code: 1, err: errors.New("cancelled")}
		}
		force = true
	}

	_, derivedModule, _ := resolveBase(cwd, name)
	modulePath := derivedModule
	for {
		answer, askErr := p.String("Go module path", derivedModule)
		if askErr != nil {
			return promptAbort(r, askErr)
		}
		if validModulePath(answer) {
			modulePath = answer
			break
		}
		r.Warning("Module path must not be empty, absolute or contain spaces.")
	}

	port, err := p.Int("HTTP port", 3000, 1, 65535)
	if err != nil {
		return promptAbort(r, err)
	}
	openapi, err := p.Bool("Include OpenAPI docs", true)
	if err != nil {
		return promptAbort(r, err)
	}
	isolation, err := p.Bool("Enable module isolation (recommended for large apps)", true)
	if err != nil {
		return promptAbort(r, err)
	}
	install, err := p.Bool("Install dependencies now", true)
	if err != nil {
		return promptAbort(r, err)
	}
	start := false
	if install {
		start, err = p.Bool("Start the dev server after setup", true)
		if err != nil {
			return promptAbort(r, err)
		}
	}

	override := groveVersion
	if override == "" {
		override = os.Getenv("GROVE_VERSION")
	}
	gv, err := ResolveGroveVersion(cmd.Context(), CLIVersion(), override, nil)
	if err != nil {
		return fail(r, 1, "Could not resolve Grove version", err.Error(),
			"Pass --grove-version vX.Y.Z or set GROVE_VERSION.", err)
	}

	planned := base
	r.Muted(fmt.Sprintf("Creating Grove app %q with module %q...", displayName(name), modulePath))
	base, changes, err := ScaffoldWithOptions(cwd, name, force, gv, ScaffoldOptions{
		ModulePath: modulePath,
		Port:       port,
		OpenAPI:    openapi,
		Isolation:  isolation,
		WriteEnv:   true,
	})
	if err != nil {
		var ee *ExistsError
		if errors.As(err, &ee) {
			return fail(r, 1, "Could not create project",
				fmt.Sprintf("Directory %q already exists.", displayPath(cwd, planned)),
				"Choose another project name or remove the directory (or --force).", err)
		}
		return fail(r, 1, "Could not create project", err.Error(), "", err)
	}
	r.FileChanges(changes)

	installed := false
	if install {
		r.Muted("Installing dependencies (go mod tidy)...")
		if err := runGo(cmd, base, "mod", "tidy"); err != nil {
			r.Warning("Dependency install failed; run `go mod tidy` inside the project.")
			start = false
		} else {
			installed = true
			r.Success("Dependencies installed")
		}
	}

	if start {
		r.Success("Project ready")
		r.Muted(fmt.Sprintf("Starting dev server at http://localhost:%d (Ctrl+C to stop)...", port))
		if err := runGo(cmd, base, "run", "."); err != nil {
			return fail(r, 1, "Application exited with an error", err.Error(), "", err)
		}
		return nil
	}

	r.Success("Project ready")
	steps := []string{r.Command("cd " + displayPath(cwd, base))}
	if !installed {
		steps = append(steps, r.Command("go mod tidy"))
	}
	steps = append(steps,
		r.Command("grove dev"),
		"",
		"→ "+r.URL(fmt.Sprintf("http://localhost:%d", port)),
	)
	if openapi {
		steps = append(steps, "→ "+r.URL(fmt.Sprintf("http://localhost:%d/openapi.json", port)))
	}
	steps = append(steps,
		"",
		r.Command("grove g resource billing --crud"),
		r.Command("grove routes"),
		r.Command("grove check"),
	)
	r.Section("Next steps:", steps)
	return nil
}

// promptAbort maps a closed/!available prompt to a clean cancellation.
func promptAbort(r *ui.Renderer, err error) error {
	detail := "No changes were made."
	if errors.Is(err, errPromptClosed) {
		detail = "Input ended before setup finished. No changes were made."
	}
	return fail(r, 1, "Setup cancelled", detail, "Run `grove new` again to retry.", err)
}
