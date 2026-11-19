package grove

import (
	"context"
	"strings"
	"testing"

	"github.com/brandonbert8/grove/packages/di"
)

type greeting interface{ Greet() string }

type englishGreeting struct{}

func (englishGreeting) Greet() string { return "hello" }

type missingDependency struct{}

func TestProvideAsResolvesInterface(t *testing.T) {
	app := New()
	app.MustRegister((&ModuleDef{
		Name: "greeting",
		Providers: []Provider{
			ProvideAs[greeting](di.Singleton, func(*di.Container) (greeting, error) {
				return englishGreeting{}, nil
			}),
		},
	}).AsModule())

	got, err := di.ResolveAs[greeting](app.Container)
	if err != nil {
		t.Fatalf("ResolveAs[greeting]() = %v", err)
	}
	if got.Greet() != "hello" {
		t.Fatalf("Greet() = %q, want hello", got.Greet())
	}
}

func TestProvideValueAsTopologicalWarmup(t *testing.T) {
	app := New()
	var built []string
	app.MustRegister((&ModuleDef{
		Name: "graph",
		Providers: []Provider{
			Provide0Named("last", di.Singleton, func() any {
				built = append(built, "last")
				return "last"
			}, "middle"),
			Provide0Named("middle", di.Singleton, func() any {
				built = append(built, "middle")
				return "middle"
			}, "first"),
			Provide0Named("first", di.Singleton, func() any {
				built = append(built, "first")
				return "first"
			}),
		},
	}).AsModule())

	if err := app.WarmProviders(); err != nil {
		t.Fatalf("WarmProviders() = %v", err)
	}
	want := []string{"first", "middle", "last"}
	if strings.Join(built, ",") != strings.Join(want, ",") {
		t.Fatalf("build order = %v, want %v", built, want)
	}
}

func TestValidateDependsOnUnknownProvider(t *testing.T) {
	app := New()
	app.MustRegister((&ModuleDef{
		Name: "users",
		Providers: []Provider{
			ProvideNamed("users.service", di.Singleton, func(*di.Container) (any, error) {
				return "svc", nil
			}, Dep[*missingDependency]()),
		},
	}).AsModule())

	err := app.Validate()
	if err == nil || !strings.Contains(err.Error(), `depends on unknown provider`) {
		t.Fatalf("Validate() = %v, want unknown dependency", err)
	}
}

func TestValidateDependsOnInvisibleProvider(t *testing.T) {
	app := New()
	app.EnableModuleIsolation()
	auth := &ModuleDef{
		Name:      "auth",
		Providers: []Provider{ProvideValueAs[isoService](isoService{name: "auth"})},
	}
	users := &ModuleDef{
		Name: "users",
		Providers: []Provider{
			ProvideNamed("users.service", di.Singleton, func(*di.Container) (any, error) {
				return "svc", nil
			}, Dep[isoService]()),
		},
	}
	app.MustRegister(auth.AsModule(), users.AsModule())

	err := app.Validate()
	if err == nil || !strings.Contains(err.Error(), "cannot see dependency") {
		t.Fatalf("Validate() = %v, want visibility problem", err)
	}
}

func TestValidateDependsOnRequestScopedFromSingleton(t *testing.T) {
	app := New()
	app.MustRegister((&ModuleDef{
		Name: "request",
		Providers: []Provider{
			ProvideRequestNamed("request.ctx", func(*di.Container, context.Context) (any, error) {
				return nil, nil
			}),
			ProvideNamed("request.service", di.Singleton, func(*di.Container) (any, error) {
				return "svc", nil
			}, "request.ctx"),
		},
	}).AsModule())

	err := app.Validate()
	if err == nil || !strings.Contains(err.Error(), "request-scoped") {
		t.Fatalf("Validate() = %v, want request-scoped lifetime problem", err)
	}
}

func TestValidateDependencyCycle(t *testing.T) {
	app := New()
	app.MustRegister((&ModuleDef{
		Name: "cycle",
		Providers: []Provider{
			Provide0Named("a", di.Singleton, func() any { return "a" }, "b"),
			Provide0Named("b", di.Singleton, func() any { return "b" }, "a"),
		},
	}).AsModule())

	err := app.Validate()
	if err == nil || !strings.Contains(err.Error(), "provider dependency cycle") {
		t.Fatalf("Validate() = %v, want dependency cycle", err)
	}
	if err := app.WarmProviders(); err == nil || !strings.Contains(err.Error(), "dependency cycle") {
		t.Fatalf("WarmProviders() = %v, want dependency cycle", err)
	}
}
