package apps

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"nas-panel/common"
	"nas-panel/modules/apps/platform"
)

// NativeSystemdRuntime 实现 platform.Runtime：把经过 Provider 验签/授权的
// 应用包落成原生 systemd unit。Prepare 只做内存校验与登记（零 Executor
// 调用、零文件写入、零 base 申领），Start 才执行落地副作用；prepare→start
// 之间需要携带的解包结果与渲染参数放在实例级 handle 表中（方案 A），
// PreparedRuntime 领域值保持纯 App + RuntimeID 形态。
type NativeSystemdRuntime struct {
	exec      Executor
	load      func(reference string) ([]byte, error)
	secretFor func(id string) (string, error)

	// 可注入的内部依赖（默认指向生产实现；同包测试可直接替换字段）。
	unpack                func(tarball []byte) (*AppPackage, error)
	newSecret             func() (string, error)
	baseEnv               func(id string, perm Permissions) ([]string, error)
	deprovisionBase       func(id string) []error
	mkdirStorage          func(path string) error
	healthTimeout         time.Duration
	upgradeHealthzTimeout time.Duration

	// handles 是 Prepare→Start 同进程 handle 表：key 为 Prepare 生成的
	// RuntimeID，value 为未导出 payload。表是实例字段而非包级全局，
	// 避免多个 Runtime 实例/测试之间串状态；全部访问持 mu。
	mu      sync.Mutex
	handles map[string]*nativePreparedPayload
}

// nativePreparedPayload 是 Prepare 产出、Start 消费的未导出载荷：只存在于
// 进程内存的 handle 表中，不进日志、不入库、不进任何错误文本。
type nativePreparedPayload struct {
	id         string
	unit       string
	port       int
	healthz    string
	username   string
	programDir string
	dataDir    string
	secret     string
	pkg        *AppPackage
}

// 编译期确认 NativeSystemdRuntime 实现 platform.Runtime。
var _ platform.Runtime = (*NativeSystemdRuntime)(nil)

// NewNativeSystemdRuntime 构造 native-systemd Runtime。load/secretFor 由调用方
// 注入（分别负责取暂存 tarball 与取应用持久化密钥）；传 nil 时运行时在
// Prepare/Upgrade 使用处返回 PlatformError(prepare_failed)，不 panic。
func NewNativeSystemdRuntime(exec Executor, load func(reference string) ([]byte, error), secretFor func(id string) (string, error)) *NativeSystemdRuntime {
	return &NativeSystemdRuntime{
		exec:                  exec,
		load:                  load,
		secretFor:             secretFor,
		unpack:                UnpackAppPackage,
		newSecret:             generateAppSecret,
		baseEnv:               provisionBaseServices,
		deprovisionBase:       deprovisionBaseServices,
		mkdirStorage:          defaultMkdirStorage,
		healthTimeout:         30 * time.Second,
		upgradeHealthzTimeout: upgradeHealthzTimeout,
		handles:               make(map[string]*nativePreparedPayload),
	}
}

// defaultMkdirStorage 是 mkdirStorage 的默认实现：沿用既有 storage 路径
// 创建方式（common.SudoExec("mkdir","-p",path)，路径恒以 /data/ 开头）。
func defaultMkdirStorage(path string) error {
	_, err := common.SudoExec("mkdir", "-p", path)
	return err
}

func (r *NativeSystemdRuntime) Kind() platform.RuntimeKind {
	return platform.RuntimeNativeSystemd
}

