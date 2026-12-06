# Changelog

All notable changes to Grove are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project
adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- Interactive `grove new` wizard (create-next-app style): with no
  arguments it asks for project name, Go module path, port, OpenAPI
  docs, module isolation, dependency install and whether to start the
  server, then scaffolds and configures everything. The generated
  project gets a ready-to-run `.env` with the chosen port.
- `--install` and `--start` flags on `grove new` for the same automation
  non-interactively (CI, scripts).
- `grove g resource <name> --crud` generates a complete REST slice:
  list, get, create, update and delete, with typed path params, a
  validated update DTO and an end-to-end smoke test. It builds on the
  new `pipes.HandleBodyPath`/`HandleBodyPathOK` declarative handlers
  (the `@Body()` + `@Param()` pair), so update endpoints bind body and
  path in one line. The scaffold smoke test now compiles and runs a
  generated CRUD resource.
- `pipes.HandleBodyPath` / `HandleBodyPathOK` complete the declarative
  handler family for body+path endpoints, with the same 400/422
  contract as `HandleBody`, `HandleQuery` and `HandlePath`.

### Changed

- Source is gofmt-clean again (including LF normalization for
  reproducible formatting checks on Windows), so `grove check`,
  `make check` and CI agree.

## [1.0.0] - 2026-12-05

The first stable release. Grove v1 targets large, long-lived Go
projects: NestJS-grade structure without runtime magic, a small
dependency surface (Chi + bcrypt), and fail-fast defaults.

### Added

- Low-boilerplate wiring: `App.RegisterDefs` / `MustRegisterDefs` accept
  `*ModuleDef` directly (no `AsModule()`), `grove.Routes(prefix, endpoints...)`
  replaces `ControllerDef{... Endpoints: []grove.Endpoint{...}}`, and the
  chainable `WithTags`/`WithSecurity`/`WithMiddleware`/`WithVersion`/`Add`
  methods keep route tables readable. `grove routes` understands `Routes`.
- `grove.Singleton`, `grove.Transient`, `grove.SingletonErr`, and
  `grove.TransientErr` build providers from plain constructors without the
  `di` import or lifetime argument: `grove.Singleton(NewUsersService)`.
- `grove new` and `grove generate` now emit the concise wiring above, so
  new modules and scaffolds start with less repetitive code.
- OpenAPI DTOs now emit reusable `$ref` components: `WithBody[T]` and
  `WithResponse[T]` share nested struct definitions, recursive DTOs
  terminate on the reference instead of overflowing, and `SchemaFor[T]`
  still produces a self-contained inline schema. `openapi.SchemaRefFor[T]`
  exposes the same root + definitions pair for hand-built specs.
- `App.RegisterSecurityScheme` scopes security schemes to one app, so two
  apps in the same process no longer overwrite each other. The
  package-level `openapi.RegisterSecurityScheme` remains a fallback.
- Interface-first DI: `grove.ProvideAs[I]`, `ProvideValueAs[I]`,
  `Provide0As[I]`, and `ProvideRequestAs[I]` bind a concrete
  implementation to an interface key, and `grovtest.OverrideAs[I]`
  replaces it in tests. `grove.Inject[I]` / `di.ResolveAs[I]` resolve the
  binding without reflection-based constructor scanning.
- `Provider.DependsOn` plus `grove.Dep[T]()` declare dependency edges.
  `App.Validate` now reports unknown, invisible (isolated modules),
  request-scoped-from-singleton, and cyclic dependencies, and
  `App.WarmProviders` builds in dependency-first order.
- `di.Container.Begin` / `Commit` provide an all-or-nothing child
  container. `ModuleDef` registration is transactional: providers, staged
  controllers, owner/scope metadata, and lifecycle hooks roll back when a
  provider, `BuildControllers`, `Build`, or controller mount fails.
- `ModuleDef` is now a reusable immutable blueprint. Dynamic
  `ModuleContext.Provide` calls and lifecycle hooks attach to per-App
  runtime state, so one definition can be registered in several Apps
  without leaking providers or hooks between them.
- `router.Context` now exposes `SetRequest` directly; guards and
  request-scope middleware no longer need capability type assertions.
- `router.Wrap` returns a capability-preserving writer. Logging,
  compression, response mapping, timeout, and metrics wrappers now keep
  `Flush`, `Hijack`, `Push`, `ReadFrom`, and `Unwrap` working through the
  chain.
- Failed `OnStart` hooks now run the `OnStop` chain; failed module
  startup runs `OnModuleDestroy` + `OnApplicationShutdown` instead of
  leaving partially acquired resources open.
- `di.Container.Warm` / `grove.App.WarmProviders` eagerly build lazy
  singletons and aggregate every failure, so a broken dependency graph
  fails during boot instead of on the first request. Enable automatic
  boot-time warmup with `App.WarmProvidersOnStart()` or
  `grove.WithProviderWarmup()`.
- Unhandled 5xx handler errors are now logged with method, path, matched
  route pattern, status, request id, and the real cause, while clients
  keep receiving the sanitized JSON envelope.
- `grove new` now scaffolds `MustNew`, `ValidateOnStart`,
  `WarmProvidersOnStart`, and export scoping so generated projects start
  from fail-fast defaults instead of development fallbacks.
- `grove check` runs the maintainability gate in one pass: `gofmt -l`,
  `go vet`, `go test` (skippable with `--skip-tests`), and the same
  module/wiring/architecture audit as `grove doctor` via the shared
  `AuditProject` helper.
