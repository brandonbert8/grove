package di

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"sync"
)

// Lifetime describes how a registration is resolved.
type Lifetime int

const (
	// Singleton resolves to the same shared instance on every call.
	Singleton Lifetime = iota
	// Transient invokes the factory on every resolution.
	Transient
	// RequestScoped caches one instance per request Scope (NestJS
	// Scope.REQUEST equivalent). Factories receive the request
	// context; values must not retain *http.Request or writers.
	// v1 is runtime-only: resolved via Scope, never via Container.Resolve.
	RequestScoped
)

// String implements fmt.Stringer.
func (l Lifetime) String() string {
	switch l {
	case Singleton:
		return "singleton"
	case Transient:
		return "transient"
	case RequestScoped:
		return "request-scoped"
	default:
		return fmt.Sprintf("Lifetime(%d)", int(l))
	}
}

// entry holds one registration.
type entry struct {
	lifetime Lifetime
	instance any
	factory  func(c *Container) (any, error)
	scoped   func(c *Container, ctx context.Context) (any, error)
}

// containerState is the mutex-protected core shared by every copy of a
// Container. Copies are made per resolution call so each call carries its
// own chain without poisoning sibling goroutines.
type containerState struct {
	mu       sync.Mutex
	entries  map[string]*entry
	inflight map[string]*buildCall
}

// buildCall coalesces concurrent first-resolves of one lazy singleton.
type buildCall struct {
	done chan struct{}
	val  any
	err  error
}

// Container is a minimal dependency injection container.
//
// It supports singleton and transient lifetimes with explicit constructor
// injection. Every Resolve hands factories a shallow copy of the
// Container that shares containerState but carries its own resolution
// chain: cycles are detected per call chain instead of per container,
// so concurrent first-resolves of the same key never falsely report a
// cycle and instead coalesce through singleflight.
//
// The zero value is not usable; construct with New.
type Container struct {
	state *containerState
	chain []string
}

// child returns a shallow copy of c whose resolution chain is extended
// with name. Factories receive this copy so a factory that re-resolves
// itself is detected as a cycle while concurrent goroutines are not.
func (c *Container) child(name string) *Container {
	child := *c
	child.chain = append(c.chain, name)
	return &child
}

// New returns an empty Container.
func New() *Container {
	return &Container{
		state: &containerState{
			entries:  make(map[string]*entry),
			inflight: make(map[string]*buildCall),
		},
	}
}

// RegisterSingleton stores a shared instance under name.
// It returns an error if name is empty, instance is nil, or name is
// already registered. Use Replace in tests to override.
func (c *Container) RegisterSingleton(name string, instance any) error {
	if name == "" {
		return fmt.Errorf("di: singleton name must not be empty")
	}
	if instance == nil {
		return fmt.Errorf("di: singleton %q instance must not be nil", name)
	}
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if _, exists := c.state.entries[name]; exists {
		return fmt.Errorf("di: %q is already registered", name)
	}
	c.state.entries[name] = &entry{lifetime: Singleton, instance: instance}
	return nil
}

// Replace upserts a shared singleton instance, intended for tests
// (TestingModule.overrideProvider equivalent). Production wiring should
// prefer Register*; Replace never fails.
func (c *Container) Replace(name string, instance any) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.entries[name] = &entry{lifetime: Singleton, instance: instance}
}

// ReplaceAs upserts instance under the default key for T.
func ReplaceAs[T any](c *Container, instance T) {
	c.Replace(keyFor[T](), instance)
}

// Begin starts a transactional child container. The child snapshots the
// parent's current registrations (entries are copied, so building a
// singleton in the child does not warm the parent) and accepts new
// registrations plus replacements. Nothing reaches the parent until
// Commit; dropping the child discards every change. Use it to make
// module registration all-or-nothing.
func (c *Container) Begin() *Container {
	c.state.mu.Lock()
	entries := make(map[string]*entry, len(c.state.entries))
	for name, e := range c.state.entries {
		cp := *e
		entries[name] = &cp
	}
	c.state.mu.Unlock()
	return &Container{state: &containerState{
		entries:  entries,
		inflight: make(map[string]*buildCall),
	}}
}

