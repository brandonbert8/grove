package middleware

import (
	"net/http"

	"github.com/brandonbert8/grove/packages/logger"
	"github.com/brandonbert8/grove/packages/router"
)

// DefaultChain returns the stock NestJS-style middleware stack:
// Recovery outermost, then RequestID, Logging, and SecureHeaders.
// It is the one-line equivalent of wiring the four by hand:
//
//	app.Router.Use(middleware.DefaultChain(app.Logger)...)
//
// Place it first in Use so RequestID correlates every log line.
func DefaultChain(log logger.Logger) []router.Middleware {
	return []router.Middleware{
		Recovery(log),
		RequestID(),
		Logging(log),
		SecureHeaders(),
	}
}

// ProductionChain extends DefaultChain with response compression.
// CORS, RateLimit, and Timeout stay opt-in: CORS needs explicit
// allow-lists, RateLimit is process-local, and Timeout breaks
// Hijacker/Flusher so it belongs on specific groups/routes, not
// globally. See their constructors for the per-app tuning:
//
//	app.Router.Use(middleware.DefaultChain(app.Logger)...)
//	app.Router.Use(middleware.Compress())
//	v1 := app.Router.Group("/v1", middleware.Timeout(5*time.Second))
func ProductionChain(log logger.Logger) []router.Middleware {
	return append(DefaultChain(log), Compress())
}

// statusRecorder captures the status code for logging. router.Writer
// preserves Flush/Hijack/Push/Unwrap/ReadFrom through the wrapper.
type statusRecorder struct {
	*router.Writer
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wrote {
		r.status = code
		r.wrote = true
		r.ResponseWriter.WriteHeader(code)
	}
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(b)
}

// Wrote reports whether headers were committed.
func (r *statusRecorder) Wrote() bool { return r.wrote }

// Flush commits the implicit 200 before forwarding so SSE and streaming
// handlers keep working behind Logging.
func (r *statusRecorder) Flush() {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	r.Writer.Flush()
}
