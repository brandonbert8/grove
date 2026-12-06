# Grove Architecture

## Why a modular architecture

Grove applications are composed of **modules** (`packages/core.Module`):
a module wires routes, providers, and sub-resources into the `App`.
Modules never import sibling modules; shared code lives in packages they
both import. This gives:

- **Independent reasoning** — each module can be read, tested, and
  replaced in isolation.
- **Team scaling** — `users`, `billing`, and `health` evolve without
  merge conflicts in a central route file.
- **Phased growth** — controllers, guards, interceptors, cron jobs, and
  queue workers (see `packages/core/extensions.go`) all attach through
  the same `Module.Register(app)` seam, so Phase 2 features do not
  require re-architecting Phase 1 apps.

## Why compile-time friendly DI

`packages/di` resolves dependencies through **explicit constructor
injection**: factories receive the `*Container` and call `Resolve`
themselves. There is no struct-tag scanning, no interface-to-impl
guessing, and no hidden graph building. The only reflection is a single
`reflect.TypeOf` used to derive default generic keys — and even that is
documented as the seam where generated code plugs in.

Consequences:

- Wiring failures are ordinary Go errors returned from `Register` /
  `Resolve`, visible at startup and testable with plain unit tests.
- A future `grove generate` step can emit static wiring (plain
  constructor calls) that replaces container resolution with zero
  runtime cost and full `go vet` / dead-code coverage.
- No global container: each `App` owns its `*di.Container`, so tests
  run in parallel without shared mutable state.

## Why minimal reflection

Reflection defeats the Go toolchain: it hides call graphs from the
compiler, the linker, linters, and IDE navigation, and it moves errors
from build time to request time. Grove's rule is:

> If it can be a function call, it must be a function call.

Reflection is limited to two leaf, startup-only helpers: DI key
derivation (`di.keyFor[T]`) and `config.LoadAs[T]` struct-tag decoding.
Everything else — routing, middleware, logging, versioning — is
interfaces plus composition.

## Package responsibilities

| Package | Owns | Must NOT import |
|---|---|---|
| `core` (`packages/core`) | `App`, `Module`, `ModuleDef` + `ControllerDef` + `Endpoint` (+docs metadata), `ModuleContext` isolation, validation/graph, API versioning (URI/header/media type), `HttpError` (+code/details/cause), guards/interceptors (`CanActivate`, `UseGuard`, `Chain`), lifecycle (`Run`/`Listen`, `OnStart`/`OnStop`, `HealthModule`, `Docs`), declarative handlers (`HandleBody`, `Controllers`), `ExceptionFilter` | `middleware`, `pipes`, `auth`, `cli` (leaf `httperr` + `validate` allowed) |
| `router` (`packages/router`) | `Router` interface, `Context` (+`Body` binding), `RoutePattern` matched-pattern introspection, Chi-backed `DefaultRouter`, `Statuser` + `ErrorResponse` mapping, `FromHTTP` std adapter | `core`, `di`, `config` |
| `di` (`packages/di`) | `Container`, singleton/transient/lazy-singleton lifetimes, generic helpers, exported `KeyFor` | any sibling package |
| `config` (`packages/config`) | Typed `Config`, `LoadAs[T]` struct-tag decoding, redaction, `.env` parsing, env precedence | any sibling package |
| `logger` (`packages/logger`) | `Logger` interface, `slog` backend | any sibling package |
| `middleware` (`packages/middleware`) | Recovery (+stack), Logging (+request_id, streaming-safe), CORS (+expose), RequestID, Timeout (JSON 503), SecureHeaders, RateLimit (honest Retry-After, proxy-aware) over `router` | `core` |
| `metrics` (`packages/metrics`) | Dependency-free registry, HTTP middleware (counts, in-flight gauge, duration histogram, bounded route labels), Prometheus text exposition | `core` |
| `cli` (`packages/cli`) | cobra tree (`new`, `generate`, `version`, `lint`, `wire`, `graph`, `routes`, `doctor`, `build`, `start`, `test`, `dev`), module-graph + route-table AST scanners, generators returning `FileChange` events, `ui` design system (theme, no-color, verbose), ldflags/buildinfo versioning | `core` internals beyond templates |
| `pipes` (`packages/pipes`) | Tag validation engine (`required,min,max,len,gte,lte,email,uuid,url,oneof` + `RegisterRule` + `ValidateStrict`), `ValidateBody`, `BindQuery` (strict), `BindHeader`, `BindPath`, `Page`, typed `Parse`/`Path`/`Query` | `router`, `core` (HttpError only) |
| `auth` (`packages/auth`) | HS256 JWT + bcrypt passwords, access/refresh pairs with rotation, `AuthGuard`, `RequireRole`/`RequireAnyRole` | `router`, `core` (HttpError, guards only) |
| `grovtest` (`packages/grovtest`) | HTTP test harness: JSON client, `Decode`, `RequireStatus` | sibling packages (imports `core` App only) |
| `openapi` (`packages/openapi`) | OpenAPI 3.1 from `App.Docs` (+`Mount`) | `router`, `core` (App only) |

