package apps

import (
	"context"
	"errors"
	"testing"

	"nas-panel/modules/apps/platform"
)

func fakeManifest() *Manifest {
	return &Manifest{
		ID: "demo", Name: "Demo", Version: "1.2.3", Spec: "0.1",
		Port: 9000, Entry: "app/main", Healthz: "/healthz",
		Permissions: Permissions{
			Storage: []string{"/data/nas1/Demo"},
			DB:      "pgsql",
			Cache:   true,
			MQTT:    MQTTPermission{Sub: []string{"in/t"}, Pub: []string{"out/t"}},
		},
	}
}

func newTestProvider(t *testing.T, m *Manifest) *ManagedPackageProvider {
	t.Helper()
	p := NewManagedPackageProvider(func(reference string) ([]byte, []byte, error) {
		if reference != "staged-1" {
			return nil, nil, errors.New("not staged")
		}
		return []byte("tarball-bytes"), []byte("sig"), nil
	})
	p.verify = func(tarball, sig []byte) error { return nil }
	p.unpack = func(tarball []byte) (*AppPackage, error) {
		return &AppPackage{Manifest: m, Tarball: tarball}, nil
	}
	return p
}

func TestManagedPackageProviderResolveMapsManifest(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	got, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "staged-1"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	spec := got.Spec
	if spec.ID != "demo" || spec.Version != "1.2.3" || spec.SpecVersion != "0.1" {
		t.Fatalf("identity mapping: %#v", spec)
	}
	if spec.ProviderKind != platform.ProviderManagedPackage || spec.RuntimeKind != platform.RuntimeNativeSystemd {
		t.Fatalf("kinds: %s / %s", spec.ProviderKind, spec.RuntimeKind)
	}
	if spec.RequestedPort != 9000 || spec.Entry != "app/main" || spec.Healthz != "/healthz" {
		t.Fatalf("runtime fields: %#v", spec)
	}
	if spec.SourceDigest != sha256Hex([]byte("tarball-bytes")) {
		t.Fatalf("source digest: %s", spec.SourceDigest)
	}
	if spec.SourceReference != "staged-1" {
		t.Fatalf("source reference: %s", spec.SourceReference)
	}
	want := map[string]bool{
		"storage:/data/nas1/Demo": true, "db:pgsql": true, "cache": true,
		"mqtt:sub:in/t": true, "mqtt:pub:out/t": true,
	}
	for _, perm := range spec.RequestedPermissions {
		delete(want, perm)
	}
	if len(want) != 0 {
		t.Fatalf("missing permissions: %#v (got %#v)", want, spec.RequestedPermissions)
	}
	if spec.UnitTemplate != "" || spec.UnitName != "" {
		t.Fatalf("unit fields must stay empty at spec stage: %#v", spec)
	}
}

func TestManagedPackageProviderRejectsUntrustedSignature(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	p.verify = func(tarball, sig []byte) error {
		return errors.New("ed25519: bad signature from 10.1.2.3 /opt/nas/secret")
	}
	_, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "staged-1"})
	if !errors.Is(err, platform.ErrPrepareFailed) {
		t.Fatalf("want ErrPrepareFailed, got %v", err)
	}
	if string(platform.NewError(platform.ErrorCodePrepareFailed, nil).Error()) != err.Error() {
		t.Fatalf("error text must be the bare code, got %q", err.Error())
	}
}

func TestManagedPackageProviderFailsWhenSourceMissing(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	_, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "not-staged"})
	if !errors.Is(err, platform.ErrPrepareFailed) {
		t.Fatalf("want ErrPrepareFailed, got %v", err)
	}
}
