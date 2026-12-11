package platform

type combination struct {
	provider ProviderKind
	runtime  RuntimeKind
}

// Registry keeps Provider and Runtime registrations independent and requires
// every usable provider/runtime pairing to be explicitly allowlisted.
type Registry struct {
	providers map[ProviderKind]Provider
	runtimes  map[RuntimeKind]Runtime
	allowed   map[combination]struct{}
}

func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[ProviderKind]Provider),
		runtimes:  make(map[RuntimeKind]Runtime),
		allowed:   make(map[combination]struct{}),
	}
}

func (r *Registry) RegisterProvider(provider Provider) error {
	if provider == nil {
		return NewError(ErrorCodeUnknownProvider, nil)
	}
	kind := provider.Kind()
	if _, err := ParseProviderKind(string(kind)); err != nil {
		return err
	}
	if _, exists := r.providers[kind]; exists {
		return NewError(ErrorCodeDuplicateProvider, nil)
	}
	r.providers[kind] = provider
	return nil
}

func (r *Registry) RegisterRuntime(runtime Runtime) error {
	if runtime == nil {
		return NewError(ErrorCodeUnknownRuntime, nil)
	}
	kind := runtime.Kind()
	if _, err := ParseRuntimeKind(string(kind)); err != nil {
		return err
	}
	if _, exists := r.runtimes[kind]; exists {
		return NewError(ErrorCodeDuplicateRuntime, nil)
	}
	r.runtimes[kind] = runtime
	return nil
}

func (r *Registry) Allow(providerKind ProviderKind, runtimeKind RuntimeKind) error {
	if _, err := ParseProviderKind(string(providerKind)); err != nil {
		return err
	}
	if _, ok := r.providers[providerKind]; !ok {
		return NewError(ErrorCodeUnknownProvider, nil)
	}
	if _, err := ParseRuntimeKind(string(runtimeKind)); err != nil {
		return err
	}
	if _, ok := r.runtimes[runtimeKind]; !ok {
		return NewError(ErrorCodeUnknownRuntime, nil)
	}
	r.allowed[combination{provider: providerKind, runtime: runtimeKind}] = struct{}{}
	return nil
}

func (r *Registry) Resolve(providerKind ProviderKind, runtimeKind RuntimeKind) (Provider, Runtime, error) {
	if _, err := ParseProviderKind(string(providerKind)); err != nil {
		return nil, nil, err
	}
	provider, ok := r.providers[providerKind]
	if !ok {
		return nil, nil, NewError(ErrorCodeUnknownProvider, nil)
	}
	if _, err := ParseRuntimeKind(string(runtimeKind)); err != nil {
		return nil, nil, err
	}
	runtime, ok := r.runtimes[runtimeKind]
	if !ok {
		return nil, nil, NewError(ErrorCodeUnknownRuntime, nil)
	}
	if _, ok := r.allowed[combination{provider: providerKind, runtime: runtimeKind}]; !ok {
		return nil, nil, NewError(ErrorCodeCombinationDenied, nil)
	}
	return provider, runtime, nil
}
