package grove

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegisterRollbackOnBuildError(t *testing.T) {
	app := New()
	app.MustRegister((&ModuleDef{
		Name:      "base",
		Providers: []Provider{namedProvider("base.provider")},
	}).AsModule())

	lifecycleBefore := len(app.lifecycle)
	fail := true
	def := &ModuleDef{
		Name:      "broken",
		Providers: []Provider{namedProvider("broken.static")},
		Build: func(m *ModuleContext) error {
			m.Provide(namedProvider("broken.dynamic"))
			m.Controller(ControllerDef{
				Prefix:    "/broken",
				Endpoints: []Endpoint{GET("", graphOK)},
			})
			m.OnModuleInit(func(context.Context) error { return nil })
			if fail {
				return errors.New("boom")
			}
			return nil
		},
	}

	err := app.Register(def.AsModule())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Register() = %v, want build failure", err)
	}
	for _, name := range []string{"broken.static", "broken.dynamic"} {
		if app.Container.Has(name) {
			t.Fatalf("provider %q leaked after rollback", name)
		}
		if _, ok := app.providerOwners[name]; ok {
			t.Fatalf("provider owner %q leaked after rollback", name)
		}
	}
	if _, ok := app.moduleScopes[def]; ok {
		t.Fatal("module scope leaked after rollback")
	}
	if app.runtimeByDef[def] != nil {
		t.Fatal("module runtime leaked after rollback")
	}
	if len(app.lifecycle) != lifecycleBefore {
		t.Fatalf("lifecycle grew from %d to %d after rollback", lifecycleBefore, len(app.lifecycle))
	}
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/broken", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("staged route served after rollback: status %d", rec.Code)
	}
	if _, err := app.Container.Resolve("base.provider"); err != nil {
		t.Fatalf("pre-existing provider lost: %v", err)
	}

	fail = false
	if err := app.Register(def.AsModule()); err != nil {
		t.Fatalf("retry after rollback: %v", err)
	}
	for _, name := range []string{"broken.static", "broken.dynamic"} {
		if !app.Container.Has(name) {
			t.Fatalf("provider %q missing after successful retry", name)
		}
	}
	rec = httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/broken", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("route not mounted after retry: status %d", rec.Code)
	}
}

func TestRegisterRollbackOnControllerMountPanic(t *testing.T) {
	app := New()
	docCount := len(app.Docs())
	def := &ModuleDef{
		Name:      "bad-route",
		Providers: []Provider{namedProvider("bad.provider")},
		Build: func(m *ModuleContext) error {
			m.Controller(ControllerDef{
				Prefix: "/bad",
				Endpoints: []Endpoint{{
					Method:  "BOGUS",
					Handler: graphOK,
				}},
			})
			return nil
		},
	}

	err := app.Register(def.AsModule())
	if err == nil || !strings.Contains(err.Error(), "controllers") {
		t.Fatalf("Register() = %v, want controller mount error", err)
	}
	if app.Container.Has("bad.provider") {
		t.Fatal("provider leaked after controller mount failure")
	}
	if _, ok := app.providerOwners["bad.provider"]; ok {
		t.Fatal("provider owner leaked after controller mount failure")
	}
	if got := len(app.Docs()); got != docCount {
		t.Fatalf("docs grew from %d to %d after failed mount", docCount, got)
	}
}

func TestStartHookFailureRunsStopHooks(t *testing.T) {
	app := New()
	stopped := false
	app.OnStart(func(context.Context) error { return errors.New("boom") })
	app.OnStop(func(context.Context) error {
		stopped = true
		return nil
	})

	if err := app.Run(":0"); err == nil {
		t.Fatal("Run must fail when a start hook fails")
	}
	if !stopped {
		t.Fatal("OnStop hooks did not run after a failed OnStart")
	}
}

func TestModuleStartupFailureRunsShutdownHooks(t *testing.T) {
	app := New()
	destroyed, shut := false, false
	app.MustRegister((&ModuleDef{
		Name: "broken",
		Hooks: ModuleHooks{
			Init: []func(context.Context) error{
				func(context.Context) error { return errors.New("init failed") },
			},
			Destroy: []func(context.Context) error{
				func(context.Context) error { destroyed = true; return nil },
			},
			Shutdown: []func(context.Context) error{
				func(context.Context) error { shut = true; return nil },
			},
		},
	}).AsModule())

	if err := app.Run(":0"); err == nil || !strings.Contains(err.Error(), "module startup failed") {
		t.Fatalf("Run() = %v, want module startup failure", err)
	}
	if !destroyed {
		t.Fatal("OnModuleDestroy did not run after startup failure")
	}
	if !shut {
		t.Fatal("OnApplicationShutdown did not run after startup failure")
	}
}