// Commit merges txn into c, replacing entries with the same key. It is
// the success half of Begin; calling it with nil or with c itself is a
// no-op. Registration is startup-only, so Commit does not coordinate
// with concurrent ServeHTTP.
func (c *Container) Commit(txn *Container) {
	if txn == nil || txn == c {
		return
	}
	txn.state.mu.Lock()
	entries := make(map[string]*entry, len(txn.state.entries))
	for name, e := range txn.state.entries {
		cp := *e
		entries[name] = &cp
	}
	txn.state.mu.Unlock()

	c.state.mu.Lock()
	for name, e := range entries {
		c.state.entries[name] = e
	}
	c.state.mu.Unlock()
}

// RegisterTransient stores a factory invoked on every Resolve of name.
// The factory receives the container so constructors can resolve their
// own dependencies explicitly (constructor injection).
func (c *Container) RegisterTransient(name string, factory func(c *Container) (any, error)) error {
	if name == "" {
		return fmt.Errorf("di: transient name must not be empty")
	}
	if factory == nil {
		return fmt.Errorf("di: transient %q factory must not be nil", name)
	}
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if _, exists := c.state.entries[name]; exists {
		return fmt.Errorf("di: %q is already registered", name)
	}
	c.state.entries[name] = &entry{lifetime: Transient, factory: factory}
	return nil
}

// MustRegisterSingleton is like RegisterSingleton but panics on error.
// It is convenient for wiring done at startup.
func (c *Container) MustRegisterSingleton(name string, instance any) {
	if err := c.RegisterSingleton(name, instance); err != nil {
		panic(err)
	}
}

// RegisterSingletonFactory stores a factory that runs once: the first
// Resolve builds the value and caches it for later resolves. It combines
// lazy construction with shared-instance semantics.
func (c *Container) RegisterSingletonFactory(name string, factory func(c *Container) (any, error)) error {
	if name == "" {
		return fmt.Errorf("di: singleton name must not be empty")
	}
	if factory == nil {
		return fmt.Errorf("di: singleton %q factory must not be nil", name)
	}
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if _, exists := c.state.entries[name]; exists {
		return fmt.Errorf("di: %q is already registered", name)
	}
	c.state.entries[name] = &entry{lifetime: Singleton, factory: factory}
	return nil
}

// MustRegisterSingletonFactory is like RegisterSingletonFactory but panics on error.
func (c *Container) MustRegisterSingletonFactory(name string, factory func(c *Container) (any, error)) {
	if err := c.RegisterSingletonFactory(name, factory); err != nil {
		panic(err)
	}
}

// MustRegisterTransient is like RegisterTransient but panics on error.
func (c *Container) MustRegisterTransient(name string, factory func(c *Container) (any, error)) {
	if err := c.RegisterTransient(name, factory); err != nil {
		panic(err)
	}
}

// RegisterScoped stores a per-request factory (NestJS Scope.REQUEST).
// The factory runs at most once per Scope and may resolve singletons
// and transients from c plus other scoped values from the same scope
// via Scope.Resolve. Do not retain ctx, requests, or writers.
func (c *Container) RegisterScoped(name string, factory func(c *Container, ctx context.Context) (any, error)) error {
	if name == "" {
		return fmt.Errorf("di: scoped name must not be empty")
	}
	if factory == nil {
		return fmt.Errorf("di: scoped %q factory must not be nil", name)
	}
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if _, exists := c.state.entries[name]; exists {
		return fmt.Errorf("di: %q is already registered", name)
	}
	c.state.entries[name] = &entry{lifetime: RequestScoped, scoped: factory}
	return nil
}

// MustRegisterScoped is like RegisterScoped but panics on error.
func (c *Container) MustRegisterScoped(name string, factory func(c *Container, ctx context.Context) (any, error)) {
	if err := c.RegisterScoped(name, factory); err != nil {
		panic(err)
	}
}

// Has reports whether name is registered.
func (c *Container) Has(name string) bool {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	_, ok := c.state.entries[name]
	return ok
}

// Lifetime returns the registered lifetime for name.
func (c *Container) Lifetime(name string) (Lifetime, bool) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	e, ok := c.state.entries[name]
	if !ok {
		return 0, false
	}
	return e.lifetime, true
}

