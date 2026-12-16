package apps

import (
	"context"

	"nas-panel/modules/apps/platform"
)

// ManagedPackageProvider 实现 platform.Provider：把一份已 staged 的应用包
// 源（tarball+sig）解析为 platform.ResolvedApplication。load 由调用方注入，
// 负责从 staging 区取出 tarball 与签名；verify/unpack 默认分别指向
// verifyAppSignatureTrusted/UnpackAppPackage，测试时可替换为桩实现。
type ManagedPackageProvider struct {
	load   func(reference string) (tarball, sig []byte, err error)
	verify func(tarball, sig []byte) error
	unpack func(tarball []byte) (*AppPackage, error)
}

// NewManagedPackageProvider 构造生产态 ManagedPackageProvider：验签走
// verifyAppSignatureTrusted（唯一信任锚解析点），解包走 UnpackAppPackage。
func NewManagedPackageProvider(load func(reference string) (tarball, sig []byte, err error)) *ManagedPackageProvider {
	return &ManagedPackageProvider{
		load:   load,
		verify: verifyAppSignatureTrusted,
		unpack: UnpackAppPackage,
	}
}

func (p *ManagedPackageProvider) Kind() platform.ProviderKind {
	return platform.ProviderManagedPackage
}

// Resolve 依次执行 load → verify → unpack；任一步失败都归一化为
// *platform.PlatformError{Code: ErrorCodePrepareFailed}，不把底层错误文本
// 透出给调用方（Error() 只返回裸 code）。
func (p *ManagedPackageProvider) Resolve(_ context.Context, req platform.ResolveRequest) (platform.ResolvedApplication, error) {
	tarball, sig, err := p.load(req.Reference)
	if err != nil {
		return platform.ResolvedApplication{}, platform.NewError(platform.ErrorCodePrepareFailed, err)
	}
	if err := p.verify(tarball, sig); err != nil {
		return platform.ResolvedApplication{}, platform.NewError(platform.ErrorCodePrepareFailed, err)
	}
	pkg, err := p.unpack(tarball)
	if err != nil {
		return platform.ResolvedApplication{}, platform.NewError(platform.ErrorCodePrepareFailed, err)
	}
	return platform.ResolvedApplication{Spec: applicationSpecFromManifest(pkg.Manifest, sha256Hex(tarball), req.Reference)}, nil
}

// Verify 是接口要求的一次显式复核点；签名与包布局已在 Resolve 内校验过，
// 这里不重复做（重复验签不会增加安全性，只会让同一份错误出现两条路径）。
func (p *ManagedPackageProvider) Verify(_ context.Context, _ platform.ResolvedApplication) error {
	return nil
}

// applicationSpecFromManifest 把 Manifest 映射为 platform.ApplicationSpec。
// UnitTemplate/UnitName 留空：unit 的命名与渲染属于 native-systemd Runtime
// 的职责，这里复制一份会立刻产生两套 unit 生成逻辑。RuntimeKind 固定为
// platform.RuntimeNativeSystemd——托管包的运行方式由装载形态决定，不由
// manifest 声明。
func applicationSpecFromManifest(m *Manifest, sourceDigest, reference string) platform.ApplicationSpec {
	perms := make([]string, 0, len(m.Permissions.Storage)+4+len(m.Permissions.MQTT.Sub)+len(m.Permissions.MQTT.Pub))
	for _, s := range m.Permissions.Storage {
		perms = append(perms, "storage:"+s)
	}
	if m.Permissions.DB != "" {
		perms = append(perms, "db:"+m.Permissions.DB)
	}
	if m.Permissions.Cache {
		perms = append(perms, "cache")
	}
	for _, t := range m.Permissions.MQTT.Sub {
		perms = append(perms, "mqtt:sub:"+t)
	}
	for _, t := range m.Permissions.MQTT.Pub {
		perms = append(perms, "mqtt:pub:"+t)
	}
	if m.Permissions.Notifications {
		perms = append(perms, "notifications")
	}
	return platform.ApplicationSpec{
		ID:                   m.ID,
		Name:                 m.Name,
		Version:              m.Version,
		SpecVersion:          m.Spec,
		ProviderKind:         platform.ProviderManagedPackage,
		RuntimeKind:          platform.RuntimeNativeSystemd,
		Entry:                m.Entry,
		Healthz:              m.Healthz,
		RequestedPort:        m.Port,
		RequestedPermissions: perms,
		RequestedResources:   append([]string(nil), m.Permissions.Storage...),
		SourceDigest:         sourceDigest,
		SourceReference:      reference,
	}
}
