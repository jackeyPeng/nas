package apps

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"nas-panel/modules/apps/platform"
)

func fakeCalls(fs *fakeExecutor) []string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	out := make([]string, len(fs.calls))
	copy(out, fs.calls)
	return out
}

func resetFakeCalls(fs *fakeExecutor) {
	fs.mu.Lock()
	fs.calls = nil
	fs.mu.Unlock()
}

func hasCall(calls []string, want string) bool {
	for _, c := range calls {
		if c == want {
			return true
		}
	}
	return false
}

func hasCallPrefix(calls []string, prefix string) bool {
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func fakeMkdirStorage(fs *fakeExecutor) func(path string) error {
	return func(path string) error {
		fs.mu.Lock()
		defer fs.mu.Unlock()
		fs.record("mkdir-storage %s", path)
		return nil
	}
}

func nativeTestAuthorized(id, version, reference string) platform.AuthorizedApplication {
	return platform.AuthorizedApplication{
		Spec: platform.ApplicationSpec{
			ID:              id,
			Name:            "Demo",
			Version:         version,
			SpecVersion:     "0.1",
			ProviderKind:    platform.ProviderManagedPackage,
			RuntimeKind:     platform.RuntimeNativeSystemd,
			Entry:           "app/main",
			Healthz:         "/healthz",
			RequestedPort:   9100,
			SourceDigest:    sha256Hex([]byte("tarball-" + reference)),
			SourceReference: reference,
		},
		Grant: platform.EffectiveGrant{
			Storage:  []string{"/data/nas1/Demo"},
			Port:     9100,
			UnitName: appUnitName(id),
		},
	}
}

func nativeTestUnitTemplate(id string) string {
	return fmt.Sprintf(`[Unit]
Description=Demo %s
After=network.target

[Service]
ExecStart=/var/lib/nas/apps/%s/app/main
Environment=APP_PORT=__PORT__
Environment=APP_DATA_DIR=__DATA_DIR__
Environment=APP_SECRET=__NAS_SECRET__

[Install]
WantedBy=multi-user.target
`, id, id)
}

func nativeTestPackage(id, version, reference string, storage []string) *AppPackage {
	return &AppPackage{
		Manifest: &Manifest{
			ID:          id,
			Name:        "Demo",
			Version:     version,
			Spec:        "0.1",
			Port:        9100,
			Entry:       "app/main",
			Healthz:     "/healthz",
			Permissions: Permissions{Storage: storage},
		},
		Files: map[string][]byte{
			"manifest.json": []byte(`{"id":"` + id + `"}`),
			"unit.tpl":      []byte(nativeTestUnitTemplate(id)),
			"app/main":      []byte("#!/bin/sh\necho ok\n"),
		},
		Tarball: []byte("tarball-" + reference),
	}
}

func newNativeTestRuntime(t *testing.T, fs *fakeExecutor, pkgs map[string]*AppPackage) *NativeSystemdRuntime {
	t.Helper()
	r := NewNativeSystemdRuntime(fs,
		func(reference string) ([]byte, error) {
			if _, ok := pkgs[reference]; !ok {
				return nil, errors.New("source missing: " + reference)
			}
			return []byte("tarball-" + reference), nil
		},
		func(id string) (string, error) { return "secret-for-" + id, nil },
	)
	r.unpack = func(tarball []byte) (*AppPackage, error) {
		ref := strings.TrimPrefix(string(tarball), "tarball-")
		pkg, ok := pkgs[ref]
		if !ok {
			return nil, errors.New("unexpected tarball")
		}
		return pkg, nil
	}
	r.baseEnv = func(id string, perm Permissions) ([]string, error) {
		return []string{"Environment=TEST_BASE=" + id}, nil
	}
	r.mkdirStorage = fakeMkdirStorage(fs)
	r.deprovisionBase = func(id string) []error { return nil }
	return r
}

func TestNativeSystemdRuntimeKind(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	r := NewNativeSystemdRuntime(fs, nil, nil)
	if got := r.Kind(); got != platform.RuntimeNativeSystemd {
		t.Fatalf("Kind() = %q, want %q", got, platform.RuntimeNativeSystemd)
	}
}

func TestNativeSystemdRuntimePrepareRegistersHandleWithoutSideEffects(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	pkgs := map[string]*AppPackage{
		"ref-demo": nativeTestPackage("demo", "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
	}
	r := newNativeTestRuntime(t, fs, pkgs)
	baseCalled := false
	r.baseEnv = func(id string, perm Permissions) ([]string, error) {
		baseCalled = true
		return nil, nil
	}

	prepared, err := r.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if !reflect.DeepEqual(prepared.App, auth) {
		t.Fatalf("prepared app = %#v, want %#v", prepared.App, auth)
	}
	if prepared.RuntimeID == "" {
		t.Fatal("RuntimeID must not be empty")
	}
	if calls := fakeCalls(fs); len(calls) != 0 {
		t.Fatalf("prepare must not invoke executor: %#v", calls)
	}
	if baseCalled {
		t.Fatal("prepare must not claim base services")
	}
	r.mu.Lock()
	payload, ok := r.handles[prepared.RuntimeID]
	handleCount := len(r.handles)
	r.mu.Unlock()
	if !ok || handleCount != 1 || payload == nil {
		t.Fatalf("handle not registered: ok=%v count=%d", ok, handleCount)
	}
}

func TestNativeSystemdRuntimePrepareRejectsInvalidInputs(t *testing.T) {
	base := func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication, map[string]*AppPackage) {
		auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
		pkgs := map[string]*AppPackage{
			"ref-demo": nativeTestPackage("demo", "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
		}
		return newNativeTestRuntime(t, fs, pkgs), auth, pkgs
	}

	cases := []struct {
		name  string
		setup func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication)
	}{
		{
			name: "digest mismatch",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, _ := base(fs)
				auth.Spec.SourceDigest = sha256Hex([]byte("other"))
				return r, auth
			},
		},
		{
			name: "manifest id mismatch",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, pkgs := base(fs)
				pkgs["ref-demo"].Manifest.ID = "other"
				return r, auth
			},
		},
		{
			name: "manifest version mismatch",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, pkgs := base(fs)
				pkgs["ref-demo"].Manifest.Version = "9.9.9"
				return r, auth
			},
		},
		{
			name: "source missing",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, _ := base(fs)
				auth.Spec.SourceReference = "ref-missing"
				auth.Spec.SourceDigest = sha256Hex([]byte("tarball-ref-missing"))
				return r, auth
			},
		},
		{
			name: "port zero",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, _ := base(fs)
				auth.Grant.Port = 0
				auth.Spec.RequestedPort = 0
				return r, auth
			},
		},
		{
			name: "port 70000",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, _ := base(fs)
				auth.Grant.Port = 70000
				return r, auth
			},
		},
		{
			name: "invalid unit name",
			setup: func(fs *fakeExecutor) (*NativeSystemdRuntime, platform.AuthorizedApplication) {
				r, auth, _ := base(fs)
				auth.Grant.UnitName = "nas-app-other.service"
				return r, auth
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := newFakeExecutor()
			fs.fsRoot = t.TempDir()
			r, auth := tc.setup(fs)
			_, err := r.Prepare(context.Background(), auth)
			if !errors.Is(err, platform.ErrPrepareFailed) {
				t.Fatalf("want ErrPrepareFailed, got %v", err)
			}
			if err.Error() != string(platform.ErrorCodePrepareFailed) {
				t.Fatalf("error text must be bare code, got %q", err.Error())
			}
		})
	}
}

