<div align="center">

# 🌿 Grove

**A modern, modular Go backend framework with NestJS-grade developer experience.**

_Composition over magic · compile-time over reflection · clear boundaries from `GET /hello` to microservices._

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Release](https://img.shields.io/badge/release-v1.0.0-blue)](https://github.com/brandonbert8/grove/tags)
[![CI](https://github.com/brandonbert8/grove/actions/workflows/ci.yml/badge.svg)](https://github.com/brandonbert8/grove/actions)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Deps](https://img.shields.io/badge/deps-chi_%2B_x%2Fcrypto-lightgrey)](go.mod)

</div>

## ✨ Why Grove?

| 🧩 | **NestJS-style modules** — `ModuleDef` with imports, providers & controllers. No decorators, no magic: plain structs the compiler understands. |
|---|---|
| 💉 | **Explicit DI** — singletons, transients, lazy singletons & request-scoped (`ProvideRequest`/`InjectRequest`, NestJS `Scope.REQUEST`) with constructor injection. No reflection, no global container. |
| 🛡️ | **Guards & Auth** — `CanActivate`, JWT access + rotating refresh tokens, `bcrypt`, roles. |
| 🔍 | **Pipes** — validate bodies, query, headers & path params with a tag engine you can extend. |
| 🧪 | **Test harness** — drive your app through `httptest`, no booted server needed. |
| 📖 | **OpenAPI 3.1** — generated from your route metadata, served in one line. |
| ⚡ | **Chi engine** — `Grove → Chi → net/http`. Battle-tested routing, Grove-owned API. You never import Chi. |
| 🖥️ | **CLI** — `new` + `generate` scaffolding that actually compiles. |

## 🗺️ Coming from NestJS?

| NestJS | Grove |
|---|---|
| `@Module()` | `ModuleDef` + `app.MustRegisterDefs()` |
| `exports: [Service, Module]` | `Exports` (providers) / `ExportModules` (re-export imports) |
| `@Controller()` / `@Get()` | `XxxController` + `grove.Routes()` + `grove.GET()` with `WithSummary()` options |
| `@Injectable()` + constructor DI | `Singleton` / `Transient` / `Provide` + `grove.Inject[T]` / `grove.Wire(app, NewXxxController)`; `ProvideAs[I]` binds implementations to interfaces, `DependsOn`/`Dep[T]()` declares graph edges |
| `@UseGuards()` / `APP_GUARD` | `UseGuard()` / per-controller `Middleware` / `app.UseGuards()` |
| `@UseInterceptors()` / `APP_INTERCEPTOR` | `app.UseInterceptors()` + `grove.WrapData()` / `MapResponse()` |
| `ValidationPipe` + `@Body()` / `@Query()` / `@Param()` | `grove.HandleBody(fn, 201)` / `pipes.HandleQuery` / `pipes.HandlePath` / `pipes.HandleBodyQuery` / `pipes.HandleBodyPath` (decode + bind + strict-validate + dispatch). `pipes.Body[T]` / `BindQuery` / `BindHeader` / `BindPath` stay as the manual escape hatch |
| `ParseIntPipe` | `pipes.Path[int](c, "id")` — one generic, not one class per type |
| `@ApiOperation` + Swagger | `WithSummary/Tags/Responses/Security` options + `openapi.WithBody[DTO]()` / `WithResponse[DTO]()` (shared `$ref` components) + `openapi.Mount` (+ `openapi.Lint`), with app-scoped schemes via `App.RegisterSecurityScheme` |
| Passport JWT | `auth.Service` + `AuthGuard` + `RequireRole` |
| `bcrypt` | `auth.HashPassword` / `ComparePassword` |
| `OnModuleInit` / `OnModuleDestroy` | `ModuleContext.OnModuleInit` / `OnModuleDestroy` (or `RegisterLifecycle`) |
| `OnApplicationBootstrap` / `OnApplicationShutdown` | `ModuleContext.OnApplicationBootstrap` / `OnApplicationShutdown` |
| Terminus | `HealthModule` / `HealthModuleWithChecks` |
| Micrometer / Actuator metrics | `metrics.New()` + `reg.Middleware()` + `reg.HandlerFunc()` |
| Testing module | `grovtest.TestingModule(t, Mod, Override[S](mock))` (`RequireBody[T]`, `RequireStatus`, `RequireValidationError`) |
| `HttpException` | `HttpError` (+ machine-readable `details`) |
| `nest generate` | `grove generate` (`module\|controller\|service\|resource\|guard\|pipe\|filter\|interceptor`) |
| `nest g resource` | `grove g resource users` (module + service + controller + smoke test) |
| `NestFactory` + `app.listen` | `grove.New()` + `middleware.DefaultChain(app.Logger)` + `app.Listen()` |
| `nest start --watch` | `grove dev` (stdlib polling) / `grove start` / `grove test` / `grove build` |

## 🚀 Quick Start

**Requires Go 1.26+.**

```bash
go install github.com/brandonbert8/grove/cmd/grove@latest
# or from source:
git clone https://github.com/brandonbert8/grove && cd grove && go build ./...
```

```bash
grove new                  # interactive: name, module path, port, docs, install, start
grove new myapp --install  # scripted: scaffold + go mod tidy
cd myapp
grove dev
curl localhost:3000/hello   # {"message":"Hello Grove"}
curl localhost:3000/healthz # {"status":"ok"}
```

Running `grove new` with no arguments asks a few questions (like
`create-next-app`), writes the project, installs dependencies and can
start the dev server for you. Pass `--install` / `--start` to get the
same automation non-interactively.

Or wire it up by hand:

```go
package main

import (
	grove "github.com/brandonbert8/grove/packages/core"
	"github.com/brandonbert8/grove/packages/di"
	"github.com/brandonbert8/grove/packages/middleware"
	"github.com/brandonbert8/grove/packages/router"
)

func main() {
	app := grove.New()
	app.Router.Use(
		middleware.Recovery(app.Logger),
		middleware.RequestID(),
		middleware.Logging(app.Logger),
	)

	app.MustRegister(grove.NewModule("hello", func(app *grove.App) error {
		if err := di.RegisterSingletonAs(app.Container, "Hello Grove"); err != nil {
			return err
		}
		msg, _ := di.ResolveAs[string](app.Container)
		app.Route("GET", "/hello", func(c router.Context) error {
			return c.JSON(200, map[string]string{"message": msg})
		})
		return nil
	}))

	app.MustRegisterDefs(grove.HealthModule(""))

	if err := app.Run(":3000"); err != nil {
		panic(err)
	}
}
```

Run the bundled examples:

```bash
go run ./examples/hello     # minimal: one module, one route
curl localhost:3000/hello

go run ./examples/nest      # NestJS-style: modules, JWT guards, validation
curl -X POST localhost:3000/auth/login -d '{"username":"admin","password":"secret"}'
# {"access_token":"...","refresh_token":"...","expires_in":3600,"token_type":"Bearer"}
curl localhost:3000/users -H "Authorization: Bearer <access_token>"
curl -X POST localhost:3000/auth/refresh -d '{"refresh_token":"<refresh_token>"}'
curl localhost:3000/openapi.json   # generated OpenAPI 3.1 spec
```

## 🧩 NestJS-style modules

Go has no decorators, so Grove uses plain structs: a route table
(`Endpoint`) instead of `@Get()`, and a module definition instead of
`@Module()`. Everything is compile-time checked and reflection-free:

```go
users := &grove.ModuleDef{
    Name:    "users",
    Imports: []*grove.ModuleDef{auth.AuthModule}, // built first, exactly once
    Providers: []grove.Provider{
        grove.Singleton(NewUsersService),
    },
    // Isolated: true, // opt in per module (or app.EnableModuleIsolation())
    // Exports: []string{di.KeyFor[*UsersService]()}, // visible to importers
    Build: grove.Build(NewUsersController, func(ctrl *UsersController) grove.ControllerDef {
        return grove.Routes("/users",
            grove.GET("", ctrl.List,
                grove.WithSummary("List users"),
                grove.WithResponses(map[int]string{200: "users"})),
            grove.GET("/{id}", ctrl.Get, grove.WithSummary("Get user")),
            grove.POST("", ctrl.Create,
                grove.Use(fauth.RequireRole("admin")),
                grove.WithSummary("Create user (admin)")),
        ).WithTags("users")
    }),
}
app.MustRegisterDefs(users)
```

`grove.Build` wires the controller with constructor injection and mounts
its route table, with no `nil, err` plumbing. When the route table needs
the module context too (for example to resolve a guard), use
`grove.BuildWith`, which passes `*grove.ModuleContext` to the definition.

Bind interfaces explicitly and declare dependency edges so validation can
fail before the first request:

```go
Providers: []grove.Provider{
    grove.ProvideAs[UsersRepository](di.Singleton, NewPostgresUsers,
        grove.Dep[*Database]()),
    grove.ProvideAs[UsersService](di.Singleton, NewUsersService,
        grove.Dep[UsersRepository]()),
},
```

`App.Validate` checks declared edges for missing, invisible (isolated
modules), lifetime-incompatible, and cyclic dependencies;
`App.WarmProviders` builds them dependency-first. A `ModuleDef` is an
immutable blueprint: dynamic providers and hooks attach per-App, and a
failed `Register` rolls back its container bindings, staged controllers,
scopes, owners, and lifecycle entries. Registering the same definition in
two Apps is safe.

Because `ModuleDef.Build` receives a `*ModuleContext`, `grove.Inject` /
`grove.Wire` enforce visibility when the module is isolated. Legacy modules keep
app-wide provider visibility; isolated modules resolve only their own
providers, imported `Exports`, and `@Global` exports.

Shared/barrel modules can re-export an imported module (NestJS
`exports: [SomeModule]`) so consumers import one module instead of every
leaf:

```go
shared := &grove.ModuleDef{
    Name:          "shared",
    Imports:       []*grove.ModuleDef{db},
    ExportModules: []*grove.ModuleDef{db},
}
```

API versioning is declarative (NestJS `VersioningType`):

```go
app.EnableVersioning(grove.WithDefaultVersion("1")) // URI: /v1/users
// app.EnableVersioning(grove.WithVersioningType(grove.VersioningHeader))
// app.EnableVersioning(grove.WithVersioningType(grove.VersioningMediaType))

grove.GET("", ctrl.List, grove.WithSummary("List users"))
grove.GET("", ctrl.ListV2, grove.WithSummary("List users"), grove.WithVersion("2"))
```

`ControllerDef.Version` applies to a whole controller; URI versioning
honors `SetGlobalPrefix` (`/api/v1/users`) and excluded prefixes
(`/healthz`). Header/media-type versions share one path and dispatch per
request; an unknown version returns `404` with
`{"code":"API_VERSION_NOT_FOUND"}`.

Handlers return typed errors the router maps automatically, and DTOs
bind declaratively (the official form — decode + bind + strict-validate
+ dispatch in one line, status in one place):

```go
// @Body() + ValidationPipe: method takes the DTO, HandleBody* dispatches.
func (c *UsersController) Create(ctx router.Context, in CreateUserInput) (any, error) {
    return c.svc.Create(in.Name, in.Email), nil // 201 via HandleBodyCreate
}
// Route table:
grove.POST("", grove.HandleBodyCreate(ctrl.Create),
    grove.WithSummary("Create user"),
    openapi.WithBody[CreateUserInput](),
    openapi.WithResponse[User](201, "created user"))

// @Query() / @Param(): structs carry query:/path: tags + validate: rules.
type ListQuery struct {
    Q     string `query:"q"`
    Limit int    `query:"limit" validate:"gte=0,lte=100"`
}
grove.GET("", pipes.HandleQuery(ctrl.List, 200),
    grove.WithQuery(grove.QueryParamTyped("limit", "Max users", false, "integer")))
grove.GET("/{id}", pipes.HandlePath(ctrl.Get, 200))
// Body + query together: pipes.HandleBodyQuery(fn, 201).

// Manual pipes.Body[T] / BindQuery / BindHeader / BindPath stay as the
// escape hatch for handlers needing the raw values mid-logic.
```

`WithBody`/`WithResponse` emit shared `$ref` components, so nested DTOs
are defined once and self-referential types cannot recurse forever.
Register auth schemes per app so multiple apps in one process stay
isolated: `app.RegisterSecurityScheme("bearerAuth", grove.SecurityScheme{Type: "http", Scheme: "bearer"})`.

Errors carry a status, a stable code, details, and an optional cause:

```go
return grove.NewHttpErrorCode(404, "USER_NOT_FOUND", "user not found")
return grove.WrapHttpError(err, 503, "database unavailable")
// JSON: {"error":"user not found","status":404,"code":"USER_NOT_FOUND"}
```

`errors.Is` / `errors.As` still see the wrapped cause. Untyped errors
stay a generic 500 (internals never leak); typed errors keep their
message, `code`, and `details`.

## 🛡️ Middleware & Auth

Production-ready middleware, all `net/http`-friendly and streaming-safe:

| Middleware | What it does |
|---|---|
| `Recovery` | Panics → JSON 500 with stack-trace log |
| `RequestID` | Mint/reuse `X-Request-ID`, echo it, correlate logs |
| `Logging` | Method, path, status, latency (+ `request_id`) |
| `CORS` | Explicit allow-lists, preflights, `ExposeHeaders` |
| `Timeout` | Handler deadline → JSON 503 (race-safe writer) |
| `SecureHeaders` | `nosniff`, `DENY`, `no-referrer`, TLS-only HSTS |
| `RateLimit` | Per-IP token bucket → JSON 429 + honest `Retry-After` |

Metrics are dependency-free and Prometheus-compatible. The middleware
records request counts, in-flight requests, and a duration histogram
labelled by method, matched route pattern, and status; route labels use
patterns (`/users/{id}`) so cardinality stays bounded:

```go
reg := metrics.New(metrics.WithBuckets([]float64{0.01, 0.05, 0.1, 0.5, 1}))
app.Router.Use(reg.Middleware())
app.Route("GET", "/metrics", reg.HandlerFunc())
```

Auth without Passport-phobia:

```go
hash, _ := auth.HashPassword("secret")              // bcrypt
pair, _ := svc.IssuePair("ada", map[string]any{     // access + refresh
    "roles": []string{"admin"},
})
guard := auth.AuthGuard(svc)                        // Bearer guard
adminOnly := auth.RequireRole("admin")              // role guard
next, _ := auth.Rotate(ctx, svc, store, pair.RefreshToken) // single-use rotation
```

## 🧪 Testing

No booted servers. Drive the real app through `httptest`:

```go
cli := grovtest.New(app).Bearer(token)
body := grovtest.RequireBody[map[string]any](t,
    cli.Post(t, "/users", map[string]string{"name": "Ada"}), 201)
// 422s carry machine-readable details:
rec := cli.Post(t, "/users", map[string]string{"name": "x"})
grovtest.RequireStatus(t, rec, 422)
```

## 📖 OpenAPI

Document routes as data, serve the spec in one line:

```go
openapi.Mount(app, "/openapi.json", openapi.Info{
    Title: "My API", Version: "1.0.0",
})
// → paths, params, response codes, bearerAuth schemes — always in sync,
//    because the spec builds lazily from the real router.
```

## ⚙️ Configuration

`PORT` (or `GROVE_PORT`), `DATABASE_URL`, `LOG_LEVEL`
(`debug|info|warn|error`), `APP_NAME`, `ENV`, `HOST`, `JWT_SECRET` — via
environment or a `.env` file discovered from the working directory
upward.

```go
cfg, _ := config.Load()
fmt.Println(cfg.Addr()) // ":3000"

// Fail fast on secrets, catch GROVE_ typos:
cfg := config.MustLoad(
    config.WithRequired("JWT_SECRET", "DATABASE_URL"),
    config.WithStrict(),
)
svc := auth.NewService([]byte(cfg.JWTSecret), cfg.AppName)
```

Application-specific config is a plain struct with tags (no reflection
magic at the call site, no global registry):

```go
type AppConfig struct {
    Port int `env:"PORT" default:"3000"`
    DB   struct {
        URL string `env:"DATABASE_URL" required:"true" secret:"true"`
    }
}
cfg := config.MustLoadAs[AppConfig](
    config.WithRequired("DATABASE_URL"),
    config.WithStrict(),
)
log.Println(config.Redacted(cfg)) // DATABASE_URL=[REDACTED]
```

`LoadAs` supports nested structs, `default`, `required`, `secret`,
`lower`, `aliases`, comma-separated slices, `time.Duration`, and
`Validate() error` on the target type.

Plus lifecycle hooks for the real world. App-level hooks stay global:

```go
app.OnStart(pool.Connect)  // abort boot on error
app.OnStop(pool.Close)     // reversed, after HTTP drain
```

Module hooks run in dependency order and keep resources local:

```go
db := &grove.ModuleDef{
    Name: "db",
    Build: func(m *grove.ModuleContext) error {
        m.OnModuleInit(func(ctx context.Context) error { return pool.Connect(ctx) })
        m.OnModuleDestroy(func(ctx context.Context) error { return pool.Close() })
        return nil
    },
}
app.MustRegisterDefs(db)
```

`OnModuleInit` / `OnApplicationBootstrap` run imports-first; `OnModuleDestroy`
/ `OnApplicationShutdown` run in reverse. Errors are aggregated per phase, and
`m.RegisterLifecycle(provider)` adapts a service that implements the NestJS
interfaces directly.

### Fail-fast boot

Robust systems fail at startup, not on the first request that happens to
touch a broken dependency:

```go
app := grove.MustNew(          // invalid config aborts startup
    grove.WithProviderWarmup(), // build lazy singletons before listening
)
app.ValidateOnStart()          // module graph, exports, duplicate routes/providers
```

`WarmProviders()` can also be called directly (tests, custom boot
sequences). It builds every singleton once, skips transients and
request-scoped providers, and aggregates failures with their DI keys.
Unhandled 5xx responses are logged with method, path, matched route,
status, request id, and the real error; clients still receive the
sanitized `{"error","status"}` envelope, so internals never leak.

`grove new` generates this wiring by default.

## 🖥️ CLI

```text
◆ Grove

A structured backend framework for Go.

Usage:
  grove [flags]
  grove [command]

Create:
  generate    Generate a Grove component
  new         Create a new Grove application

Develop:
  build       Vet, test and compile the project
  check       Format, vet, test and audit the project
  dev         Run with restart on file changes
  start       Run the application
  test        Run the project tests

Inspect:
  doctor      Audit modules, wiring, docs and configuration
  graph       Print the module import graph
  lint        Audit docs coverage and configuration
  routes      List HTTP routes from source
  wire        Count DI providers (wiring smoke check)

Other:
  help        Help about any command
  version     Print the Grove CLI version

Examples:
  grove new
  grove new api
  cd api
  grove dev
  grove g module users
```

```bash
grove new                               # interactive setup wizard
grove new demo --install --start        # automated: scaffold, tidy, run
grove new demo --grove-version v0.2.0   # pin the framework version
grove g module billing                  # scaffold + register in main.go
grove g resource billing                # slice: module + service + controller + smoke test
grove g resource billing --crud         # full REST: list/get/create/update/delete + test
grove g controller billing              # add a controller (reports wiring)
grove g service billing                 # add a service (patches providers)
grove g guard jwt                       # CanActivate guard (also: pipe|filter|interceptor)
grove dev                               # restart on source/config changes
grove start --prod                      # run the app (go run .)
grove test                              # run the project tests
grove test -- -race ./...               # pass go test flags after --
grove build                             # vet + test + compile
grove check                             # gofmt + vet + tests + architecture audit
grove check --skip-tests                # fast formatting + architecture gate
grove wire --emit                       # generate wire_gen.go static DI wiring
grove graph --format mermaid            # module graph (mermaid|dot|json)
grove routes                            # source-level route table
grove routes --method GET --format json # filter + machine-readable output
grove doctor                            # modules + wiring + docs + config audit
grove version                           # CLI + Go + OS
grove --no-color new demo               # plain output for CI/logs
grove --verbose new demo                # debug details
```

The CLI groups commands by workflow, suggests close command names on typos,
and exits `2` for usage errors (missing names, unknown flags). Machine-readable
`routes --format json` and `graph --format ...` output stays pipeable because
warnings are kept off stdout.

`grove doctor` also enforces an optional architecture contract in
`grove.arch.yaml` (no YAML dependency, parsed as a small subset):

```yaml
forbid_cycles: true
modules:
  users:
    allow_imports: [auth, database] # whitelist; any other import fails
  billing:
    deny_imports:
      - users
      - "*" # deny everything
```

`grove graph --format mermaid|dot|json` prints the same source-level
module graph for review.

`grove check` is the maintainability gate to run before committing or in CI:
it fails on unformatted files (`gofmt -l`), vet or test failures, and the same
module/wiring/architecture audit as `grove doctor`. New projects ship with a
`grove.arch.yaml` contract and a README that documents `grove check`, so the
project starts with reviewable boundaries instead of retrofitting them later.

Generated code compiles — CI even builds a fresh scaffold to prove it.

## Development

```bash
make test     # go test ./...
make check    # format check + vet + tests + build
make doctor   # framework architecture and wiring audit
make race     # go test -race ./... (needs cgo)
make cover    # coverage profile + per-function summary
make bench    # benchmarks with allocation counts
make vet
```

CI enforces formatting, vet, build, tests, race, and a fresh-scaffold
smoke test on Ubuntu, and runs build + tests on Windows and macOS.
Advisory staticcheck and govulncheck jobs surface findings without
blocking the build while the baseline is triaged. Fuzz tests cover JWT
verification, `.env` parsing, validation tags, and router patterns;
benchmarks cover the router, DI container, OpenAPI builder, metrics
registry, and validation engine.

## 🏗️ Project Structure

```
grove/
├── cmd/grove/            # CLI entrypoint (new/generate/version)
├── examples/hello/       # Minimal example: GET /hello with DI
├── examples/nest/        # NestJS-style: modules, auth, validation
├── packages/
│   ├── core/             # App, Module, ModuleDef, HttpError, guards, lifecycle, health, docs
│   ├── router/           # Router interface + Chi engine, Body binding
│   ├── di/               # Singleton/transient/lazy-singleton container, generics
│   ├── config/           # Typed Config, .env + environment loading
│   ├── logger/           # Logger interface + slog backend
│   ├── middleware/       # Recovery, Logging, CORS, RequestID, Timeout, SecureHeaders, RateLimit
│   ├── metrics/          # Prometheus-compatible HTTP metrics (registry, middleware, exposition)
│   ├── pipes/            # Validation engine, Body/Query/Header/Path binding, Page, strict mode
│   ├── auth/             # JWT pairs + rotation, bcrypt, AuthGuard, RequireRole/AnyRole
│   ├── grovtest/         # HTTP test harness (JSON client, Decode, RequireStatus)
│   ├── openapi/          # OpenAPI 3.1 from App.Docs (+Mount)
│   └── cli/              # CLI implementation (new + generate)
├── internal/             # Private module internals (no public API)
├── docs/architecture.md  # Design rationale
├── scripts/              # Dev helpers
```

Package rules: `core` composes the leaf packages; leaves never import
upward (except `middleware` → `router, logger`; `metrics` → `router`;
`pipes`/`auth` → `router, core` for HttpError; `grovtest` → `core, config,
di, router`; and `openapi` → `core, router`).
No cycles, no global mutable state.

HTTP engine: `Grove → Chi → net/http`. Chi
(`github.com/go-chi/chi/v5`) is the internal router — matching, path
params, groups, 404/405 — while Grove owns handlers, middleware,
`router.Context`, and JSON errors. App code never imports Chi; see
`docs/architecture.md`. Escape hatches: `ctx.Request()`,
`ctx.ResponseWriter()`, `app.Handler()`.

## 🗺️ Roadmap

**Phase 2 (done)** — `generate` commands, `ModuleDef` with imports,
`ControllerDef` route tables, guards/interceptors (`CanActivate`,
`UseGuard`, `Chain`), typed `HttpError` mapped by the router, request
validation (`pipes`), JWT auth package, lazy singleton factories.

**v0.2.0 (done)** — Chi as the default HTTP engine (`Grove → Chi →
net/http`), JSON 404/405, `RequestID`/`Timeout`/`SecureHeaders`/
`RateLimit` middleware, lifecycle hooks (`OnStart`/`OnStop`) +
`HealthModule`, endpoint docs metadata + OpenAPI 3.1 (`openapi`),
`grovtest` harness, typed `Path`/`Query` pipes + custom rules,
`uuid`/`url` validators, error `details` over the wire, working
`grove new` scaffold — plus hardening: mutex-safe registration,
lazy `Status()`, strict `BindQuery`, streaming-safe logging,
stack-trace recovery, honest `Retry-After`, drain-before-stop,
bcrypt + refresh rotation, required/strict config, self-wiring
`generate`, lazy OpenAPI with query/responses/bearer docs, and CI.

**Observability (done)** — dependency-free Prometheus metrics registry,
HTTP middleware with bounded-cardinality route labels, in-flight gauge,
duration histogram, and a text exposition handler.

**v1.0.0 (done)** — runtime-only DI (`Singleton`/`Transient` +
request-scoped `ProvideRequest`/`InjectRequest` via
`grove.RequestScope`, the NestJS `Scope.REQUEST` equivalent), strict
providers + export validation opt-in, `SetGlobalPrefix("/v1")` scaffold
default, `ENV` validation, transactional module registration, provider
warmup, and a full CRUD resource generator
(`grove g resource <name> --crud`). No DB/migrations (bring
Prisma/TypeORM-style tooling, wire pools via `OnStart`/`OnStop`) and no
Docker/K8s scaffolds by design. OTel stays optional.

**v1.x** — incremental ergonomics: more generator options, richer
`grove doctor`/`grove check` rules, and continued performance work.
`grove wire --emit` stays experimental and is not required.

**Later** — WebSockets (`packages/ws`), gRPC (`packages/grpc`), GraphQL,
cron jobs, queue workers, plugin system, OTel middleware, Docker/K8s
scaffolds, compile-time DI codegen research.

See `docs/architecture.md` for where each piece integrates.

## 📄 License

MIT — see [LICENSE](LICENSE). Built with 💚 and stdlib-first Go.
