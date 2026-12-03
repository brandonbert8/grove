package grove

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/brandonbert8/grove/packages/config"
	"github.com/brandonbert8/grove/packages/di"
	"github.com/brandonbert8/grove/packages/logger"
	"github.com/brandonbert8/grove/packages/router"
)

// App is the Grove application object.
//
// It composes the replaceable framework pieces: Router for HTTP,
// Container for dependency injection, Config for typed settings, and
// Logger for structured output. Construct with New and functional
// options, attach behavior with Register, then serve with Run.
//
// v0.3: use NewE/MustNew for fail-fast config, SetGlobalPrefix for
// versioning (NestJS setGlobalPrefix), and UseFilters for @Catch-style
// exception filters.
type App struct {
	// Router handles HTTP. Swap via WithRouter.
	Router router.Router
	// Container holds application dependencies. Swap via WithContainer.
	Container *di.Container
	// Config holds typed settings. Swap via WithConfig.
	Config *config.Config
	// Logger receives framework and (optionally) app logs.
	Logger logger.Logger

	modules []Module
	// moduleDefs tracks every *ModuleDef built into the app, including
	// modules pulled in through Imports (depth-first registration order).
	// App.ModuleGraph and App.Validate read it.
	moduleDefs []*ModuleDef
	// moduleRuntimes holds the per-App mutable state for each built
	// definition (dynamic providers and lifecycle hooks). ModuleDef
	// itself is never mutated, so one definition can be reused across
	// Apps and tests safely.
	moduleRuntimes []*moduleRuntime
	runtimeByDef   map[*ModuleDef]*moduleRuntime
	// lifecycle holds module-scoped hooks in depth-first registration
	// order. Imports run before importers; shutdown reverses the list.
	lifecycle []moduleLifecycle
	// moduleControllers groups mounted ControllerDefs by module name for
	// graph/diagnostics output (BuildControllers results included).
	moduleControllers map[string][]ControllerInfo
	// moduleScopes holds the per-module resolution context (visibility
	// rules) created during Register.
	moduleScopes map[*ModuleDef]*ModuleContext
	// globalScopes lists @Global modules visible to every module.
	globalScopes []*ModuleContext
	// moduleIsolation makes every ModuleDef isolated by default. Opt-in
	// until v1; ModuleDef.Isolated opts in per module regardless.
	moduleIsolation bool
	// routes records every route mounted through the App API for
	// duplicate detection in Validate. Raw Router use stays invisible.
	routes []routeRegistration
	// builtModules dedupes *ModuleDef registration so shared imports
	// build exactly once even when imported by several modules.
	builtModules map[*ModuleDef]bool
	// globalModules tracks @Global modules already applied.
	globalModules map[*ModuleDef]bool

	// starts runs before listening (OnModuleInit / OnApplicationBootstrap);
	// stops runs during shutdown in reverse order (OnApplicationShutdown).
	starts []StartFunc
	stops  []StopFunc
	// shutdownTimeout bounds starts, stops, and graceful drain.
	shutdownTimeout time.Duration
	// docs mirrors mounted endpoint metadata for docs/tooling.
	docs []EndpointDoc
	// docsVersion increments whenever docs changes. Caches (notably
	// openapi.Mount) use it to invalidate without missing late routes.
	docsVersion uint64
	// securitySchemes holds OpenAPI schemes registered on this app.
	// openapi.RegisterSecurityScheme remains a process-wide fallback.
	securityMu             sync.RWMutex
	securitySchemes        map[string]SecurityScheme
	securitySchemesVersion uint64
	// globalPrefix scopes every controller route (e.g. "v1" → "/v1/...").
	// Excluded prefixes (health, docs) bypass it.
	globalPrefix     string
	excludedPrefixes []string
	// versioning configures API versioning (URI, header, or media type).
	versioning versioningConfig
	// versionDispatchers merges header/media-type versions that share a
	// method+path into one router handler.
	versionDispatchers map[string]*versionDispatcher
	// filters run on handler errors, outermost-first (NestJS @Catch).
	filters []ExceptionFilter
	// strictProviders makes duplicate provider keys fail fast instead
	// of first-wins (TestingModule overrides aside). Opt-in via
	// EnableStrictProviders; default keeps v0.2 compat.
	strictProviders bool
	// enforceExports validates ModuleDef.Exports refer to registered
	// providers via VerifyExports. Opt-in via EnableExportScoping;
	// resolution itself stays app-wide until v1 scoping lands.
	enforceExports bool
	// providerOwners tracks which module registered each provider key,
	// powering duplicate diagnostics and VerifyExports.
	providerOwners map[string]string
	// validateOnStart runs App.Validate before OnStart hooks (opt-in via
	// ValidateOnStart or WithValidation).
	validateOnStart bool
	// warmProviders eagerly builds lazy singletons after module
	// initialization and before listening (opt-in via
	// WarmProvidersOnStart or WithProviderWarmup).
	warmProviders bool
}