Dependency direction: bottom layer `{router, di, config, logger}` ←
`core` ← `{middleware, metrics, pipes, auth, grovtest, openapi}`; `cli` is
standalone (templates only); `examples/*` compose everything. `core` never
imports upward, so there are no cycles. `grovtest` may use `config`, `di`, and
`router` to build realistic test applications, and `openapi` may use `router`
for HTTP mounting; neither package is allowed to import other feature packages.

The dependency direction is executable, not just a convention. `grove doctor`
scans non-test Go files under `packages/` and reports imports that cross a
forbidden boundary. This keeps changes reviewable and catches architectural
regressions before they become package cycles. `make check` remains the
fast, dependency-free local gate; `grove doctor` adds the architecture and
module-graph audit.

## HTTP engine: Grove → Chi → net/http

Grove is NOT a router. Chi (`github.com/go-chi/chi/v5`, the only
runtime dependency) is the internal HTTP engine; `net/http` remains
the transport. Layering:

```text
Grove App / Modules / Controllers / Endpoints
   ↓  (Grove Router API: Handle/Use/Group/Routes, HandlerFunc, Middleware)
Chi (method+path matching, path params, 404/405 dispatch)
   ↓
net/http
```

Rules:

- Application code never imports Chi. Controllers register through
  `ControllerDef`/`Endpoint`, guards and pipes stay Grove types, and
  `Param()` reads Chi URL params internally (`chi.URLParam` with a
  `PathValue` fallback for contexts built outside the mux).
- `DefaultRouter` keeps the pre-Chi `Router` interface (same `Use`,
  verbs, `Handle`, `Group`, `Routes`) so modules and the CLI are
  untouched. Route patterns keep the `{id}` syntax, which Chi and the
  old `ServeMux` share; an empty endpoint path still mounts exactly at
  its group prefix. Registration is fail-fast (unknown methods panic
  with a Grove message, never poison the mutex) and last-wins: GET
  routes mirror HEAD for ServeMux parity unless HEAD is explicit, and
  re-registration replaces instead of shadowing.
- Middleware layering: **global** (`app.Router.Use`) wraps `ServeHTTP`
  around the whole mux, so Recovery/Logging/CORS observe every request
  including 404/405 and preflights. **Group/route** middleware composes
  per route (outermost group first, route innermost). No Chi middleware
  is used; std `func(http.Handler) http.Handler` middleware adapts in
  via `router.FromHTTP`.
- Error representation is Grove's: handler errors map through
  `router.Statuser` (usually `*grove.HttpError`), and unmatched paths
  / wrong methods answer Grove-shaped JSON
  (`{"error","status"}`) instead of stdlib text/plain.
- Escape hatches: `ctx.Request()`, `ctx.ResponseWriter()`, and
  `app.Handler() http.Handler` (httptest, custom `http.Server`,
  proxies, serverless). Chi is swappable later by re-implementing the
  small `Router` interface — no Gin/Echo/Fiber adapters are planned
  for v1.

## Phase 2 design notes

- **No decorators, no magic.** Go cannot attach metadata to methods, so
  NestJS decorators map to plain data: `Endpoint{Method, Path, Handler}`
  instead of `@Get()`, `ModuleDef{Imports, Providers, Controllers}`
  instead of `@Module()`. Route tables are ordinary slices the compiler
  and `go vet` fully understand.
- **Lazy singletons.** `di.RegisterSingletonFactory` builds on first
  resolve and caches, so provider order within and across modules never
  matters and import cycles surface as errors at resolve time, not as
  initialization-order bugs.
- **Module encapsulation is opt-in until v1.** `ModuleDef.Isolated` (or
  `app.EnableModuleIsolation()`) makes a module resolve only its own
  providers, imported modules' `Exports`, and `@Global` exports.
  `ModuleDef.Build(func(m *grove.ModuleContext) error)` receives the
  scoped context, so `grove.Inject` / `grove.Wire` fail with an
  actionable message when a provider is not visible. Legacy modules keep
  app-wide visibility (empty `Exports` = fully public); isolated modules
  export only explicit entries and cannot share provider keys.
  `ModuleDef.ExportModules` re-exports an imported module's public
  providers (NestJS `exports: [SomeModule]`), so a shared/barrel module
  can expose a leaf without forcing every consumer to import it. The
  re-export must appear in `Imports`; `Register` and `App.Validate`
  reject missing, self, and unbuilt re-exports.
