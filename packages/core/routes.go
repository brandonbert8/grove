package grove

import "github.com/brandonbert8/grove/packages/router"

// Routes builds a ControllerDef from a prefix and its endpoints, removing
// the `ControllerDef{... Endpoints: []grove.Endpoint{...}}` boilerplate:
//
//	return grove.Routes("/users",
//	    grove.GET("", ctrl.List, grove.WithSummary("List users")),
//	    grove.POST("", grove.HandleBodyCreate(ctrl.Create)),
//	)
//
// Chain WithTags, WithSecurity, WithMiddleware, WithVersion, or Add to
// add controller-wide metadata and routes:
//
//	return grove.Routes("/users",
//	    grove.GET("", ctrl.List),
//	).WithTags("users").WithSecurity("bearerAuth").WithMiddleware(guard)
//
// It is a plain value constructor, so grove routes still discovers the
// endpoints at source level.
func Routes(prefix string, endpoints ...Endpoint) ControllerDef {
	return ControllerDef{
		Prefix:    prefix,
		Endpoints: append([]Endpoint(nil), endpoints...),
	}
}

// Add returns a copy of c with endpoints appended. Use it for conditional
// route tables without mutating the receiver:
//
//	c := grove.Routes("/users", grove.GET("", ctrl.List))
//	if ctrl.Admin {
//	    c = c.Add(grove.DELETE("/{id}", ctrl.Delete))
//	}
func (c ControllerDef) Add(endpoints ...Endpoint) ControllerDef {
	out := c.clone()
	out.Endpoints = append(out.Endpoints, endpoints...)
	return out
}

// WithTags returns a copy of c with controller-wide docs tags appended.
// The method mirrors the package-level WithTags endpoint option while
// keeping controller and route metadata distinct.
func (c ControllerDef) WithTags(tags ...string) ControllerDef {
	out := c.clone()
	out.Tags = append(out.Tags, tags...)
	return out
}

// WithSecurity returns a copy of c with controller-wide security schemes
// appended (the @ApiBearerAuth equivalent for every route).
func (c ControllerDef) WithSecurity(schemes ...string) ControllerDef {
	out := c.clone()
	out.Security = append(out.Security, schemes...)
	return out
}

// WithMiddleware returns a copy of c with middleware appended to every
// route (guards, interceptors, pipes).
func (c ControllerDef) WithMiddleware(mw ...router.Middleware) ControllerDef {
	out := c.clone()
	for _, m := range mw {
		if m != nil {
			out.Middleware = append(out.Middleware, m)
		}
	}
	return out
}

// WithVersion returns a copy of c whose endpoints share version v.
func (c ControllerDef) WithVersion(v string) ControllerDef {
	out := c.clone()
	out.Version = v
	return out
}

// clone copies the controller's slices so fluent values never mutate a
// shared backing array.
func (c ControllerDef) clone() ControllerDef {
	c.Endpoints = append([]Endpoint(nil), c.Endpoints...)
	c.Middleware = append([]router.Middleware(nil), c.Middleware...)
	c.Tags = append([]string(nil), c.Tags...)
	c.Security = append([]string(nil), c.Security...)
	return c
}