// StartFunc boots a resource (DB pool, cron, queue) before serving.
type StartFunc func(ctx context.Context) error

// StopFunc releases a resource during shutdown.
type StopFunc func(ctx context.Context) error

// Option customizes an App.
type Option func(*App)

// WithRouter replaces the default ServeMux-based router.
func WithRouter(r router.Router) Option {
	return func(a *App) {
		if r != nil {
			a.Router = r
		}
	}
}

// WithContainer replaces the default DI container.
func WithContainer(c *di.Container) Option {
	return func(a *App) {
		if c != nil {
			a.Container = c
		}
	}
}

// WithConfig replaces the loaded configuration.
func WithConfig(cfg *config.Config) Option {
	return func(a *App) {
		if cfg != nil {
			a.Config = cfg
		}
	}
}

// WithLogger replaces the default slog-based logger.
func WithLogger(l logger.Logger) Option {
	return func(a *App) {
		if l != nil {
			a.Logger = l
		}
	}
}

// WithShutdownTimeout bounds startup hooks, shutdown hooks, and the
// graceful drain (default 10s).
func WithShutdownTimeout(d time.Duration) Option {
	return func(a *App) {
		if d > 0 {
			a.shutdownTimeout = d
		}
	}
}

// WithGlobalPrefix scopes every controller route (NestJS setGlobalPrefix).
// Use WithGlobalPrefixExcluded for health/docs probes that stay unprefixed.
func WithGlobalPrefix(prefix string, excluded ...string) Option {
	return func(a *App) { a.SetGlobalPrefix(prefix, excluded...) }
}

// WithValidation runs App.Validate before startup hooks. It is the
// option form of ValidateOnStart.
func WithValidation() Option {
	return func(a *App) { a.validateOnStart = true }
}

// WithProviderWarmup eagerly builds lazy singleton providers after module
// initialization and before listening. It is the option form of
// WarmProvidersOnStart.
func WithProviderWarmup() Option {
	return func(a *App) { a.warmProviders = true }
}

// SetGlobalPrefix scopes every subsequently registered controller route.
// An empty prefix clears versioning. Excluded prefixes bypass it exactly
// (e.g. "/healthz", "/openapi.json").
func (a *App) SetGlobalPrefix(prefix string, excluded ...string) {
	p := normalizePrefix(prefix)
	a.globalPrefix = p
	a.excludedPrefixes = append([]string(nil), excluded...)
}

// GlobalPrefix returns the configured prefix ("" when unset).
func (a *App) GlobalPrefix() string { return a.globalPrefix }

// normalizePrefix ensures "" or "/v1" shape.
func normalizePrefix(p string) string {
	if p == "" || p == "/" {
		return ""
	}
	if p[0] != '/' {
		p = "/" + p
	}
	for len(p) > 1 && p[len(p)-1] == '/' {
		p = p[:len(p)-1]
	}
	return p
}

// prefixedPath applies the global prefix unless path is excluded.
// Exclusions match exactly or on a "/" boundary (/healthz excludes
// /healthz and /healthz/live, never /healthz2).
func (a *App) prefixedPath(path string) string {
	if a.globalPrefix == "" {
		return path
	}
	if a.isExcluded(path) {
		return path
	}
	if path == "" || path == "/" {
		return a.globalPrefix
	}
	return a.globalPrefix + path
}

