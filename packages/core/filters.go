package grove

import (
	"context"
	"errors"
	"net/http"

	"github.com/brandonbert8/grove/packages/router"
)

// ExceptionFilter handles handler errors (NestJS @Catch equivalent).
//
// Return nil when the error was handled (response already written).
// Return a non-nil error to fall through to the next filter / default
// Grove JSON mapping. Filters run outermost-first: global, then
// controller middleware, then route.
type ExceptionFilter interface {
	Catch(c router.Context, err error) error
}

// FilterFunc adapts a plain function into an ExceptionFilter.
type FilterFunc func(c router.Context, err error) error

// Catch implements ExceptionFilter.
func (f FilterFunc) Catch(c router.Context, err error) error { return f(c, err) }

// UseFilters registers global exception filters (APP_FILTER equivalent).
func (a *App) UseFilters(filters ...ExceptionFilter) {
	for _, f := range filters {
		if f != nil {
			a.filters = append(a.filters, f)
		}
	}
	if dr, ok := a.Router.(interface {
		SetErrorHandler(func(router.Context, error))
	}); ok {
		dr.SetErrorHandler(a.handleError)
	}
}

// handleError runs filters then falls back to the router default.
//
// Unhandled 5xx errors are logged with request correlation before the
// response is written. The client still receives the sanitized Grove
// envelope (internals never leak); the log carries the real error so
// production incidents stay diagnosable.
func (a *App) handleError(c router.Context, err error) {
	for _, f := range a.filters {
		if ferr := f.Catch(c, err); ferr == nil {
			return
		} else {
			err = ferr
		}
	}
	if a.Logger != nil && c != nil && c.Request() != nil {
		// Client disconnects surface as context.Canceled; they are not
		// server faults and logging them would drown real incidents.
		if status := errorStatus(err); status >= 500 && !errors.Is(err, context.Canceled) {
			fields := []any{
				"error", err.Error(),
				"status", status,
				"method", c.Request().Method,
				"path", c.Request().URL.Path,
			}
			if route := router.RoutePattern(c); route != "" {
				fields = append(fields, "route", route)
			}
			if id := requestIDOf(c); id != "" {
				fields = append(fields, "request_id", id)
			}
			a.Logger.Error("unhandled request error", fields...)
		}
	}
	router.WriteError(c, err)
}

// errorStatus maps err to its HTTP status, defaulting to 500 for
// untyped errors (matching router.WriteError).
func errorStatus(err error) int {
	var se router.Statuser
	if errors.As(err, &se) {
		if status := se.StatusCode(); status >= 400 && status <= 599 {
			return status
		}
	}
	return http.StatusInternalServerError
}

// requestIDHeader is the de-facto correlation header set by Grove's
// RequestID middleware. core cannot import middleware (leaf layering),
// so the contract is the header itself: response first, inbound second.
const requestIDHeader = "X-Request-ID"

// requestIDOf returns the request id visible on the response or request.
func requestIDOf(c router.Context) string {
	if id := c.ResponseWriter().Header().Get(requestIDHeader); id != "" {
		return id
	}
	return c.Request().Header.Get(requestIDHeader)
}

// filterMiddleware ensures controller-scoped routes also pass errors
// through global filters even on custom Router implementations without
// a SetErrorHandler hook.
func (a *App) filterMiddleware() router.Middleware {
	return func(next router.HandlerFunc) router.HandlerFunc {
		return func(c router.Context) error {
			if err := next(c); err != nil {
				a.handleError(c, err)
				return nil
			}
			return nil
		}
	}
}
