package apps

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"nas-panel/modules/apps/platform"
)

func TestInitAppsWiresPlatformRegistry(t *testing.T) {
	prevReg := reg
	t.Cleanup(func() { reg = prevReg })

	if err := InitApps(t.TempDir()); err != nil {
		t.Fatalf("InitApps: %v", err)
	}
	if reg.platformReg == nil {
		t.Fatalf("reg.platformReg is nil")
	}

	provider, runtime, err := reg.platformReg.Resolve(platform.ProviderManagedPackage, platform.RuntimeNativeSystemd)
	if err != nil {
		t.Fatalf("resolve managed-package/native-systemd: %v", err)
	}
	if _, ok := provider.(*ManagedPackageProvider); !ok {
		t.Fatalf("provider type = %T, want *ManagedPackageProvider", provider)
	}
	if _, ok := runtime.(*NativeSystemdRuntime); !ok {
		t.Fatalf("runtime type = %T, want *NativeSystemdRuntime", runtime)
	}
	if provider.Kind() != platform.ProviderManagedPackage {
		t.Fatalf("provider.Kind() = %q", provider.Kind())
	}
	if runtime.Kind() != platform.RuntimeNativeSystemd {
		t.Fatalf("runtime.Kind() = %q", runtime.Kind())
	}

	if _, _, err := reg.platformReg.Resolve(platform.ProviderMarket, platform.RuntimeNativeSystemd); !errors.Is(err, platform.ErrUnknownProvider) {
		t.Fatalf("resolve market provider error = %v, want ErrUnknownProvider", err)
	}
	if _, _, err := reg.platformReg.Resolve(platform.ProviderManagedPackage, platform.RuntimeExternalService); !errors.Is(err, platform.ErrUnknownRuntime) {
		t.Fatalf("resolve external-service runtime error = %v, want ErrUnknownRuntime", err)
	}
}

