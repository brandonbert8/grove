package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// newGraphCommand builds `grove graph`: source-level module import graph.
func newGraphCommand(g *globalOpts) *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "graph",
		Short: "Print the module import graph",
		Long: "Print the module import graph from *grove.ModuleDef literals.\n" +
			"Source-level and conservative: modules built dynamically at runtime\n" +
			"may be missing. Use App.ModuleGraph() for the runtime view.",
		Example: "  grove graph\n  grove graph --format dot\n  grove graph --format json",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := diagnostics(cmd, g)
			cwd, err := os.Getwd()
			if err != nil {
				return fail(r, 1, "Could not graph", err.Error(), "", err)
			}
			res, err := Graph(cwd)
			if err != nil {
				return fail(r, 1, "Could not graph", err.Error(), "Run inside a Grove project (a directory with go.mod).", err)
			}
			for _, n := range res.Notices {
				r.Warning(n)
			}
			out := cmd.OutOrStdout()
			switch strings.ToLower(strings.TrimSpace(format)) {
			case "mermaid", "mmd":
				fmt.Fprint(out, RenderGraphMermaid(res))
			case "dot", "graphviz":
				fmt.Fprint(out, RenderGraphDOT(res))
			case "json":
				s, err := RenderGraphJSON(res)
				if err != nil {
					return fail(r, 1, "Could not render graph", err.Error(), "", err)
				}
				fmt.Fprint(out, s)
			default:
				r.Failure("Unknown graph format", fmt.Sprintf("format %q is not supported", format), "Use --format mermaid|dot|json.")
				return &exitError{code: 2, err: &UsageError{Msg: "unknown graph format"}}
			}
			if len(res.Modules) == 0 {
				r.Muted("No modules found.")
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "mermaid", "output format: mermaid|dot|json")
	return cmd
}

// AuditResult is the shared architecture report used by `grove doctor`
// and `grove check`.
type AuditResult struct {
	Problems  []string
	Modules   int
	Providers int
}

// AuditProject runs the source-level architecture audit: docs/config
// lint, DI wiring, module graph/cycles, grove.arch.yaml rules, and
// framework package boundaries. It never renders output, so tests and
// other commands can reuse it.
func AuditProject(dir string) (AuditResult, error) {
	var res AuditResult
	lintRes, err := Lint(dir)
	if err != nil {
		return res, err
	}
	res.Problems = append(res.Problems, lintRes.Warnings...)

	wireRes, err := WireCheck(dir)
	if err != nil {
		return res, err
	}
	res.Providers = wireRes.Providers
	res.Problems = append(res.Problems, wireRes.Warnings...)

	graphRes, err := Graph(dir)
	if err != nil {
		return res, err
	}
	res.Modules = len(graphRes.Modules)
	if res.Modules == 0 {
		res.Problems = append(res.Problems, "no *grove.ModuleDef literals found (source graph is empty)")
	}
	archRules, err := LoadArchRules(dir)
	if err != nil {
		return res, err
	}
	if archRules == nil || archRules.ForbidCycles {
		res.Problems = append(res.Problems, graphCycleProblems(graphRes)...)
	}
	res.Problems = append(res.Problems, archRules.Check(graphRes)...)
	res.Problems = append(res.Problems, graphRes.Notices...)

	boundaries, err := CheckPackageBoundaries(dir)
	if err != nil {
		return res, err
	}
	res.Problems = append(res.Problems, boundaries.Problems...)
	return res, nil
}

// newDoctorCommand builds `grove doctor`: one audit across modules,
// wiring, docs and configuration.
func newDoctorCommand(g *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Audit modules, wiring, docs and configuration",
		Long: "Run lint, wiring, graph and architecture checks in one pass.\n" +
			"Reads grove.arch.yaml when present and exits 1 on problems.",
		Example: "  grove doctor",
		Args:    noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r := renderer(cmd, g)
			r.Header(CLIVersion())
			cwd, err := os.Getwd()
			if err != nil {
				return fail(r, 1, "Could not run doctor", err.Error(), "", err)
			}

			res, err := AuditProject(cwd)
			if err != nil {
				return fail(r, 1, "Could not run doctor", err.Error(), "Run inside a Grove project (a directory with go.mod).", err)
			}
			for _, p := range res.Problems {
				r.Warning(p)
			}
			if len(res.Problems) > 0 {
				r.Failure(fmt.Sprintf("%d problem(s)", len(res.Problems)), "Fix the warnings above, then rerun grove doctor.", "")
				return &exitError{code: 1, err: fmt.Errorf("doctor found problems")}
			}
			r.Success(fmt.Sprintf("Doctor clean: %d module(s), %d provider(s)", res.Modules, res.Providers))
			return nil
		},
	}
}

// graphCycleProblems reports cycles in a source-level graph.
func graphCycleProblems(res GraphResult) []string {
	adj := make(map[string][]string, len(res.Modules))
	for _, e := range res.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	const (
		unvisited = iota
		visiting
		visited
	)
	state := make(map[string]int, len(res.Modules))
	var stack []string
	var problems []string

	var visit func(string)
	visit = func(n string) {
		state[n] = visiting
		stack = append(stack, n)
		for _, next := range adj[n] {
			switch state[next] {
			case unvisited:
				visit(next)
			case visiting:
				start := 0
				for i, v := range stack {
					if v == next {
						start = i
						break
					}
				}
				cycle := append(append([]string(nil), stack[start:]...), next)
				problems = append(problems, "module import cycle: "+strings.Join(cycle, " -> "))
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = visited
	}

	for _, m := range res.Modules {
		if state[m.Name] == unvisited {
			visit(m.Name)
		}
	}
	return problems
}