// isExcluded reports whether path bypasses the global prefix and URI
// versioning. Exclusions match exactly or on a "/" boundary.
func (a *App) isExcluded(path string) bool {
	for _, ex := range a.excludedPrefixes {
		if ex == "" {
			continue
		}
		if path == ex || strings.HasPrefix(path, ex+"/") {
			return true
		}
	}
	return false
}

// mountController registers one ControllerDef honoring the global prefix
// and the active exception filters.
func (a *App) mountController(c ControllerDef) { a.mountControllerFor("", c) }

// mountControllers mounts a module's staged controller table and turns
// router-registration panics (invalid pattern, strict duplicate, nil
// handler) into a normal error. Route/docs/controller metadata already
// recorded for the module is rolled back; the underlying router is
// append-only, so callers must still treat a failed mount as fatal.
func (a *App) mountControllers(module string, defs []ControllerDef) (err error) {
	if len(defs) == 0 {
		return nil
	}
	routesLen := len(a.routes)
	docsLen := len(a.docs)
	docsVersion := a.docsVersion
	ctrlLen := len(a.moduleControllers[module])
	defer func() {
		if r := recover(); r != nil {
			a.routes = a.routes[:routesLen]
			a.docs = a.docs[:docsLen]
			a.docsVersion = docsVersion
			if ctrlLen == 0 {
				delete(a.moduleControllers, module)
			} else {
				a.moduleControllers[module] = a.moduleControllers[module][:ctrlLen]
			}
			err = fmt.Errorf("grove: module %q controllers: %v", module, r)
		}
	}()
	for _, c := range defs {
		a.mountControllerFor(module, c)
	}
	return nil
}

// mountControllerFor is mountController with module ownership recorded
// for graph and diagnostics.
func (a *App) mountControllerFor(module string, c ControllerDef) {
	base := a.prefixedPath(c.Prefix)
	if a.moduleControllers == nil {
		a.moduleControllers = make(map[string][]ControllerInfo)
	}
	info := ControllerInfo{Prefix: base}
	for _, e := range c.Endpoints {
		version := a.effectiveVersion(c, e)
		if a.isExcluded(c.Prefix) {
			version = ""
		}
		prefix := base
		if a.versioning.enabled && a.versioning.typ == VersioningURI && version != "" {
			prefix = a.versionedPrefix(c.Prefix, version)
		}
		method := strings.ToUpper(strings.TrimSpace(e.Method))
		routePath := router.JoinPath(prefix, e.Path)
		if routePath == "" {
			routePath = "/"
		} else if !strings.HasPrefix(routePath, "/") {
			routePath = "/" + routePath
		}

		dispatch := a.versioning.enabled &&
			(a.versioning.typ == VersioningHeader || a.versioning.typ == VersioningMediaType) &&
			version != ""
		if dispatch {
			key := method + " " + routePath
			d := a.versionDispatcher(key)
			mw := append(append([]router.Middleware(nil), c.Middleware...), e.Middleware...)
			d.add(version, Chain(mw...)(e.Handler))
			info.Routes = append(info.Routes, method+" "+routePath)
			if !d.registered {
				a.routes = append(a.routes, routeRegistration{Method: method, Path: routePath, Module: module})
				a.recordDocs(ControllerDef{Prefix: prefix, Tags: c.Tags, Security: c.Security, Endpoints: []Endpoint{e}})
				g := a.Router.Group(prefix, a.filterMiddleware())
				g.Handle(e.Method, e.Path, d.handle)
				d.registered = true
			}
			continue
		}

		info.Routes = append(info.Routes, method+" "+routePath)
		a.routes = append(a.routes, routeRegistration{Method: method, Path: routePath, Module: module})
		a.recordDocs(ControllerDef{Prefix: prefix, Tags: c.Tags, Security: c.Security, Endpoints: []Endpoint{e}})
		g := a.Router.Group(prefix, append([]router.Middleware{a.filterMiddleware()}, c.Middleware...)...)
		g.Handle(e.Method, e.Path, e.Handler, e.Middleware...)
	}
	a.moduleControllers[module] = append(a.moduleControllers[module], info)
}