// Resolve returns the dependency registered under name.
//
// Singletons return the shared instance. Transients invoke the factory
// on each call. A circular resolution chain returns an error instead of
// recursing forever. Concurrent first-resolves of one lazy singleton
// coalesce: the factory runs once and all callers share the result.
//
// A panic inside a factory is recovered and returned as an error; it
// never wedges the container for the key.
func (c *Container) Resolve(name string) (any, error) {
	return c.resolve(name)
}

// resolve runs a resolution chain rooted at name. c.chain holds the keys
// resolved so far in this chain; each nested resolve receives a child
// copy with an extended chain.
func (c *Container) resolve(name string) (any, error) {
	// Cycle detection against this call's own chain. Because the chain is
	// per call (not per container), two goroutines resolving the same key
	// concurrently never falsely report a cycle.
	for _, k := range c.chain {
		if k == name {
			return nil, fmt.Errorf("di: circular dependency detected for %q", name)
		}
	}

	state := c.state
	state.mu.Lock()
	e, ok := state.entries[name]
	if !ok {
		state.mu.Unlock()
		return nil, fmt.Errorf("di: no registration for %q (did you add grove.Provide/Provide0 for it to ModuleDef.Providers, or import the module that provides it?)", name)
	}
	if e.lifetime == Singleton && e.factory == nil {
		inst := e.instance
		state.mu.Unlock()
		return inst, nil
	}
	if e.lifetime == Transient {
		factory := e.factory
		state.mu.Unlock()
		if factory == nil {
			return nil, fmt.Errorf("di: registration %q has no factory or instance", name)
		}
		inst, err := factory(c.child(name))
		if err != nil {
			return nil, fmt.Errorf("di: factory for %q failed: %w", name, err)
		}
		if inst == nil {
			return nil, fmt.Errorf("di: factory for %q returned nil", name)
		}
		return inst, nil
	}
	if e.lifetime == RequestScoped {
		state.mu.Unlock()
		return nil, fmt.Errorf("di: %q is request-scoped: resolve it from di.Scope (grove.RequestScope middleware + grove.InjectRequest), not from the root container", name)
	}
	// Singleton with factory: singleflight with panic-safe cleanup.
	if call, building := state.inflight[name]; building {
		state.mu.Unlock()
		<-call.done
		if call.err != nil {
			return nil, call.err
		}
		return call.val, nil
	}
	call := &buildCall{done: make(chan struct{})}
	state.inflight[name] = call
	factory := e.factory
	state.mu.Unlock()

	inst, err := func() (v any, err error) {
		defer func() {
			if r := recover(); r != nil {
				v = nil
				err = fmt.Errorf("di: factory for %q panicked: %v", name, r)
			}
		}()
		if factory == nil {
			return nil, fmt.Errorf("di: registration %q has no factory or instance", name)
		}
		v, ferr := factory(c.child(name))
		if ferr != nil {
			return nil, fmt.Errorf("di: factory for %q failed: %w", name, ferr)
		}
		if v == nil {
			return nil, fmt.Errorf("di: factory for %q returned nil", name)
		}
		return v, nil
	}()

	state.mu.Lock()
	if err == nil {
		e.instance = inst
		e.factory = nil // cache: later resolves skip the factory
	}
	call.val, call.err = inst, err
	delete(state.inflight, name)
	close(call.done)
	state.mu.Unlock()
	return inst, err
}

// MustResolve is like Resolve but panics on error.
func (c *Container) MustResolve(name string) any {
	v, err := c.Resolve(name)
	if err != nil {
		panic(err)
	}
	return v
}

// Warm eagerly builds every lazily registered singleton once, in stable
// key order, and returns all failures joined. Already-built singletons
// are skipped; transient and request-scoped registrations are ignored
// because they are not shared process-wide state.
//
// Call it before serving traffic so a broken dependency graph surfaces
// during boot instead of on the first request that happens to resolve
// the provider (and instead of under concurrent first-request load).
func (c *Container) Warm() error { return c.WarmOrdered(nil) }