func TestNativeSystemdRuntimePrepareNilDependencies(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	pkgs := map[string]*AppPackage{
		"ref-demo": nativeTestPackage("demo", "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
	}

	rNilLoad := NewNativeSystemdRuntime(fs, nil, func(id string) (string, error) { return "secret", nil })
	rNilLoad.unpack = func(tarball []byte) (*AppPackage, error) { return pkgs["ref-demo"], nil }
	_, err := rNilLoad.Prepare(context.Background(), auth)
	if !errors.Is(err, platform.ErrPrepareFailed) || err.Error() != string(platform.ErrorCodePrepareFailed) {
		t.Fatalf("nil load: want bare prepare_failed, got %v", err)
	}

	rNilSecret := NewNativeSystemdRuntime(fs, func(reference string) ([]byte, error) {
		return []byte("tarball-" + reference), nil
	}, nil)
	rNilSecret.unpack = func(tarball []byte) (*AppPackage, error) { return pkgs["ref-demo"], nil }
	_, err = rNilSecret.Prepare(context.Background(), auth)
	if !errors.Is(err, platform.ErrPrepareFailed) || err.Error() != string(platform.ErrorCodePrepareFailed) {
		t.Fatalf("nil secretFor: want bare prepare_failed, got %v", err)
	}

	rNilLoad.mu.Lock()
	n1 := len(rNilLoad.handles)
	rNilLoad.mu.Unlock()
	rNilSecret.mu.Lock()
	n2 := len(rNilSecret.handles)
	rNilSecret.mu.Unlock()
	if n1 != 0 || n2 != 0 {
		t.Fatalf("failed prepare must not register handles: %d / %d", n1, n2)
	}
}

func TestNativeSystemdRuntimeStartProvisionsAndConsumesHandle(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	id := "demo"
	storage := []string{"/data/nas1/Demo", "/data/nas2/Demo"}
	auth := nativeTestAuthorized(id, "1.0.0", "ref-demo")
	auth.Grant.Storage = storage
	pkgs := map[string]*AppPackage{
		"ref-demo": nativeTestPackage(id, "1.0.0", "ref-demo", storage),
	}
	r := newNativeTestRuntime(t, fs, pkgs)
	r.newSecret = func() (string, error) { return "fixed-secret", nil }

	prepared, err := r.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	res, err := r.Start(context.Background(), prepared)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if res.State != platform.StateHealthy {
		t.Fatalf("state = %q, want %q", res.State, platform.StateHealthy)
	}

	calls := fakeCalls(fs)
	find := func(want string) int {
		for i, c := range calls {
			if c == want {
				return i
			}
		}
		return -1
	}
	findPrefix := func(prefix string) int {
		for i, c := range calls {
			if strings.HasPrefix(c, prefix) {
				return i
			}
		}
		return -1
	}
	order := []struct {
		name string
		idx  int
	}{
		{"useradd", find("useradd -r -s /usr/sbin/nologin nasapp-demo")},
		{"provision", find("nas-app-provision.sh provision demo fm")},
		{"write-file", findPrefix("write-file ")},
		{"chown-app", find("nas-app-provision.sh chown-app demo /data/nas1/Demo")},
		{"write-unit", find("write-unit nas-app-demo.service")},
		{"daemon-reload", find("systemctl daemon-reload")},
		{"enable", find("systemctl enable nas-app-demo.service")},
		{"start", find("systemctl start nas-app-demo.service")},
	}
	for _, step := range order {
		if step.idx < 0 {
			t.Fatalf("missing %s call in %#v", step.name, calls)
		}
	}
	for i := 1; i < len(order); i++ {
		if order[i-1].idx >= order[i].idx {
			t.Fatalf("%s (%d) must precede %s (%d): %#v", order[i-1].name, order[i-1].idx, order[i].name, order[i].idx, calls)
		}
	}
	for _, p := range storage {
		if find("mkdir-storage "+p) < 0 {
			t.Fatalf("missing mkdirStorage for %s: %#v", p, calls)
		}
		if find("nas-app-provision.sh chown-app demo "+p) < 0 {
			t.Fatalf("missing chown-app for %s: %#v", p, calls)
		}
	}

	unitContent := fs.lastUnitContent
	for _, want := range []string{
		"[Service]",
		"ExecStart=/var/lib/nas/apps/demo/app/main",
		"Environment=APP_PORT=9100",
		"Environment=APP_DATA_DIR=/var/lib/nas/apps-data/demo",
		"Environment=APP_SECRET=fixed-secret",
		"Environment=TEST_BASE=demo",
		"ProtectSystem=strict",
		"User=nasapp-demo",
		"PrivateTmp=yes",
		"NoNewPrivileges=yes",
		"ReadWritePaths=/var/lib/nas/apps/demo /var/lib/nas/apps-data/demo /data/nas1/Demo /data/nas2/Demo",
	} {
		if !strings.Contains(unitContent, want) {
			t.Fatalf("unit content missing %q:\n%s", want, unitContent)
		}
	}
	for _, placeholder := range []string{"__PORT__", "__DATA_DIR__", "__NAS_SECRET__"} {
		if strings.Contains(unitContent, placeholder) {
			t.Fatalf("unit content still contains %s:\n%s", placeholder, unitContent)
		}
	}

	r.mu.Lock()
	remaining := len(r.handles)
	r.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("handles must be empty after start, got %d", remaining)
	}
}