// newNativeRuntimeID 生成 Prepare 用的 RuntimeID：crypto/rand 8 字节 hex，
// 不依赖 platform 包内部的 randomID。
func newNativeRuntimeID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// nativeSystemdTarget 从授权应用领域值推导落盘/调用需要的目标信息：
// id 非空；unit 默认 appUnitName(id)，显式提供时必须一致；port 取
// Grant.Port，缺省回退 Spec.RequestedPort，必须落在 1..65535；healthz 非空。
func nativeSystemdTarget(app platform.AuthorizedApplication) (id, unit string, port int, healthz string, err error) {
	id = app.Spec.ID
	if id == "" {
		return "", "", 0, "", errors.New("application id is empty")
	}
	expectedUnit := appUnitName(id)
	unit = app.Grant.UnitName
	if unit == "" {
		unit = expectedUnit
	} else if unit != expectedUnit {
		return "", "", 0, "", errors.New("unit name does not match application id")
	}
	port = app.Grant.Port
	if port == 0 {
		port = app.Spec.RequestedPort
	}
	if port < 1 || port > 65535 {
		return "", "", 0, "", errors.New("port out of range")
	}
	healthz = app.Spec.Healthz
	if healthz == "" {
		return "", "", 0, "", errors.New("healthz path is empty")
	}
	return id, unit, port, healthz, nil
}

// prepareFailed 把所有对外错误归一化为 PlatformError(prepare_failed)：
// Error() 只返回裸 code，不泄漏路径/凭据/底层消息。
func prepareFailed(cause error) error {
	return platform.NewError(platform.ErrorCodePrepareFailed, cause)
}

// loadVerifiedPackage 复用 Prepare 的 load→摘要校验→unpack→身份复核链路。
// Runtime 不重复验签（签名在 ManagedPackageProvider.Resolve 内完成）；
// SourceDigest 与 manifest 身份复核用于防止 Resolve→Prepare 之间暂存包被替换。
func (r *NativeSystemdRuntime) loadVerifiedPackage(spec platform.ApplicationSpec) (*AppPackage, error) {
	if r.load == nil {
		return nil, errors.New("load is not configured")
	}
	tarball, err := r.load(spec.SourceReference)
	if err != nil {
		return nil, err
	}
	if spec.SourceDigest != "" && spec.SourceDigest != sha256Hex(tarball) {
		return nil, errors.New("source digest mismatch")
	}
	if r.unpack == nil {
		return nil, errors.New("unpack is not configured")
	}
	pkg, err := r.unpack(tarball)
	if err != nil {
		return nil, err
	}
	if pkg == nil || pkg.Manifest == nil || pkg.Manifest.ID != spec.ID || pkg.Manifest.Version != spec.Version {
		return nil, errors.New("package identity mismatch")
	}
	return pkg, nil
}

// Prepare 只做校验与内存登记：零 Executor 调用、零文件系统写入、零 base 申领。
func (r *NativeSystemdRuntime) Prepare(_ context.Context, app platform.AuthorizedApplication) (platform.PreparedRuntime, error) {
	id, unit, port, healthz, err := nativeSystemdTarget(app)
	if err != nil {
		return platform.PreparedRuntime{}, prepareFailed(err)
	}
	// secretFor 在 Prepare 不直接使用，但构造时传 nil 说明调用方漏接线；
	// 提前拒绝，避免 Start/Upgrade 阶段才暴露。
	if r.load == nil || r.unpack == nil || r.newSecret == nil || r.secretFor == nil {
		return platform.PreparedRuntime{}, prepareFailed(errors.New("native runtime dependency missing"))
	}
	pkg, err := r.loadVerifiedPackage(app.Spec)
	if err != nil {
		return platform.PreparedRuntime{}, prepareFailed(err)
	}
	secret, err := r.newSecret()
	if err != nil {
		return platform.PreparedRuntime{}, prepareFailed(err)
	}
	runtimeID, err := newNativeRuntimeID()
	if err != nil {
		return platform.PreparedRuntime{}, prepareFailed(err)
	}

	payload := &nativePreparedPayload{
		id:         id,
		unit:       unit,
		port:       port,
		healthz:    healthz,
		username:   appSystemUser(id),
		programDir: appProgramDir(id),
		dataDir:    appDataDir(id),
		secret:     secret,
		pkg:        pkg,
	}

	r.mu.Lock()
	if r.handles == nil {
		r.handles = make(map[string]*nativePreparedPayload)
	}
	r.handles[runtimeID] = payload
	r.mu.Unlock()

	return platform.PreparedRuntime{App: app, RuntimeID: runtimeID}, nil
}

