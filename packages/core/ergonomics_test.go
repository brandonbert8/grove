package grove

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brandonbert8/grove/packages/router"
)

type ergoSingleton struct{ Name string }
type ergoTransient struct{ Name string }
type ergoErr struct{ Name string }

func newErgoSingleton() *ergoSingleton { return &ergoSingleton{Name: "singleton"} }
func newErgoTransient() *ergoTransient { return &ergoTransient{Name: "transient"} }
func newErgoErr() (*ergoErr, error)    { return &ergoErr{Name: "err"}, nil }

func TestProviderConstructorHelpers(t *testing.T) {
	app := New()
	if err := app.RegisterDefs(&ModuleDef{
		Name: "ergo",
		Providers: []Provider{
			Singleton(newErgoSingleton),
			Transient(newErgoTransient),
			SingletonErr(newErgoErr),
		},
	}); err != nil {
		t.Fatal(err)
	}

	s1, err := Inject[*ergoSingleton](app)
	if err != nil {
		t.Fatal(err)
	}
	s2, err := Inject[*ergoSingleton](app)
	if err != nil {
		t.Fatal(err)
	}
	if s1 != s2 {
		t.Fatal("Singleton must return the same instance")
	}

	t1, err := Inject[*ergoTransient](app)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := Inject[*ergoTransient](app)
	if err != nil {
		t.Fatal(err)
	}
	if t1 == t2 {
		t.Fatal("Transient must build a new instance per resolution")
	}

	e, err := Inject[*ergoErr](app)
	if err != nil || e.Name != "err" {
		t.Fatalf("SingletonErr = %+v, %v", e, err)
	}
}

func TestRoutesBuilder(t *testing.T) {
	guard := func(next router.HandlerFunc) router.HandlerFunc { return next }
	base := Routes("/users",
		GET("", okHandler, WithSummary("List users")),
	)
	base = base.WithTags("users").
		WithSecurity("bearerAuth").
		WithMiddleware(guard).
		WithVersion("2").
		Add(POST("", okHandler, WithSummary("Create user")))

	if base.Prefix != "/users" {
		t.Fatalf("Prefix = %q", base.Prefix)
	}
	if len(base.Endpoints) != 2 {
		t.Fatalf("Endpoints = %d, want 2", len(base.Endpoints))
	}
	if len(base.Tags) != 1 || base.Tags[0] != "users" {
		t.Fatalf("Tags = %v", base.Tags)
	}
	if len(base.Security) != 1 || base.Security[0] != "bearerAuth" {
		t.Fatalf("Security = %v", base.Security)
	}
	if len(base.Middleware) != 1 {
		t.Fatalf("Middleware = %d", len(base.Middleware))
	}
	if base.Version != "2" {
		t.Fatalf("Version = %q", base.Version)
	}
}

func TestRoutesBuilderDoesNotMutateOriginal(t *testing.T) {
	base := Routes("/users", GET("", okHandler))
	derived := base.WithTags("users").Add(DELETE("/{id}", okHandler))
	if len(base.Tags) != 0 || len(base.Endpoints) != 1 {
		t.Fatalf("base mutated: tags=%v endpoints=%d", base.Tags, len(base.Endpoints))
	}
	if len(derived.Tags) != 1 || len(derived.Endpoints) != 2 {
		t.Fatalf("derived = %v, endpoints=%d", derived.Tags, len(derived.Endpoints))
	}
}

func TestRegisterDefsSkipsNil(t *testing.T) {
	app := New()
	app.MustRegisterDefs(nil, &ModuleDef{Name: "one"}, nil)
	if got := len(app.Modules()); got != 1 {
		t.Fatalf("modules = %d, want 1", got)
	}
}

func TestRoutesBuilderMounts(t *testing.T) {
	app := New()
	app.MustRegisterDefs(&ModuleDef{
		Name: "ergo",
		Build: func(m *ModuleContext) error {
			m.Controller(Routes("/ping",
				GET("", func(c router.Context) error {
					return c.JSON(200, map[string]string{"ok": "1"})
				}),
			).WithTags("ops"))
			return nil
		},
	})
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":"1"`) {
		t.Fatalf("GET /ping = %d %q", rec.Code, rec.Body.String())
	}
}