func TestNewPlatformRegistryRejectsMissingDependencies(t *testing.T) {
	db, err := openAppsDB(t.TempDir())
	if err != nil {
		t.Fatalf("openAppsDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exec := newFakeExecutor()

	if _, err := newPlatformRegistry("", exec, db); err == nil {
		t.Fatalf("empty dataDir: want error, got nil")
	}
	if _, err := newPlatformRegistry(t.TempDir(), nil, db); err == nil {
		t.Fatalf("nil exec: want error, got nil")
	}
	if _, err := newPlatformRegistry(t.TempDir(), exec, nil); err == nil {
		t.Fatalf("nil db: want error, got nil")
	}
}

func TestStagedPackageLoader(t *testing.T) {
	dataDir := t.TempDir()
	tmpDir := appsTmpDir(dataDir)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatalf("mkdir tmp dir: %v", err)
	}

	const id = "demo-app"
	wantTarball := []byte("tarball-bytes")
	wantSig := []byte("sig-bytes")
	if err := os.WriteFile(stagedTarballPath(dataDir, id), wantTarball, 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}
	if err := os.WriteFile(stagedSignaturePath(dataDir, id), wantSig, 0o600); err != nil {
		t.Fatalf("write sig: %v", err)
	}

	loader := newStagedPackageLoader(dataDir)

	gotTarball, gotSig, err := loader(id)
	if err != nil {
		t.Fatalf("loader(%q): %v", id, err)
	}
	if string(gotTarball) != string(wantTarball) {
		t.Fatalf("tarball = %q, want %q", gotTarball, wantTarball)
	}
	if string(gotSig) != string(wantSig) {
		t.Fatalf("sig = %q, want %q", gotSig, wantSig)
	}

	const missingSigID = "no-sig-app"
	if err := os.WriteFile(stagedTarballPath(dataDir, missingSigID), wantTarball, 0o600); err != nil {
		t.Fatalf("write tarball for missing-sig case: %v", err)
	}
	if _, _, err := loader(missingSigID); err == nil {
		t.Fatalf("missing sig: want error, got nil")
	}

	const missingTarballID = "no-tarball-app"
	if err := os.WriteFile(stagedSignaturePath(dataDir, missingTarballID), wantSig, 0o600); err != nil {
		t.Fatalf("write sig for missing-tarball case: %v", err)
	}
	if _, _, err := loader(missingTarballID); err == nil {
		t.Fatalf("missing tarball: want error, got nil")
	}

	for _, bad := range []string{"../x", "a/b", "", "A"} {
		if _, _, err := loader(bad); err == nil {
			t.Fatalf("invalid reference %q: want error, got nil", bad)
		}
		if _, err := os.Stat(filepath.Join(tmpDir, bad+".tar.gz")); err == nil {
			t.Fatalf("invalid reference %q must not touch disk, but tarball path exists", bad)
		}
	}
}

func TestStagedSignaturePath(t *testing.T) {
	dataDir := "/data/nas1/apps-data"
	const id = "demo-app"
	got := stagedSignaturePath(dataDir, id)
	want := filepath.Join(appsTmpDir(dataDir), id+".sig")
	if got != want {
		t.Fatalf("stagedSignaturePath = %q, want %q", got, want)
	}
}

func TestStagedTarballLoader(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.MkdirAll(appsTmpDir(dataDir), 0o755); err != nil {
		t.Fatalf("mkdir tmp dir: %v", err)
	}

	const id = "demo-app"
	want := []byte("tarball-bytes")
	if err := os.WriteFile(stagedTarballPath(dataDir, id), want, 0o600); err != nil {
		t.Fatalf("write tarball: %v", err)
	}

	loader := newStagedTarballLoader(dataDir)

	got, err := loader(id)
	if err != nil {
		t.Fatalf("loader(%q): %v", id, err)
	}
	if string(got) != string(want) {
		t.Fatalf("tarball = %q, want %q", got, want)
	}

	if _, err := loader("missing-app"); err == nil {
		t.Fatalf("missing file: want error, got nil")
	}

	for _, bad := range []string{"../x", "a/b", "", "A"} {
		if _, err := loader(bad); err == nil {
			t.Fatalf("invalid reference %q: want error, got nil", bad)
		}
	}
}

func TestInstalledSecretFor(t *testing.T) {
	db, err := openAppsDB(t.TempDir())
	if err != nil {
		t.Fatalf("openAppsDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	const id = "demo-app"
	if err := insertInstalledApp(db, installedApp{
		ID:      id,
		Name:    "Demo",
		Version: "1.0.0",
		Spec:    "0.1",
		Port:    9000,
		Unit:    "nas-app-demo-app.service",
		Secret:  "supersecret",
		Healthz: "/healthz",
		Status:  statusInstalled,
	}); err != nil {
		t.Fatalf("insertInstalledApp: %v", err)
	}

	secretFor := installedSecretFor(db)

	got, err := secretFor(id)
	if err != nil {
		t.Fatalf("secretFor(%q): %v", id, err)
	}
	if got != "supersecret" {
		t.Fatalf("secret = %q, want %q", got, "supersecret")
	}

	if _, err := secretFor("unknown-app"); err == nil {
		t.Fatalf("unknown id: want error, got nil")
	}

	const emptySecretID = "empty-secret-app"
	if err := insertInstalledApp(db, installedApp{
		ID:      emptySecretID,
		Name:    "Empty",
		Version: "1.0.0",
		Spec:    "0.1",
		Port:    9001,
		Unit:    "nas-app-empty-secret-app.service",
		Secret:  "",
		Healthz: "/healthz",
		Status:  statusInstalled,
	}); err != nil {
		t.Fatalf("insertInstalledApp(empty secret): %v", err)
	}
	if _, err := secretFor(emptySecretID); err == nil {
		t.Fatalf("empty secret: want error, got nil")
	}
}