// WarmOrdered is Warm with a preferred order: names in order are built
// first (dependency-first ordering from declared provider metadata), then
// every remaining lazy singleton in stable key order. Already-built
// singletons are skipped; transient and request-scoped registrations are
// ignored. Unknown names are ignored.
func (c *Container) WarmOrdered(order []string) error {
	c.state.mu.Lock()
	names := make([]string, 0, len(c.state.entries))
	for name, e := range c.state.entries {
		if e.lifetime == Singleton && e.factory != nil {
			names = append(names, name)
		}
	}
	c.state.mu.Unlock()
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	available := make(map[string]bool, len(names))
	for _, name := range names {
		available[name] = true
	}
	seen := make(map[string]bool, len(names))
	ordered := make([]string, 0, len(names))
	for _, name := range order {
		if available[name] && !seen[name] {
			seen[name] = true
			ordered = append(ordered, name)
		}
	}
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			ordered = append(ordered, name)
		}
	}
	errs := make([]error, 0, len(ordered))
	for _, name := range ordered {
		if _, err := c.Resolve(name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// scopeKey carries a *Scope in a context.Context.
type scopeKey struct{}

// Scope is a per-request child of a Container (NestJS REQUEST scope).
// Singletons and transients delegate to the parent; request-scoped
// values are built once per Scope and cached. One Scope per request;
// never share across requests. Close releases io.Closers built in it.
//
// Cycle detection is delegated to the per-call resolution chain carried
// by Container child copies, so Scope does not keep its own resolving
// map (that previously produced false cycle errors under concurrency).
// inflight coalesces concurrent first-resolves of one scoped factory so
// the constructor runs at most once per Scope even under concurrency.
type Scope struct {
	parent   *Container
	ctx      context.Context
	mu       sync.Mutex
	cache    map[string]any
	inflight map[string]*buildCall
	closers  []io.Closer
}

// ScopeOf derives a per-request Scope bound to ctx.
func (c *Container) Scope(ctx context.Context) *Scope {
	if ctx == nil {
		ctx = context.Background()
	}
	return &Scope{parent: c, ctx: ctx, cache: make(map[string]any), inflight: make(map[string]*buildCall)}
}

// Context returns the request context the Scope was created with.
func (s *Scope) Context() context.Context {
	if s.ctx == nil {
		return context.Background()
	}
	return s.ctx
}

// WithScope stores s in ctx for later ScopeFrom lookup.
func WithScope(ctx context.Context, s *Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, s)
}

// ScopeFrom returns the Scope stored in ctx, if any.
func ScopeFrom(ctx context.Context) (*Scope, bool) {
	if ctx == nil {
		return nil, false
	}
	s, ok := ctx.Value(scopeKey{}).(*Scope)
	if s == nil || !ok {
		return nil, false
	}
	return s, true
}

// Resolve returns the dependency for name within this request.
// Singleton → parent shared instance. Transient → fresh build.
// RequestScoped → built once per Scope and cached. Circular scoped
// chains return an error.
func (s *Scope) Resolve(name string) (any, error) {
	s.mu.Lock()
	if v, ok := s.cache[name]; ok {
		s.mu.Unlock()
		return v, nil
	}
	s.mu.Unlock()

	s.parent.state.mu.Lock()
	e, ok := s.parent.state.entries[name]
	s.parent.state.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("di: no registration for %q (did you add grove.Provide/ProvideRequest for it?)", name)
	}
	switch e.lifetime {
	case Singleton, Transient:
		return s.parent.Resolve(name)
	case RequestScoped:
		if e.scoped == nil {
			return nil, fmt.Errorf("di: scoped registration %q has no factory", name)
		}
		// Singleflight: coalesce concurrent first-resolves of the same
		// scoped key so the factory runs at most once per Scope.
		s.mu.Lock()
		if call, building := s.inflight[name]; building {
			s.mu.Unlock()
			<-call.done
			if call.err != nil {
				return nil, call.err
			}
			return call.val, nil
		}
		call := &buildCall{done: make(chan struct{})}
		s.inflight[name] = call
		s.mu.Unlock()

		// Child of the parent carries the chain so a scoped factory that
		// re-resolves itself (directly or through the parent) is detected
		// as a cycle instead of recursing forever.
		child := *s.parent
		child.chain = append(s.parent.chain, name)
		v, err := e.scoped(&child, s.Context())
		if err != nil {
			s.mu.Lock()
			delete(s.inflight, name)
			close(call.done)
			s.mu.Unlock()
			return nil, fmt.Errorf("di: scoped factory for %q failed: %w", name, err)
		}
		if v == nil {
			s.mu.Lock()
			delete(s.inflight, name)
			close(call.done)
			s.mu.Unlock()
			return nil, fmt.Errorf("di: scoped factory for %q returned nil", name)
		}

		s.mu.Lock()
		delete(s.inflight, name)
		s.cache[name] = v
		if cl, ok := v.(io.Closer); ok {
			s.closers = append(s.closers, cl)
		}
		call.val = v
		close(call.done)
		s.mu.Unlock()
		return v, nil
	default:
		return nil, fmt.Errorf("di: unknown lifetime for %q", name)
	}
}

