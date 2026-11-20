package grove

import "sync/atomic"

// SecurityScheme is one OpenAPI components.securitySchemes entry.
type SecurityScheme struct {
	Type         string `json:"type"`
	Scheme       string `json:"scheme,omitempty"`
	BearerFormat string `json:"bearerFormat,omitempty"`
}

// RegisterSecurityScheme registers a scheme on this app. Prefer it over
// the package-level openapi.RegisterSecurityScheme so apps in the same
// process cannot overwrite each other's schemes. Register during boot,
// before Mount serves the spec.
func (a *App) RegisterSecurityScheme(name string, scheme SecurityScheme) {
	if name == "" {
		return
	}
	a.securityMu.Lock()
	if a.securitySchemes == nil {
		a.securitySchemes = map[string]SecurityScheme{}
	}
	a.securitySchemes[name] = scheme
	a.securityMu.Unlock()
	atomic.AddUint64(&a.securitySchemesVersion, 1)
}

// LookupSecurityScheme returns an app-scoped scheme.
func (a *App) LookupSecurityScheme(name string) (SecurityScheme, bool) {
	a.securityMu.RLock()
	scheme, ok := a.securitySchemes[name]
	a.securityMu.RUnlock()
	return scheme, ok
}

// SecuritySchemesVersion increments whenever an app-scoped scheme is
// registered. openapi.Mount uses it to invalidate its cached document.
func (a *App) SecuritySchemesVersion() uint64 {
	return atomic.LoadUint64(&a.securitySchemesVersion)
}