- `grove new` also scaffolds a `grove.arch.yaml` contract and a README
  documenting the layout and `grove check`, so new projects start with
  reviewable module boundaries.
- Generated modules and the scaffolded hello module now use `grove.Build`
  instead of a hand-rolled `grove.Controllers` closure, keeping controller
  wiring to one expression and modeling the idiomatic form.
- `grove routes` command: source-level (AST) HTTP route table with
  `--format table|json`, `--method`, and `--prefix` filters. Reports
  non-literal prefixes/paths as notices instead of guessing.
- Controller-level `ControllerDef.Version` is inherited by routes in
  `grove routes` output; endpoint-level `WithVersion` overrides it.
- `grove dev` watches configuration files (`.env*`, YAML/JSON/TOML/INI)
  and `go.work`/`go.work.sum`, skips test files and build output
  directories, and accepts `-- app args...`.
- `grove start` accepts `-- app args...` (for example
  `grove start --prod -- --port 8080`).
- CI matrix across Ubuntu, Windows, and macOS, a hard gofmt gate,
  coverage artifact, and advisory staticcheck/govulncheck jobs.
- Fuzz tests for JWT verification, `.env` parsing, validation tags,
  router pattern matching, and route path joining.
- Benchmarks for the router, DI container, OpenAPI builder, metrics
  registry, validation engine, and logging middleware.
- `grove.Build`/`Build2-4` and `grove.BuildWith`/`BuildWith2-4` turn the
  usual `ModuleDef.Build` closure into one field, removing `nil, err`
  plumbing while keeping module-scoped DI and giving route tables access
  to the `ModuleContext` when they need it.
- CLI help is grouped by workflow (Create, Develop, Inspect), shows
  aliases and per-command examples, suggests close command names on
  typos, and gives command-specific guidance for missing arguments or
  extra positional args. Usage errors consistently exit `2`; machine
  output from `routes --format json` and `graph --format ...` stays
  pipeable because warnings are kept off stdout.
- `.gitattributes` normalizes Go (and other text) files to LF for
  reproducible formatting checks across platforms.

### Changed

- `ModuleDef.Providers` and `ModuleDef.Hooks` are no longer mutated by
  `Register`, `ModuleContext.Provide`, or `OnModuleInit` and friends;
  per-App state lives in an internal runtime.
- `App.Register` no longer leaves half-registered modules behind on
  failure: newly added provider owners, scopes, lifecycle entries, routes,
  docs, and container bindings are removed.
- Middleware writer wrappers preserve connection capabilities instead of
  silently dropping `http.Flusher`/`http.Hijacker`/`http.Pusher` support.
- `openapi.Mount` caches the encoded document and rebuilds only when
  `App.Docs` or registered security schemes change, instead of rebuilding
  and marshalling the spec on every request (~14x faster mounted spec in
  the benchmark, 200 → 15 allocs/op).
- `router.ServeHTTP` caches the composed global middleware chain behind
  an atomic pointer, skips outer `Context` construction when no global
  middleware is registered, recycles Chi route contexts, and installs its
  per-request `Context` as the request context. Static routes drop from
  16 to 13 allocs/op, parameterized routes from 22 to 15, and 404s from
  16 to 12. Local A/B medians: static ~2.08µs → ~1.82µs, param
  ~2.95µs → ~2.29µs, five global middlewares ~2.54µs → ~1.74µs.
- `Context.Query`/`QueryOr` parse the query string once and reuse it;
  `QueryOr` no longer parses twice per call.
- `RequestID` skips request-context allocation when a valid inbound
  `X-Request-ID` is present. `Logging` combines its context override and
  status recorder into one allocation and preallocates its log fields
  (RequestID+Logging benchmark: 26 → 24 allocs/op).
- `di.keyFor` memoizes derived keys per `reflect.Type`, so `ResolveAs` no
  longer runs reflection and allocates a key string on every call
  (~4x faster singleton resolves, 0 allocs/op).
- `validate` caches parsed field metadata (JSON names and `validate`
  rules) per struct type and no longer allocates a cycle-tracking map it
  never used. Validation of a flat DTO drops from ~2.2µs / 9 allocs to
  ~0.47µs / 0 allocs per call (~4.7x faster).

### Fixed

- The rate limiter now sweeps idle buckets before failing open at
  `MaxClients` (throttled to once a minute), so expired clients stop
  holding slots forever and new clients are not locked out.
- Configuration keys are normalized to upper case across `.env`,
  process environment, overrides, aliases, `WithRequired`, and strict
  mode. Lowercase `.env` names such as `port=3000` now load correctly.
- OpenAPI operations with explicit responses no longer gain a phantom
  `default` entry; the fallback applies only when no responses are
  declared.
- `auth` no longer imports `core`: guards return plain `router.Middleware`
  and 401/403 errors come from `httperr`, breaking the package cycle.
- `grove new --force` refuses project names that resolve outside the
  parent directory (`..`, `a/../b`) or to a filesystem root (`/`,
  `C:\`), so a forced scaffold can no longer delete an unrelated tree.
- The CI gofmt step now fails when files are unformatted (`gofmt -l`
  alone exits successfully).
- `.env` parsing is split into a reader-based helper so it can be
  exercised directly by fuzz tests.

## [0.2.0]

See the v0.2.0 section in the README roadmap for the full feature list.
