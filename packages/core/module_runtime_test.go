package grove

import (
	"context"
	"testing"
)

func TestModuleDefIsImmutableAcrossApps(t *testing.T) {
	var app1, app2 *App
	app1Hooks, app2Hooks := 0, 0

	def := &ModuleDef{
		Name:      "shared",
		Providers: []Provider{namedProvider("static")},
		Hooks: ModuleHooks{
			Init: []func(context.Context) error{func(context.Context) error { return nil }},
		},
		Build: func(m *ModuleContext) error {
			m.Provide(namedProvider("dynamic"))
			m.OnModuleInit(func(context.Context) error {
				switch m.App {
				case app1:
					app1Hooks++
				case app2:
					app2Hooks++
				}
				return nil
			})
			return nil
		},
	}
	wantProviders := len(def.Providers)
	wantHooks := len(def.Hooks.Init)

	app1 = New()
	app1.MustRegister(def.AsModule())
	app1.MustRegister(def.AsModule())

	app2 = New()
	app2.MustRegister(def.AsModule())

	if len(def.Providers) != wantProviders {
		t.Fatalf("ModuleDef.Providers mutated: %d, want %d", len(def.Providers), wantProviders)
	}
	if len(def.Hooks.Init) != wantHooks {
		t.Fatalf("ModuleDef.Hooks mutated: %d, want %d", len(def.Hooks.Init), wantHooks)
	}

	for _, app := range []*App{app1, app2} {
		if _, err := app.Container.Resolve("dynamic"); err != nil {
			t.Fatalf("dynamic provider missing: %v", err)
		}
		graph := app.ModuleGraph()
		providers := 0
		for _, m := range graph {
			if m.Name == "shared" {
				providers = len(m.Providers)
			}
		}
		if providers != 2 {
			t.Fatalf("graph providers = %d, want 2 (static + one dynamic per app)", providers)
		}
	}

	if err := app1.initModules(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := app2.initModules(context.Background()); err != nil {
		t.Fatal(err)
	}
	if app1Hooks != 1 || app2Hooks != 1 {
		t.Fatalf("per-app hooks = %d, %d; want 1, 1", app1Hooks, app2Hooks)
	}
}