// takeHandle 在锁内取出并删除 handle：Start 入口一次性消费，成功/失败都不
// 留残留。缺 handle 返回 (nil, false)，由调用方转为 prepare_failed。
func (r *NativeSystemdRuntime) takeHandle(runtimeID string) (*nativePreparedPayload, bool) {
	if runtimeID == "" {
		return nil, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	payload, ok := r.handles[runtimeID]
	if ok {
		delete(r.handles, runtimeID)
	}
	return payload, ok
}

// dropHandle 对不在 Start 路径上的操作做 best-effort 清理（不存在不报错）。
func (r *NativeSystemdRuntime) dropHandle(runtimeID string) {
	if runtimeID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.handles, runtimeID)
}

// prepareStorage 按 manifest 声明的 storage 路径逐条 mkdir + chown 给应用用户。
func (r *NativeSystemdRuntime) prepareStorage(id string, perm Permissions) error {
	for _, p := range perm.Storage {
		if r.mkdirStorage == nil {
			return errors.New("mkdirStorage is not configured")
		}
		if err := r.mkdirStorage(p); err != nil {
			return err
		}
		if err := r.exec.ChownApp(id, p); err != nil {
			return err
		}
	}
	return nil
}

// Start 在入口一次性取走 handle，随后按既有 provisionApp 顺序落地副作用，
// 全程只使用 payload 不重新从 prepared.App 推导。
func (r *NativeSystemdRuntime) Start(_ context.Context, prepared platform.PreparedRuntime) (platform.OperationResult, error) {
	payload, ok := r.takeHandle(prepared.RuntimeID)
	if !ok || payload == nil {
		return platform.OperationResult{}, prepareFailed(errors.New("prepared runtime handle missing"))
	}
	fail := func(err error) (platform.OperationResult, error) {
		return platform.OperationResult{}, prepareFailed(err)
	}
	if r.exec == nil {
		return fail(errors.New("executor is not configured"))
	}

	if _, err := r.exec.AddAppUser(payload.username); err != nil {
		// 用户可能已存在（重试 confirm 的场景）：LookupUser 能查到就放行。
		if _, _, lookErr := r.exec.LookupUser(payload.username); lookErr != nil {
			return fail(err)
		}
	}
	if _, _, err := r.exec.LookupUser(payload.username); err != nil {
		return fail(err)
	}

	if err := r.exec.ProvisionAppDirs(payload.id); err != nil {
		return fail(err)
	}
	if err := writeAppFiles(r.exec, payload.programDir, payload.pkg.Files); err != nil {
		return fail(err)
	}
	if err := r.prepareStorage(payload.id, payload.pkg.Manifest.Permissions); err != nil {
		return fail(err)
	}
	if r.baseEnv == nil {
		return fail(errors.New("base env is not configured"))
	}
	extraEnv, err := r.baseEnv(payload.id, payload.pkg.Manifest.Permissions)
	if err != nil {
		return fail(err)
	}

	readWritePaths := append([]string{payload.programDir, payload.dataDir}, payload.pkg.Manifest.Permissions.Storage...)
	unitContent := buildAppUnit(
		string(payload.pkg.Files["unit.tpl"]),
		payload.port, payload.dataDir, payload.secret, payload.username, readWritePaths, extraEnv,
	)
	if err := r.exec.WriteUnitFile(payload.unit, unitContent); err != nil {
		return fail(err)
	}
	if err := markExecutables(payload.programDir, unitContent); err != nil {
		return fail(err)
	}
	if _, err := r.exec.DaemonReload(); err != nil {
		return fail(err)
	}
	if _, err := r.exec.EnableUnit(payload.unit); err != nil {
		return fail(err)
	}
	if _, err := r.exec.StartUnit(payload.unit); err != nil {
		return fail(err)
	}

	timeout := r.healthTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if err := waitHealthz(r.exec, payload.port, payload.healthz, timeout); err != nil {
		return fail(err)
	}
	return platform.OperationResult{State: platform.StateHealthy}, nil
}

