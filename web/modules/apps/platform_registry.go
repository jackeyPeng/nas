package apps

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"nas-panel/modules/apps/platform"
)

// newPlatformRegistry 构造 6c 范围内就绪的 platform.Registry：注册
// managed-package Provider 与 native-systemd Runtime 并放行两者组合。
// 不注册 external-service——市场/外部登记的迁移留给后续 Task。
func newPlatformRegistry(dataDir string, exec Executor, db *sql.DB) (*platform.Registry, error) {
	if dataDir == "" || exec == nil || db == nil {
		return nil, errors.New("newPlatformRegistry: dataDir/exec/db 均不能为空")
	}
	r := platform.NewRegistry()
	if err := r.RegisterProvider(NewManagedPackageProvider(newStagedPackageLoader(dataDir))); err != nil {
		return nil, err
	}
	if err := r.RegisterRuntime(NewNativeSystemdRuntime(exec, newStagedTarballLoader(dataDir), installedSecretFor(db))); err != nil {
		return nil, err
	}
	if err := r.Allow(platform.ProviderManagedPackage, platform.RuntimeNativeSystemd); err != nil {
		return nil, err
	}
	return r, nil
}

// stagedSignaturePath 返回 staged 包 detached 签名的落盘路径，与
// stagedTarballPath 同目录：<dataDir>/tmp/apps/<id>.sig。
func stagedSignaturePath(dataDir, id string) string {
	return filepath.Join(appsTmpDir(dataDir), id+".sig")
}

// newStagedPackageLoader 返回一个按 reference（即 app id）读取 staged
// tarball + detached 签名的 loader，供 ManagedPackageProvider 使用。
// reference 必须先过 idPattern 校验再触盘，防止路径穿越。
func newStagedPackageLoader(dataDir string) func(reference string) (tarball, sig []byte, err error) {
	return func(reference string) ([]byte, []byte, error) {
		if !idPattern.MatchString(reference) {
			return nil, nil, fmt.Errorf("非法的应用 id: %q", reference)
		}
		tarball, err := os.ReadFile(stagedTarballPath(dataDir, reference))
		if err != nil {
			return nil, nil, fmt.Errorf("读取 staged 包失败: %w", err)
		}
		sig, err := os.ReadFile(stagedSignaturePath(dataDir, reference))
		if err != nil {
			return nil, nil, fmt.Errorf("读取 staged 签名失败: %w", err)
		}
		return tarball, sig, nil
	}
}

// newStagedTarballLoader 返回一个按 reference（即 app id）读取 staged
// tarball 的 loader，供 NativeSystemdRuntime 使用（Prepare/Upgrade 内
// 重新读取包内容）。reference 必须先过 idPattern 校验再触盘。
func newStagedTarballLoader(dataDir string) func(reference string) ([]byte, error) {
	return func(reference string) ([]byte, error) {
		if !idPattern.MatchString(reference) {
			return nil, fmt.Errorf("非法的应用 id: %q", reference)
		}
		tarball, err := os.ReadFile(stagedTarballPath(dataDir, reference))
		if err != nil {
			return nil, fmt.Errorf("读取 staged 包失败: %w", err)
		}
		return tarball, nil
	}
}

// installedSecretFor 返回一个按应用 id 查询已安装台账密钥的函数，供
// NativeSystemdRuntime.Upgrade 复用旧密钥（Task 9 SecretRef 落地后替换）。
func installedSecretFor(db *sql.DB) func(id string) (string, error) {
	return func(id string) (string, error) {
		app, err := getInstalledApp(db, id)
		if err != nil {
			return "", fmt.Errorf("查询已安装应用失败: %w", err)
		}
		if app == nil {
			return "", fmt.Errorf("未找到已安装应用: %q", id)
		}
		if app.Secret == "" {
			return "", fmt.Errorf("已安装应用缺少密钥: %q", id)
		}
		return app.Secret, nil
	}
}