func TestNativeSystemdRuntimeStartConsumesHandleOnFailure(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	pkgs := map[string]*AppPackage{
		"ref-demo": nativeTestPackage("demo", "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
	}
	r := newNativeTestRuntime(t, fs, pkgs)
	prepared, err := r.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	fs.failers["StartUnit"] = errors.New("start failed")

	_, err = r.Start(context.Background(), prepared)
	if !errors.Is(err, platform.ErrPrepareFailed) || err.Error() != string(platform.ErrorCodePrepareFailed) {
		t.Fatalf("want bare prepare_failed, got %v", err)
	}
	r.mu.Lock()
	remaining := len(r.handles)
	r.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("failed start must not leave handles, got %d", remaining)
	}
}

func TestNativeSystemdRuntimeStartWithoutHandleFails(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	pkgs := map[string]*AppPackage{
		"ref-demo": nativeTestPackage("demo", "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
	}
	r := newNativeTestRuntime(t, fs, pkgs)

	expectPrepareFailed := func(label string, err error) {
		t.Helper()
		if !errors.Is(err, platform.ErrPrepareFailed) || err.Error() != string(platform.ErrorCodePrepareFailed) {
			t.Fatalf("%s: want bare prepare_failed, got %v", label, err)
		}
		if calls := fakeCalls(fs); len(calls) != 0 {
			t.Fatalf("%s: start without handle must not call executor: %#v", label, calls)
		}
	}

	// 未 Prepare
	_, err := r.Start(context.Background(), platform.PreparedRuntime{App: auth, RuntimeID: "never-prepared"})
	expectPrepareFailed("never prepared", err)

	// 别的实例的 RuntimeID
	other := newNativeTestRuntime(t, fs, pkgs)
	prepared, err := other.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare on other instance: %v", err)
	}
	_, err = r.Start(context.Background(), prepared)
	expectPrepareFailed("other instance", err)

	// 已消费
	if _, err := other.Start(context.Background(), prepared); err != nil {
		t.Fatalf("first start on other instance: %v", err)
	}
	resetFakeCalls(fs)
	_, err = other.Start(context.Background(), prepared)
	expectPrepareFailed("already consumed", err)
}