// Stop 不依赖 handle：目标信息全部从 prepared.App 推导。
func (r *NativeSystemdRuntime) Stop(_ context.Context, prepared platform.PreparedRuntime) (platform.OperationResult, error) {
	r.dropHandle(prepared.RuntimeID)
	_, unit, _, _, err := nativeSystemdTarget(prepared.App)
	if err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	if r.exec == nil {
		return platform.OperationResult{}, prepareFailed(errors.New("executor is not configured"))
	}
	if _, err := r.exec.StopUnit(unit); err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	return platform.OperationResult{State: platform.StateStopped}, nil
}

// Restart 不依赖 handle：目标信息全部从 prepared.App 推导。
func (r *NativeSystemdRuntime) Restart(_ context.Context, prepared platform.PreparedRuntime) (platform.OperationResult, error) {
	r.dropHandle(prepared.RuntimeID)
	_, unit, _, _, err := nativeSystemdTarget(prepared.App)
	if err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	if r.exec == nil {
		return platform.OperationResult{}, prepareFailed(errors.New("executor is not configured"))
	}
	if _, err := r.exec.RestartUnit(unit); err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	return platform.OperationResult{State: platform.StateHealthy}, nil
}

// Health 不依赖 handle：从 prepared.App 推导 port/healthz 做单次探测。
// 探测失败属于「不健康」的正常结果，不是操作错误；Message 不携带底层错误文本。
func (r *NativeSystemdRuntime) Health(_ context.Context, prepared platform.PreparedRuntime) (platform.HealthResult, error) {
	r.dropHandle(prepared.RuntimeID)
	_, _, port, healthz, err := nativeSystemdTarget(prepared.App)
	if err != nil {
		return platform.HealthResult{}, prepareFailed(err)
	}
	if r.exec == nil {
		return platform.HealthResult{}, prepareFailed(errors.New("executor is not configured"))
	}
	if err := r.exec.CheckHealthz(port, healthz); err != nil {
		return platform.HealthResult{Healthy: false, Message: "unhealthy"}, nil
	}
	return platform.HealthResult{Healthy: true}, nil
}

// Remove 不依赖 handle：先 best-effort 清理 unit，再传播目录/用户清理错误；
// 永不删除 manifest 声明的 storage 路径（用户数据区）。
func (r *NativeSystemdRuntime) Remove(_ context.Context, prepared platform.PreparedRuntime, opts platform.RemoveOptions) (platform.OperationResult, error) {
	r.dropHandle(prepared.RuntimeID)
	id, unit, _, _, err := nativeSystemdTarget(prepared.App)
	if err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	if r.exec == nil {
		return platform.OperationResult{}, prepareFailed(errors.New("executor is not configured"))
	}

	// 以下四步 best-effort，失败不阻断卸载；storage 路径不在此列。
	r.exec.StopUnit(unit)
	r.exec.DisableUnit(unit)
	r.exec.RemoveAll(systemdUnitPath(unit))
	r.exec.DaemonReload()

	if err := r.exec.RemoveAppDirs(id, opts.KeepData); err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	if _, err := r.exec.DelAppUser(appSystemUser(id)); err != nil {
		return platform.OperationResult{}, prepareFailed(err)
	}
	// 基座服务资源与 dataDir 同属「应用数据」：keepData=true 一并保留，
	// 仅 keepData=false 清理；清理失败按既有 handler 的 log-and-continue
	// 语义忽略（返回值为 []error，不影响卸载结果）。
	if !opts.KeepData && r.deprovisionBase != nil {
		_ = r.deprovisionBase(id)
	}
	return platform.OperationResult{State: platform.StateRemoved}, nil
}