// New builds an App with sane defaults and the given options.
//
// v0.2 compatibility: config load failures fall back to development
// defaults. For fail-fast behavior use NewE/MustNew.
func New(opts ...Option) *App {
	cfg, err := config.Load()
	if err != nil {
		// Config is best-effort here; callers needing strict loading
		// should pass WithConfig(config.MustLoad(...)) explicitly.
		// Fall back to an empty config rather than panicking in a library.
		cfg = &config.Config{Port: 3000, LogLevel: "info", Env: "development"}
	}
	app := &App{
		Router:          router.New(),
		Container:       di.New(),
		Config:          cfg,
		Logger:          logger.New(logger.StdOptions{Level: logger.ParseLevel(cfg.LogLevel)}),
		shutdownTimeout: 10 * time.Second,
	}
	for _, opt := range opts {
		opt(app)
	}
	// Wire exception filters into the router error path (best-effort:
	// DefaultRouter exposes the hook; custom routers keep Statuser).
	if dr, ok := app.Router.(interface {
		SetErrorHandler(func(router.Context, error))
	}); ok {
		dr.SetErrorHandler(app.handleError)
	}
	return app
}

// NewE builds an App but returns config load failures instead of
// silently falling back to development defaults (v0.3 fail-fast).
func NewE(opts ...Option) (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	app := &App{
		Router:          router.New(),
		Container:       di.New(),
		Config:          cfg,
		Logger:          logger.New(logger.StdOptions{Level: logger.ParseLevel(cfg.LogLevel)}),
		shutdownTimeout: 10 * time.Second,
	}
	for _, opt := range opts {
		opt(app)
	}
	if dr, ok := app.Router.(interface {
		SetErrorHandler(func(router.Context, error))
	}); ok {
		dr.SetErrorHandler(app.handleError)
	}
	return app, nil
}

// MustNew is like NewE but panics on config failure. Prefer it in main.
func MustNew(opts ...Option) *App {
	app, err := NewE(opts...)
	if err != nil {
		panic(err)
	}
	return app
}

// Register attaches modules in order. Registration errors abort the chain.
// Re-registering the same *ModuleDef is a no-op (shared imports build
// once): it is skipped without duplicate logs or Modules() entries.
func (a *App) Register(mods ...Module) error {
	for _, m := range mods {
		if m == nil {
			continue
		}
		if ad, ok := m.(moduleDefAdapter); ok && ad.m != nil {
			if a.builtModules != nil && a.builtModules[ad.m] {
				continue
			}
		}
		if err := m.Register(a); err != nil {
			return err
		}
		if _, ok := m.(moduleDefAdapter); !ok {
			if h := hooksFrom(m); !h.empty() {
				a.lifecycle = append(a.lifecycle, moduleLifecycle{name: m.Name(), hooks: h})
			}
		}
		a.modules = append(a.modules, m)
		a.Logger.Info("module registered", "module", m.Name())
	}
	return nil
}

// MustRegister is like Register but panics on error. Useful in examples.
func (a *App) MustRegister(mods ...Module) {
	if err := a.Register(mods...); err != nil {
		panic(err)
	}
}

// RegisterDefs registers ModuleDefs directly, so application code does not
// need the AsModule adapter:
//
//	app.MustRegisterDefs(users.UsersModule, grove.HealthModule(""))
//
// It is equivalent to app.Register with each def.AsModule() and keeps the
// same ordering, dedupe, and error behavior. Nil definitions are skipped.
func (a *App) RegisterDefs(defs ...*ModuleDef) error {
	mods := make([]Module, 0, len(defs))
	for _, d := range defs {
		if d == nil {
			continue
		}
		mods = append(mods, d.AsModule())
	}
	return a.Register(mods...)
}

// MustRegisterDefs is like RegisterDefs but panics on error. It is the
// concise default for main() wiring.
func (a *App) MustRegisterDefs(defs ...*ModuleDef) {
	if err := a.RegisterDefs(defs...); err != nil {
		panic(err)
	}
}

// Modules returns the registered modules in registration order.
func (a *App) Modules() []Module {
	return append([]Module(nil), a.modules...)
}