- **Architecture rules are data.** `grove.arch.yaml` declares module
  import allow/deny lists and an optional cycle check; `grove doctor`
  enforces it against the source-level AST graph. The core runtime never
  reads YAML, so `App.Validate()` stays dependency-free and usable in
  tests.
- **Typed errors instead of exception filters.** Handlers return
  `*grove.HttpError`; the router maps any `router.Statuser` to its status
  automatically. No filter chain to configure for the 95% case.
- **Validation without extra dependencies.** `pipes` implements its own tag
  engine (`required,min,max,len,gte,lte,email,oneof` + nesting) rather
  than pulling a validation library, keeping the framework's leaves
  dependency-free (Chi is the only runtime dependency, confined to
  `packages/router`).
  Unknown rules are ignored so custom tags coexist.
- **JWT without dependencies.** HS256 with `crypto/hmac` + stdlib
  base64/JSON. Fail-closed: empty secret panics at construction, malformed
  and expired tokens are 401s. Password hashing alone uses
  `golang.org/x/crypto/bcrypt` — the framework's only non-Chi dependency.
- **Generated code must compile.** `grove generate` output is verified by
  building it inside the module in CI fashion; constructor-name agreement
  across files is covered by unit tests.

## DX layer (v0.2.0): NestJS ergonomics, Go runtime

Grove copies NestJS developer experience, never its runtime magic:

- **Lifecycle hooks.** App-level `app.OnStart` / `app.OnStop` remain
  global. Module-scoped hooks are explicit and deterministic:
  `ModuleContext.OnModuleInit` / `OnApplicationBootstrap` run
  imports-first at startup; `OnModuleDestroy` / `OnApplicationShutdown`
  run in reverse at shutdown. `RegisterLifecycle(provider)` adapts a
  service implementing the NestJS-style interfaces. Startup failures
  aggregate every module error, then run destroy hooks and app OnStop
  before returning. Shutdown drains HTTP first so in-flight handlers
  keep their resources, then releases them. `Run` also sets
  Slowloris-safe header/read/write timeouts; `WithShutdownTimeout`
  bounds the whole sequence.
- **Health.** `grove.HealthModule("")` mounts `GET /healthz` like any
  module — no special server path. `HealthModuleWithChecks` adds
  Terminus-style indicators with 200/503 semantics and a per-check
  timeout.
- **Metrics.** `packages/metrics` provides a dependency-free registry
  with Prometheus text exposition. `reg.Middleware()` records
  `http_requests_total`, `http_requests_in_flight`, and
  `http_request_duration_seconds`, labelled by method, matched route
  pattern, and status. `router.RoutePattern` exposes the Chi-matched
  pattern after dispatch, so dynamic paths collapse to
  `/users/{id}` instead of unbounded raw URLs. `reg.HandlerFunc()`
  serves the scrape endpoint through the normal router.
- **Docs as data.** `grove.WithSummary/WithDescription/WithTags/
  WithQuery/WithResponses/WithSecurity` options on `GET/POST/...` (the
  `@ApiOperation`/`@ApiQuery`/`@ApiResponse`/`@ApiBearerAuth`
  equivalent) fill `Endpoint{Summary, ...}`, recorded into `App.Docs()`
  at `Register` time (`App.Route` and `App.RecordDocs` cover non-module
  routes; raw `Router` use stays invisible by design);
  `packages/openapi` renders OpenAPI 3.1 — paths, params, response
  codes, bearer schemes — and lazy `openapi.Mount` serves it in one
  line, always current. `openapi.Lint` audits missing summaries and
  responses like a docs-coverage `vet`.
- **Declarative binding (official form).** `grove.HandleBody*` for
  bodies plus `pipes.HandleQuery` / `pipes.HandlePath` /
  `pipes.HandleBodyQuery` / `pipes.HandleBodyPath` for params:
  controller methods take `(ctx, dto)` and return
  `(payload, error)`, the wrapper owns decode + bind +
  strict-validate + status dispatch. `pipes.Body[T]`
  / `BindQuery` / `BindHeader` / `BindPath` stay as the manual
  escape hatch; `pipes.Path[T]` / `pipes.Query[T]` coerce single
  params with `*HttpError` 400s (the `ParseIntPipe` equivalent, but
  one generic instead of one class per type); `RegisterRule` adds
  custom validators (the custom-decorator equivalent).