// Upgrade 不依赖 handle：镜像 upgradeApp 的「备份旧程序目录 → 替换 →
// 重启 → healthz 复核」，失败自动回滚并按 prepare_failed 返回。
func (r *NativeSystemdRuntime) Upgrade(_ context.Context, current platform.PreparedRuntime, next platform.AuthorizedApplication) (platform.UpgradeResult, error) {
	r.dropHandle(current.RuntimeID)
	id, unit, port, _, err := nativeSystemdTarget(current.App)
	if err != nil {
		return platform.UpgradeResult{}, prepareFailed(err)
	}
	if r.exec == nil || r.unpack == nil || r.secretFor == nil {
		return platform.UpgradeResult{}, prepareFailed(errors.New("native runtime dependency missing"))
	}
	nextPkg, err := r.loadVerifiedPackage(next.Spec)
	if err != nil {
		return platform.UpgradeResult{}, prepareFailed(err)
	}
	secret, err := r.secretFor(id)
	if err != nil {
		return platform.UpgradeResult{}, prepareFailed(err)
	}

	username := appSystemUser(id)
	programDir := appProgramDir(id)
	dataDir := appDataDir(id)
	backupDir := programDir + fmt.Sprintf(".bak-%d-%s", time.Now().Unix(), randomSuffix())

	if err := r.exec.Rename(programDir, backupDir); err != nil {
		return platform.UpgradeResult{}, prepareFailed(err)
	}

	rollback := func(cause error) (platform.UpgradeResult, error) {
		r.exec.StopUnit(unit)
		r.exec.RemoveAll(programDir)
		r.exec.Rename(backupDir, programDir)
		r.exec.RestartUnit(unit)
		return platform.UpgradeResult{}, prepareFailed(cause)
	}

	// ProvisionAppDirs 幂等：旧程序目录已挪到 backupDir，这里重建新程序目录。
	if err := r.exec.ProvisionAppDirs(id); err != nil {
		return rollback(err)
	}
	if err := writeAppFiles(r.exec, programDir, nextPkg.Files); err != nil {
		return rollback(err)
	}
	if _, _, err := r.exec.LookupUser(username); err != nil {
		return rollback(err)
	}
	if err := r.prepareStorage(id, nextPkg.Manifest.Permissions); err != nil {
		return rollback(err)
	}
	if r.baseEnv == nil {
		return rollback(errors.New("base env is not configured"))
	}
	extraEnv, err := r.baseEnv(id, nextPkg.Manifest.Permissions)
	if err != nil {
		return rollback(err)
	}

	readWritePaths := append([]string{programDir, dataDir}, nextPkg.Manifest.Permissions.Storage...)
	unitContent := buildAppUnit(
		string(nextPkg.Files["unit.tpl"]),
		port, dataDir, secret, username, readWritePaths, extraEnv,
	)
	if err := r.exec.WriteUnitFile(unit, unitContent); err != nil {
		return rollback(err)
	}
	if err := markExecutables(programDir, unitContent); err != nil {
		return rollback(err)
	}
	if _, err := r.exec.DaemonReload(); err != nil {
		return rollback(err)
	}
	if _, err := r.exec.RestartUnit(unit); err != nil {
		return rollback(err)
	}

	timeout := r.upgradeHealthzTimeout
	if timeout <= 0 {
		timeout = upgradeHealthzTimeout
	}
	if err := waitHealthz(r.exec, port, nextPkg.Manifest.Healthz, timeout); err != nil {
		return rollback(err)
	}

	_ = r.exec.RemoveAll(backupDir)
	return platform.UpgradeResult{OperationResult: platform.OperationResult{State: platform.StateHealthy}}, nil
}