func TestNativeSystemdRuntimeStopAndRestartDoNotDependOnHandle(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	r := NewNativeSystemdRuntime(fs, nil, nil)
	prepared := platform.PreparedRuntime{App: auth, RuntimeID: "unregistered"}

	stopRes, err := r.Stop(context.Background(), prepared)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if stopRes.State != platform.StateStopped {
		t.Fatalf("stop state = %q, want %q", stopRes.State, platform.StateStopped)
	}
	if calls := fakeCalls(fs); !hasCall(calls, "systemctl stop nas-app-demo.service") {
		t.Fatalf("missing stop call: %#v", calls)
	}

	resetFakeCalls(fs)
	restartRes, err := r.Restart(context.Background(), prepared)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if restartRes.State != platform.StateHealthy {
		t.Fatalf("restart state = %q, want %q", restartRes.State, platform.StateHealthy)
	}
	if calls := fakeCalls(fs); !hasCall(calls, "systemctl restart nas-app-demo.service") {
		t.Fatalf("missing restart call: %#v", calls)
	}
}

func TestNativeSystemdRuntimeHealth(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	r := NewNativeSystemdRuntime(fs, nil, nil)
	prepared := platform.PreparedRuntime{App: auth, RuntimeID: "unregistered"}

	healthy, err := r.Health(context.Background(), prepared)
	if err != nil {
		t.Fatalf("health: %v", err)
	}
	if !healthy.Healthy {
		t.Fatalf("want healthy, got %#v", healthy)
	}
	if calls := fakeCalls(fs); !hasCall(calls, "healthz-check 9100/healthz") {
		t.Fatalf("missing healthz check call: %#v", calls)
	}

	sensitive := "secret-token-XYZ /var/lib/nas/apps/demo leaked"
	fs.failers["CheckHealthz"] = errors.New(sensitive)
	unhealthy, err := r.Health(context.Background(), prepared)
	if err != nil {
		t.Fatalf("unhealthy health must not return error: %v", err)
	}
	if unhealthy.Healthy {
		t.Fatalf("want unhealthy, got %#v", unhealthy)
	}
	if strings.Contains(unhealthy.Message, "secret-token") || strings.Contains(unhealthy.Message, sensitive) {
		t.Fatalf("message must not leak underlying error: %q", unhealthy.Message)
	}
}