// MustResolve is like Resolve but panics on error.
func (s *Scope) MustResolve(name string) any {
	v, err := s.Resolve(name)
	if err != nil {
		panic(err)
	}
	return v
}

// Close releases scoped io.Closers in reverse order (best-effort,
// first error returned). Call at the end of the request.
func (s *Scope) Close() error {
	s.mu.Lock()
	closers := append([]io.Closer(nil), s.closers...)
	s.closers = nil
	s.mu.Unlock()
	var first error
	for i := len(closers) - 1; i >= 0; i-- {
		if err := closers[i].Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// ResolveScoped resolves the default key for T within s.
func ResolveScoped[T any](s *Scope) (T, error) {
	var zero T
	v, err := s.Resolve(keyFor[T]())
	if err != nil {
		return zero, err
	}
	typed, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("di: registration for %q is %T, not %s", keyFor[T](), v, keyFor[T]())
	}
	return typed, nil
}

// keyCache memoizes derived keys by reflect.Type. Key derivation is pure
// per type, so the reflection walk and string building only run once.
var keyCache sync.Map // reflect.Type -> string

// keyFor derives the default registration key for type T.
// Pointer, slice, and other wrappers are unwound to the named element
// type so *Service and Service share one stable, human-readable key.
// This is the only reflection in the package, used solely for key
// derivation so future code generation can substitute static keys.
func keyFor[T any]() string {
	t := reflect.TypeOf((*T)(nil)).Elem()
	if key, ok := keyCache.Load(t); ok {
		return key.(string)
	}
	key := deriveKey(t)
	actual, _ := keyCache.LoadOrStore(t, key)
	return actual.(string)
}

func deriveKey(t reflect.Type) string {
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map, reflect.Chan:
			t = t.Elem()
		default:
			goto done
		}
	}
done:
	if t.Name() == "" {
		// Anonymous/unnamed (e.g. func, interface literal): fall back.
		return t.PkgPath() + "." + t.String()
	}
	if t.PkgPath() == "" {
		return t.String()
	}
	return t.PkgPath() + "." + t.Name()
}

// KeyFor returns the default registration key for type T.
// Exported so modules, controllers, and future generated code can share
// stable keys without stringly-typed duplication.
func KeyFor[T any]() string { return keyFor[T]() }

// RegisterSingletonAs registers instance under the default key for T.
func RegisterSingletonAs[T any](c *Container, instance T) error {
	return c.RegisterSingleton(keyFor[T](), instance)
}

// RegisterTransientAs registers factory under the default key for T.
func RegisterTransientAs[T any](c *Container, factory func(c *Container) (T, error)) error {
	wrapped := func(c *Container) (any, error) {
		v, err := factory(c)
		if err != nil {
			return nil, err
		}
		return v, nil
	}
	return c.RegisterTransient(keyFor[T](), wrapped)
}

// RegisterScopedAs registers a request-scoped factory under the key for T.
func RegisterScopedAs[T any](c *Container, factory func(c *Container, ctx context.Context) (T, error)) error {
	wrapped := func(c *Container, ctx context.Context) (any, error) {
		v, err := factory(c, ctx)
		if err != nil {
			return nil, err
		}
		return v, nil
	}
	return c.RegisterScoped(keyFor[T](), wrapped)
}

// ResolveAs resolves the default key for T and type-asserts the result.
func ResolveAs[T any](c *Container) (T, error) {
	var zero T
	v, err := c.Resolve(keyFor[T]())
	if err != nil {
		return zero, err
	}
	typed, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("di: registration for %q is %T, not %s", keyFor[T](), v, keyFor[T]())
	}
	return typed, nil
}
