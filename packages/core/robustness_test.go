package grove

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/brandonbert8/grove/packages/di"
	"github.com/brandonbert8/grove/packages/logger"
	"github.com/brandonbert8/grove/packages/router"
)

func TestWarmProvidersBuildsSingletons(t *testing.T) {
	builds := 0
	app := New()
	app.MustRegister((&ModuleDef{
		Name: "warm",
		Providers: []Provider{
			ProvideNamed("warm.value", di.Singleton, func(*di.Container) (any, error) {
				builds++
				return "ready", nil
			}),
		},
	}).AsModule())

	if err := app.WarmProviders(); err != nil {
		t.Fatalf("WarmProviders() = %v", err)
	}
	if err := app.WarmProviders(); err != nil {
		t.Fatalf("second WarmProviders() = %v", err)
	}
	if builds != 1 {
		t.Fatalf("singleton built %d times, want 1", builds)
	}
}

func TestWarmProvidersFailsBeforeListening(t *testing.T) {
	app := New()
	app.WarmProvidersOnStart()
	app.MustRegister((&ModuleDef{
		Name: "broken",
		Providers: []Provider{
			ProvideNamed("broken.value", di.Singleton, func(*di.Container) (any, error) {
				return nil, errors.New("database unavailable")
			}),
		},
	}).AsModule())

	err := app.RunWith(ServerOptions{Addr: "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "provider warmup failed") {
		t.Fatalf("RunWith() = %v, want warmup failure before listen", err)
	}
	if !strings.Contains(err.Error(), "database unavailable") {
		t.Fatalf("RunWith() error lost the cause: %v", err)
	}
}

func TestUnhandledServerErrorIsLogged(t *testing.T) {
	var buf bytes.Buffer
	app := New(WithLogger(logger.New(logger.StdOptions{Out: &buf})))
	app.Route("GET", "/boom", func(router.Context) error {
		return errors.New("boom secret")
	})
	buf.Reset()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/boom", nil)
	req.Header.Set("X-Request-ID", "req-123")
	app.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "boom secret") {
		t.Fatalf("response leaked internals: %s", rec.Body.String())
	}
	logged := buf.String()
	if !strings.Contains(logged, "unhandled request error") {
		t.Fatalf("missing server error log: %s", logged)
	}
	if !strings.Contains(logged, "boom secret") {
		t.Fatalf("log must carry the real error: %s", logged)
	}
	if !strings.Contains(logged, "req-123") {
		t.Fatalf("log must correlate the request id: %s", logged)
	}
}

func TestClientErrorsAreNotLoggedAsServerErrors(t *testing.T) {
	var buf bytes.Buffer
	app := New(WithLogger(logger.New(logger.StdOptions{Out: &buf})))
	app.Route("GET", "/missing", func(router.Context) error {
		return NotFound("missing")
	})
	buf.Reset()

	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/missing", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if strings.Contains(buf.String(), "unhandled request error") {
		t.Fatalf("4xx must not be logged as a server error: %s", buf.String())
	}
}
