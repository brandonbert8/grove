package grove

// moduleRuntime is one App's mutable state for a ModuleDef. ModuleDef is
// a reusable, immutable blueprint: dynamic Provide calls and lifecycle
// hooks attach here, so registering the same definition in two Apps never
// leaks state between them.
type moduleRuntime struct {
	def      *ModuleDef
	name     string
	isolated bool
	scope    *ModuleContext

	providers   []Provider
	controllers []ControllerDef
	hooks       ModuleHooks
}

func newModuleRuntime(def *ModuleDef, isolated bool) *moduleRuntime {
	return &moduleRuntime{
		def:       def,
		name:      def.displayName(),
		isolated:  isolated,
		providers: append([]Provider(nil), def.Providers...),
		hooks:     cloneModuleHooks(def.Hooks),
	}
}

// runtimeFor returns the per-App runtime for def, or nil when def was
// never registered in this App.
func (a *App) runtimeFor(def *ModuleDef) *moduleRuntime {
	if a == nil || def == nil {
		return nil
	}
	return a.runtimeByDef[def]
}

// providersFor returns the providers attached to def in this App. It
// falls back to the definition only for unregistered/manual contexts.
func (a *App) providersFor(def *ModuleDef) []Provider {
	if rt := a.runtimeFor(def); rt != nil {
		return rt.providers
	}
	if def == nil {
		return nil
	}
	return def.Providers
}