- **Controllers, not handlers.** User route structs are named
  `XxxController` (the `@Controller()` equivalent); `router.HandlerFunc`
  stays the low-level function type. `grove.Inject` / `grove.Wire` /
  `grove.Wire2` / `grove.ControllerFor` remove `ResolveAs` boilerplate
  from `BuildControllers`, and `app.UseGuards/UseInterceptors/UsePipes`
  are the `APP_GUARD` / `APP_INTERCEPTOR` / `APP_PIPE` equivalent.
- **Rich errors over the wire.** `HttpError.Details` (e.g. validation
  field failures) now serializes as `{"error","status","details"}` via
  a structural router↔core contract — no import cycle.
- **Guards that survive JWT round-trips.** `RequireRole` accepts
  `[]any`, `[]string`, and single-string role claims (JSON decode
  yields `[]any`; hand-built claims usually `[]string`); plus
  `RequireAnyRole`.
- **Real auth.** `bcrypt` password hashing, access + single-use refresh
  pairs (`IssuePair`/`Rotate` over a `RefreshStore`, in-memory
  included), secrets wired from `config` (`JWT_SECRET` +
  `WithRequired` fail-fast).
- **Fail-fast boot.** Lazy singletons keep provider order irrelevant,
  but they can hide a broken graph until the first request. `App.
  WarmProviders` resolves every singleton once (transients and
  request-scoped providers are skipped) and joins all failures, while
  `WarmProvidersOnStart` / `WithProviderWarmup` runs it after module
  initialization and before the listener opens. `ValidateOnStart`
  remains side-effect free and audits modules, exports, providers, and
  duplicate routes. The `grove new` scaffold enables both by default and
  uses `MustNew` so config errors abort boot instead of falling back to
  development defaults.
- **Observable failures.** The default error path logs unhandled 5xx
  errors with method, path, matched route pattern, status, request id,
  and the real error before writing the sanitized JSON envelope. Clients
  never see internals; operators still get correlation with the request
  logs produced by `middleware.Logging`.
- **Zero-friction setup.** `grove new` without arguments is an
  interactive wizard (create-next-app style): it asks for the module
  path, port, OpenAPI docs, module isolation, dependency install and
  whether to start the server, writes a ready `.env`, runs `go mod tidy`
  and can boot the app. `--install`/`--start` provide the same
  automation non-interactively for CI and scripts.
- **Maintainable by default.** `grove check` is one gate for local and
  CI use: `gofmt -l`, `go vet`, `go test`, then the same module/wiring/
  architecture audit as `grove doctor` (reused via `AuditProject`, so
  the two commands cannot drift). `grove new` scaffolds a
  `grove.arch.yaml` contract and a README documenting the gate, so new
  projects start with reviewable boundaries. Generated modules use
  `grove.Build` instead of hand-rolled `Controllers` closures, keeping
  wiring to one expression per controller.
- **Test harness.** `packages/grovtest` drives `App.Handler()` through
  `httptest` with JSON bodies, `Bearer`, `Decode[T]`, `RequireStatus`
  — the `Test.createTestingModule` equivalent without a server.

## Future integration points

All reserved in `packages/core/extensions.go` (guards, interceptors, and
pipes are implemented since Phase 2; lifecycle hooks, health, docs,
grovtest, and the middleware pack since v0.2.0; the rest remains reserved):

- **Services** — plain structs with constructors in `di` (`Provide` for
  injecting constructors, `Provide0` for zero-arg ones).
- **WebSockets** (`packages/ws`), **gRPC** (`packages/grpc`),
  **GraphQL** (`packages/graphql`) — sibling transports composed with
  `App`, never inside `core`'s HTTP path.
- **Cron** (`packages/cron`), **Queue** (`packages/queue`) — background
  runners started/stopped with `App` lifecycle.
 - **Plugins** — `Plugin.Apply(app)` before `app.Run`.
- **v1.0.0 (done):** runtime-only DI (`Singleton`/`Transient` plus
  request-scoped `di.RequestScoped` resolved from a per-request
  `di.Scope`: `grove.RequestScope` middleware + `grove.InjectRequest`,
  the NestJS `Scope.REQUEST` equivalent). `grove wire --emit` codegen
  is parked as post-v1 research, OTel stays optional, and there are no
  DB/migration or Docker/K8s scaffolds (wire external stores via
  `OnStart`/`OnStop`).
