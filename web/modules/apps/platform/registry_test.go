package platform

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

type fakeProvider struct{ kind ProviderKind }

func (p fakeProvider) Kind() ProviderKind { return p.kind }
func (p fakeProvider) Resolve(context.Context, ResolveRequest) (ResolvedApplication, error) {
	return ResolvedApplication{}, nil
}
func (p fakeProvider) Verify(context.Context, ResolvedApplication) error { return nil }

type fakeRuntime struct{ kind RuntimeKind }

func (r fakeRuntime) Kind() RuntimeKind { return r.kind }
func (r fakeRuntime) Prepare(context.Context, AuthorizedApplication) (PreparedRuntime, error) {
	return PreparedRuntime{}, nil
}
func (r fakeRuntime) Start(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{}, nil
}
func (r fakeRuntime) Stop(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{}, nil
}
func (r fakeRuntime) Restart(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{}, nil
}
func (r fakeRuntime) Upgrade(context.Context, PreparedRuntime, AuthorizedApplication) (UpgradeResult, error) {
	return UpgradeResult{}, nil
}
func (r fakeRuntime) Remove(context.Context, PreparedRuntime, RemoveOptions) (OperationResult, error) {
	return OperationResult{}, nil
}
func (r fakeRuntime) Health(context.Context, PreparedRuntime) (HealthResult, error) {
	return HealthResult{}, nil
}

func TestRegistryAllowsExplicitManyToManyCombinations(t *testing.T) {
	r := NewRegistry()
	managed := fakeProvider{kind: ProviderManagedPackage}
	market := fakeProvider{kind: ProviderMarket}
	native := fakeRuntime{kind: RuntimeNativeSystemd}
	wrapper := fakeRuntime{kind: RuntimeWrapperSystemd}

	for _, p := range []Provider{managed, market} {
		if err := r.RegisterProvider(p); err != nil {
			t.Fatalf("RegisterProvider(%s): %v", p.Kind(), err)
		}
	}
	for _, runtime := range []Runtime{native, wrapper} {
		if err := r.RegisterRuntime(runtime); err != nil {
			t.Fatalf("RegisterRuntime(%s): %v", runtime.Kind(), err)
		}
	}
	for _, pair := range [][2]string{
		{string(ProviderManagedPackage), string(RuntimeNativeSystemd)},
		{string(ProviderMarket), string(RuntimeNativeSystemd)},
		{string(ProviderMarket), string(RuntimeWrapperSystemd)},
	} {
		if err := r.Allow(ProviderKind(pair[0]), RuntimeKind(pair[1])); err != nil {
			t.Fatalf("Allow(%s, %s): %v", pair[0], pair[1], err)
		}
	}

	if _, _, err := r.Resolve(ProviderMarket, RuntimeWrapperSystemd); err != nil {
		t.Fatalf("explicitly allowed combination rejected: %v", err)
	}
	if _, _, err := r.Resolve(ProviderManagedPackage, RuntimeWrapperSystemd); !errors.Is(err, ErrCombinationDenied) {
		t.Fatalf("unlisted combination error = %v, want ErrCombinationDenied", err)
	}
}

func TestRegistryRejectsDuplicateAndUnknownRegistrations(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterProvider(fakeProvider{kind: ProviderManagedPackage}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterProvider(fakeProvider{kind: ProviderManagedPackage}); !errors.Is(err, ErrDuplicateProvider) {
		t.Fatalf("duplicate provider error = %v, want ErrDuplicateProvider", err)
	}
	if err := r.RegisterRuntime(fakeRuntime{kind: RuntimeNativeSystemd}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterRuntime(fakeRuntime{kind: RuntimeNativeSystemd}); !errors.Is(err, ErrDuplicateRuntime) {
		t.Fatalf("duplicate runtime error = %v, want ErrDuplicateRuntime", err)
	}
	if err := r.RegisterProvider(fakeProvider{kind: ProviderKind("mystery")}); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown provider registration error = %v, want ErrUnknownProvider", err)
	}
	if err := r.RegisterRuntime(fakeRuntime{kind: RuntimeKind("mystery")}); !errors.Is(err, ErrUnknownRuntime) {
		t.Fatalf("unknown runtime registration error = %v, want ErrUnknownRuntime", err)
	}
}

func TestRegistryRejectsUnknownAndUnregisteredCombinationMembers(t *testing.T) {
	r := NewRegistry()
	if err := r.RegisterProvider(fakeProvider{kind: ProviderManagedPackage}); err != nil {
		t.Fatal(err)
	}
	if err := r.Allow(ProviderManagedPackage, RuntimeNativeSystemd); !errors.Is(err, ErrUnknownRuntime) {
		t.Fatalf("allow with unregistered runtime error = %v, want ErrUnknownRuntime", err)
	}
	if _, _, err := r.Resolve(ProviderKind("mystery"), RuntimeNativeSystemd); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("resolve unknown provider error = %v, want ErrUnknownProvider", err)
	}
}

func TestRuntimeInterfaceAcceptsOnlyDomainInputs(t *testing.T) {
	runtimeType := reflect.TypeOf((*Runtime)(nil)).Elem()
	prepare, ok := runtimeType.MethodByName("Prepare")
	if !ok {
		t.Fatal("Runtime.Prepare missing")
	}
	if got := prepare.Type.In(1); got != reflect.TypeOf(AuthorizedApplication{}) {
		t.Fatalf("Runtime.Prepare input = %v, want AuthorizedApplication", got)
	}

	for i := 0; i < runtimeType.NumMethod(); i++ {
		method := runtimeType.Method(i)
		for j := 0; j < method.Type.NumIn(); j++ {
			in := method.Type.In(j)
			if in.PkgPath() == "net/http" {
				t.Fatalf("Runtime.%s accepts HTTP type %v", method.Name, in)
			}
			if in.Kind() == reflect.Slice && in.Elem().Kind() == reflect.Uint8 {
				t.Fatalf("Runtime.%s accepts raw []byte tarball-like input", method.Name)
			}
		}
	}
}