func TestNativeSystemdRuntimeRemove(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	auth := nativeTestAuthorized("demo", "1.0.0", "ref-demo")
	storagePath := "/data/nas1/Demo"
	r := NewNativeSystemdRuntime(fs, nil, nil)
	var deprovisionIDs []string
	r.deprovisionBase = func(id string) []error {
		deprovisionIDs = append(deprovisionIDs, id)
		return []error{errors.New("ignored cleanup failure")}
	}
	prepared := platform.PreparedRuntime{App: auth, RuntimeID: "unregistered"}

	res, err := r.Remove(context.Background(), prepared, platform.RemoveOptions{KeepData: true})
	if err != nil {
		t.Fatalf("remove keepData=true: %v", err)
	}
	if res.State != platform.StateRemoved {
		t.Fatalf("remove state = %q, want %q", res.State, platform.StateRemoved)
	}
	if len(deprovisionIDs) != 0 {
		t.Fatalf("keepData=true must not call deprovisionBase: %#v", deprovisionIDs)
	}
	calls := fakeCalls(fs)
	for _, want := range []string{
		"systemctl stop nas-app-demo.service",
		"systemctl disable nas-app-demo.service",
		"rm -rf /etc/systemd/system/nas-app-demo.service",
		"systemctl daemon-reload",
		"nas-app-provision.sh remove demo true",
	} {
		if !hasCall(calls, want) {
			t.Fatalf("missing call %q in %#v", want, calls)
		}
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "rm -rf ") && strings.Contains(c, storagePath) {
			t.Fatalf("remove must never delete storage path: %q", c)
		}
	}

	resetFakeCalls(fs)
	res, err = r.Remove(context.Background(), prepared, platform.RemoveOptions{KeepData: false})
	if err != nil {
		t.Fatalf("remove keepData=false: %v", err)
	}
	if res.State != platform.StateRemoved {
		t.Fatalf("remove state = %q, want %q", res.State, platform.StateRemoved)
	}
	if len(deprovisionIDs) != 1 || deprovisionIDs[0] != "demo" {
		t.Fatalf("keepData=false must call deprovisionBase(demo) once: %#v", deprovisionIDs)
	}
	calls = fakeCalls(fs)
	if !hasCall(calls, "nas-app-provision.sh remove demo false") {
		t.Fatalf("missing RemoveAppDirs(keepData=false) call: %#v", calls)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "rm -rf ") && strings.Contains(c, storagePath) {
			t.Fatalf("remove must never delete storage path: %q", c)
		}
	}
}