// Resolve returns the dependency registered under name from the app
// container. It makes *App satisfy Resolver, so grove.Inject and
// grove.Wire accept both an App and a ModuleContext.
func (a *App) Resolve(name string) (any, error) { return a.Container.Resolve(name) }

// EnableStrictProviders makes duplicate provider keys an error at
// Register time (fail fast on copy-paste modules). Testing overrides
// via Container.Replace before Register still win: pre-replaced keys
// are treated as intentional mocks and skipped, not errored.
func (a *App) EnableStrictProviders() { a.strictProviders = true }

// EnableModuleIsolation makes every subsequently registered ModuleDef
// isolated by default (NestJS-style provider visibility). Modules can
// still opt in individually with ModuleDef.Isolated; @Global modules
// remain visible everywhere. Non-isolated apps keep v0.2 behavior.
func (a *App) EnableModuleIsolation() { a.moduleIsolation = true }

// ModuleIsolation reports whether isolation is enabled app-wide.
func (a *App) ModuleIsolation() bool { return a.moduleIsolation }

// EnableExportScoping opts into validating ModuleDef.Exports: every
// entry must name a provider the module (or its imports) registered.
// Call VerifyExports after Register to fail fast on typos. This is the
// stepping stone to full NestJS exports enforcement without breaking
// v0.2 apps that rely on app-wide visibility.
func (a *App) EnableExportScoping() { a.enforceExports = true }

// VerifyExports checks every registered ModuleDef's Exports name a
// known provider. It returns an error naming the module + missing key.
// No-op unless EnableExportScoping was called.
func (a *App) VerifyExports() error {
	if !a.enforceExports {
		return nil
	}
	for _, m := range a.modules {
		ad, ok := m.(moduleDefAdapter)
		if !ok || ad.m == nil {
			continue
		}
		for _, e := range ad.m.Exports {
			if e == "" {
				return fmt.Errorf("grove: module %q exports empty provider name", ad.m.displayName())
			}
			if !a.Container.Has(e) {
				return fmt.Errorf("grove: module %q exports unknown provider %q (did you add grove.Provide for it?)", ad.m.displayName(), e)
			}
		}
	}
	return nil
}

// WarmProviders eagerly resolves every lazily registered singleton so a
// broken dependency graph fails during boot instead of on the first
// request that touches it. Transient and request-scoped providers are
// skipped because they are not process-wide state.
//
// It is safe to call more than once: the container caches singletons.
// Prefer WarmProvidersOnStart (or WithProviderWarmup) in production so
// this happens automatically before the server accepts traffic.
func (a *App) WarmProviders() error {
	names, deps := a.providerGraph()
	order, cycle := topoProviders(names, deps)
	if len(cycle) > 0 {
		return fmt.Errorf("grove: provider warmup failed: dependency cycle %s", strings.Join(cycle, " -> "))
	}
	if err := a.Container.WarmOrdered(order); err != nil {
		return fmt.Errorf("grove: provider warmup failed: %w", err)
	}
	return nil
}

// WarmProvidersOnStart makes Run/Listen warm providers after module
// initialization hooks and before listening. This turns lazy singletons
// into fail-fast boot checks: a missing dependency or a failing
// constructor aborts startup instead of surfacing as a request error.
func (a *App) WarmProvidersOnStart() { a.warmProviders = true }

// OnStart registers app-wide hooks that run in order before Run starts
// listening (open shared pools, start crons, warm caches). For resources
// owned by one module prefer ModuleContext.OnModuleInit /
// OnApplicationBootstrap: those run in dependency order. A hook failure
// aborts startup and Run returns the error.
func (a *App) OnStart(fns ...StartFunc) {
	for _, fn := range fns {
		if fn != nil {
			a.starts = append(a.starts, fn)
		}
	}
}

// OnStop registers app-wide hooks that run in reverse order during
// shutdown (close shared pools, flush queues). Module-owned resources should use
// ModuleContext.OnModuleDestroy / OnApplicationShutdown. App hooks run
// after module hooks and the HTTP drain, so in-flight handlers still
// have their resources while draining.
func (a *App) OnStop(fns ...StopFunc) {
	for _, fn := range fns {
		if fn != nil {
			a.stops = append(a.stops, fn)
		}
	}
}
