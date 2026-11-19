package grove

import "sort"

// providerGraph returns every registered provider key in module
// registration order together with its declared dependencies. DependsOn
// is optional metadata: providers without it simply have no edges.
func (a *App) providerGraph() ([]string, map[string][]string) {
	names := make([]string, 0, len(a.providerOwners))
	deps := make(map[string][]string, len(a.providerOwners))
	seen := make(map[string]bool, len(a.providerOwners))
	for _, rt := range a.moduleRuntimes {
		if rt == nil {
			continue
		}
		for _, p := range rt.providers {
			if p.Name == "" {
				continue
			}
			if !seen[p.Name] {
				seen[p.Name] = true
				names = append(names, p.Name)
			}
			if len(p.DependsOn) > 0 {
				deps[p.Name] = append(deps[p.Name], p.DependsOn...)
			}
		}
	}
	return names, deps
}

// topoProviders orders names so declared dependencies come first. Unknown
// dependencies (values registered directly on the container) are ignored
// for ordering. When the declared graph is cyclic, the returned order is
// partial and cycle names the detected loop.
func topoProviders(names []string, deps map[string][]string) ([]string, []string) {
	index := make(map[string]int, len(names))
	for i, n := range names {
		index[n] = i
	}
	indeg := make(map[string]int, len(names))
	dependents := make(map[string][]string, len(names))
	for _, n := range names {
		indeg[n] = 0
	}
	for _, n := range names {
		for _, d := range deps[n] {
			if _, ok := index[d]; !ok {
				continue
			}
			indeg[n]++
			dependents[d] = append(dependents[d], n)
		}
	}

	queue := make([]string, 0, len(names))
	for _, n := range names {
		if indeg[n] == 0 {
			queue = append(queue, n)
		}
	}
	order := make([]string, 0, len(names))
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		order = append(order, n)
		for _, dep := range dependents[n] {
			indeg[dep]--
			if indeg[dep] == 0 {
				queue = append(queue, dep)
			}
		}
	}
	if len(order) == len(names) {
		return order, nil
	}

	remaining := make([]string, 0, len(names)-len(order))
	for _, n := range names {
		if indeg[n] > 0 {
			remaining = append(remaining, n)
		}
	}
	return order, findProviderCycle(remaining, deps, index)
}

// findProviderCycle returns one readable cycle among remaining nodes.
func findProviderCycle(remaining []string, deps map[string][]string, index map[string]int) []string {
	state := make(map[string]int, len(remaining)) // 0 unvisited, 1 visiting, 2 done
	stack := make([]string, 0, len(remaining))
	var cycle []string

	var visit func(string) bool
	visit = func(n string) bool {
		state[n] = 1
		stack = append(stack, n)
		for _, d := range deps[n] {
			if _, ok := index[d]; !ok {
				continue
			}
			switch state[d] {
			case 0:
				if visit(d) {
					return true
				}
			case 1:
				start := 0
				for i, s := range stack {
					if s == d {
						start = i
						break
					}
				}
				cycle = append(append([]string(nil), stack[start:]...), d)
				return true
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = 2
		return false
	}

	sort.SliceStable(remaining, func(i, j int) bool {
		return index[remaining[i]] < index[remaining[j]]
	})
	for _, n := range remaining {
		if state[n] == 0 && visit(n) {
			break
		}
	}
	return cycle
}