func TestNativeSystemdRuntimeUpgradeSuccess(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	id := "demo"
	auth := nativeTestAuthorized(id, "1.0.0", "ref-demo")
	next := nativeTestAuthorized(id, "2.0.0", "ref-demo-v2")
	pkgs := map[string]*AppPackage{
		"ref-demo":    nativeTestPackage(id, "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
		"ref-demo-v2": nativeTestPackage(id, "2.0.0", "ref-demo-v2", []string{"/data/nas1/Demo"}),
	}
	r := newNativeTestRuntime(t, fs, pkgs)
	prepared, err := r.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := r.Start(context.Background(), prepared); err != nil {
		t.Fatalf("start: %v", err)
	}
	resetFakeCalls(fs)

	got, err := r.Upgrade(context.Background(), prepared, next)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if got.State != platform.StateHealthy {
		t.Fatalf("upgrade state = %q, want %q", got.State, platform.StateHealthy)
	}

	calls := fakeCalls(fs)
	if len(calls) == 0 {
		t.Fatal("upgrade recorded no calls")
	}
	mvPrefix := "mv /var/lib/nas/apps/demo /var/lib/nas/apps/demo.bak-"
	if !strings.HasPrefix(calls[0], mvPrefix) {
		t.Fatalf("first call must back up program dir, got %#v", calls)
	}
	backupDir := strings.TrimPrefix(calls[0], "mv /var/lib/nas/apps/demo ")
	for _, prefix := range []string{
		"nas-app-provision.sh provision demo fm",
		"write-file /var/lib/nas/apps/demo/",
		"write-unit nas-app-demo.service",
		"systemctl restart nas-app-demo.service",
		"healthz-check 9100/healthz",
	} {
		if !hasCallPrefix(calls, prefix) {
			t.Fatalf("missing call with prefix %q in %#v", prefix, calls)
		}
	}
	if last := calls[len(calls)-1]; last != "rm -rf "+backupDir {
		t.Fatalf("last call = %q, want backup cleanup %q", last, "rm -rf "+backupDir)
	}
	unitContent := fs.lastUnitContent
	if !strings.Contains(unitContent, "Environment=APP_SECRET=secret-for-demo") {
		t.Fatalf("upgrade unit must use secretFor secret:\n%s", unitContent)
	}
	for _, placeholder := range []string{"__PORT__", "__DATA_DIR__", "__NAS_SECRET__"} {
		if strings.Contains(unitContent, placeholder) {
			t.Fatalf("upgraded unit content still contains %s:\n%s", placeholder, unitContent)
		}
	}
}

func TestNativeSystemdRuntimeUpgradeRollsBackOnHealthzFailure(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	id := "demo"
	auth := nativeTestAuthorized(id, "1.0.0", "ref-demo")
	next := nativeTestAuthorized(id, "2.0.0", "ref-demo-v2")
	pkgs := map[string]*AppPackage{
		"ref-demo":    nativeTestPackage(id, "1.0.0", "ref-demo", []string{"/data/nas1/Demo"}),
		"ref-demo-v2": nativeTestPackage(id, "2.0.0", "ref-demo-v2", []string{"/data/nas1/Demo"}),
	}
	r := newNativeTestRuntime(t, fs, pkgs)
	prepared, err := r.Prepare(context.Background(), auth)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if _, err := r.Start(context.Background(), prepared); err != nil {
		t.Fatalf("start: %v", err)
	}
	resetFakeCalls(fs)
	r.upgradeHealthzTimeout = 30 * time.Millisecond
	fs.failers["CheckHealthz"] = errors.New("unhealthy leaked-secret")

	_, err = r.Upgrade(context.Background(), prepared, next)
	if !errors.Is(err, platform.ErrPrepareFailed) || err.Error() != string(platform.ErrorCodePrepareFailed) {
		t.Fatalf("want bare prepare_failed, got %v", err)
	}

	programDir := appProgramDir(id)
	calls := fakeCalls(fs)
	if len(calls) < 5 {
		t.Fatalf("expected upgrade + rollback calls, got %#v", calls)
	}
	if !strings.HasPrefix(calls[0], "mv "+programDir+" "+programDir+".bak-") {
		t.Fatalf("first call must back up program dir, got %#v", calls)
	}
	backupDir := strings.TrimPrefix(calls[0], "mv "+programDir+" ")
	tail := calls[len(calls)-4:]
	wantTail := []string{
		"systemctl stop nas-app-demo.service",
		"rm -rf " + programDir,
		"mv " + backupDir + " " + programDir,
		"systemctl restart nas-app-demo.service",
	}
	for i := range wantTail {
		if tail[i] != wantTail[i] {
			t.Fatalf("rollback tail[%d] = %q, want %q (all calls: %#v)", i, tail[i], wantTail[i], calls)
		}
	}
}

func TestNativeSystemdRuntimeConcurrentPrepareStart(t *testing.T) {
	fs := newFakeExecutor()
	fs.fsRoot = t.TempDir()
	const workers = 8
	pkgs := make(map[string]*AppPackage, workers)
	apps := make([]platform.AuthorizedApplication, workers)
	for i := 0; i < workers; i++ {
		id := fmt.Sprintf("app%d", i)
		ref := "ref-" + id
		apps[i] = nativeTestAuthorized(id, "1.0.0", ref)
		pkgs[ref] = nativeTestPackage(id, "1.0.0", ref, []string{"/data/nas1/" + id})
	}
	r := newNativeTestRuntime(t, fs, pkgs)

	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := range apps {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			prepared, err := r.Prepare(context.Background(), apps[idx])
			if err != nil {
				errs[idx] = err
				return
			}
			if _, err := r.Start(context.Background(), prepared); err != nil {
				errs[idx] = err
			}
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}
	r.mu.Lock()
	remaining := len(r.handles)
	r.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("handles must be empty after concurrent prepare/start, got %d", remaining)
	}
}
