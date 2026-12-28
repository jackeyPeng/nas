# downloader（下载中心）

一句话说明：磁力/HTTP 直链/种子下载应用，基于 aria2 作为下载引擎，零第三方
Go 依赖的单二进制托管进程 + 自绘轻量前端，下载完成的文件直接落共享文件夹，
SMB 可见可读写。

## 给用户：安装前必读

**务必先在「存储管理」建好共享文件夹 `downloads`（路径 `/data/nas1/downloads`），
再安装本应用。** 安装时核心会检测该路径是否命中已声明的共享文件夹并据此做
ACL 授权；如果没有预先建好这个共享文件夹，下载目录会退化为应用私有目录，
文件虽然仍会下载成功，但**在 SMB/网络共享里看不到**。

## 给用户：功能

- **添加任务**：磁力链接（`magnet:...`）、HTTP/HTTPS 直链、`.torrent` 文件
  上传。
- **任务列表**：按「进行中 / 等待中 / 已停止」分组查看，展示进度、下载/
  上传速度、ETA、连接数、做种数、比率。
- **任务控制**：单个任务暂停 / 继续 / 删除（进行中/等待中任务强制删除，
  已停止任务清除记录）；批量「全部暂停」「全部继续」「清空已停止」。
- **全局限速**：下载/上传速度上限（KiB/s，0 表示不限）。
- **时段限速**：可设定每日限速时段（支持跨午夜），时段内使用独立的下载/上传
  上限。
- **做种策略**：比率上限 / 时长上限，作用于新建任务的默认选项（已有任务
  不受影响）。
- 下载目录固定为 `/data/nas1/downloads`；任务状态（session）落在应用数据
  目录，重启应用后已有任务自动续传。

## 给用户：使用步骤

1. 存储管理里建共享文件夹 `downloads`（路径 `/data/nas1/downloads`）。
2. 应用中心安装「下载中心」。
3. 打开应用，顶部「添加任务」输入磁力链接/直链地址，或选择 `.torrent`
   文件上传。
4. 在任务列表里查看进度、暂停/继续/删除；在「设置」里调整限速与做种策略。

## 给开发者：架构

```
main.go        入口：读环境变量、装配 settings/aria2/api、监听、优雅关闭
settings.go    settings.json 读写 + 限速/做种选项换算
aria2.go       内嵌 aria2c 提取、aria2.conf 生成、子进程监管、JSON-RPC 客户端
api.go         SSO 验签中间件 + REST handlers（业务全走这里）
ui.go          内嵌单页前端的静态资源服务
assets/ui/     内嵌单页前端（HTML/CSS/JS 全内联，无第三方 CDN）
```

数据分两处落盘（严格对应 manifest 权限声明）：

- **storage**（`/data/nas1/downloads`，manifest `permissions.storage` 声明）：
  下载完成/下载中的文件本体，由 aria2c 直接写入。
- **dataDir**（`DATA_DIR` 环境变量，manifest `dataDir: true`）：
  - `aria2c`：运行时从 Go 二进制内嵌内容提取出的静态可执行文件（0700）。
  - `aria2.conf`：每次启动生成（0600）。
  - `aria2-secret`：随机 32 位 hex 的 RPC 密钥，安装后首次启动生成一次
    （0600），绝不出现在任何 HTTP 响应/日志/前端资源里。
  - `aria2.session` / `aria2.log`：aria2 自身的会话续传文件与日志。
  - `settings.json`：限速与做种策略（0600）。

## 给开发者：aria2c 二进制获取

`assets/aria2c` 不随本仓库提交（14MB 二进制，`.gitignore` 已排除），构建
前需要按目标架构执行脚本。该文件会被目标架构的二进制覆盖，不应提交：

```bash
cd examples/downloader
bash fetch-aria2.sh
```

该脚本固定下载 URL 并做 sha256 强校验：

- 来源：[abcfy2/aria2-static-build release 1.37.0](https://github.com/abcfy2/aria2-static-build/releases/tag/1.37.0)
  （`aria2-x86_64-linux-musl_static.zip`，musl 静态构建，无共享库依赖）
- 压缩包 sha256：`e0a09b12ef67f35f8a8e4fdddbec851d235b7c31da549d0578bff459032b499a`
- aria2 本体 1.37.0 源码（**GPL-2.0-or-later**）：
   [aria2/aria2 release-1.37.0](https://github.com/aria2/aria2/releases/tag/release-1.37.0)

### 多架构打包

默认参数为 `amd64`；为 arm64 目标包先下载对应的 aria2c，再交叉编译打包：

```bash
bash examples/downloader/fetch-aria2.sh arm64
GOARCH=arm64 bash scripts/mkapp.sh examples/downloader <出包路径> --dev-key
```

`aarch64` 可作为 `arm64` 的别名。amd64 产物已经过真机验收；arm64 产物目前
仅完成 ELF 架构检查，仍需在 arm64 真机完成运行验收。

本应用以独立可执行文件的形式在运行时 `exec` 该二进制（Go 代码在提取后用
`os/exec` 启动子进程，不链接、不静态编译进同一进程），与本应用自身的 Go
代码属于聚合分发（mere aggregation），不触发 GPL 的派生作品条款；但仍在
此处明示许可证与源码获取方式，并建议分发者一并提供本脚本或等价的源码
获取路径。

## 给开发者：aria2 子进程管理

- Go 进程在启动时把内嵌的 aria2c 字节提取到 `DATA_DIR/aria2c`（已存在且
  大小+sha256 一致则跳过重写），用 `127.0.0.1` 临时端口 + 随机生成的
  `rpc-secret` 启动子进程，浏览器永远访问不到 aria2 的 RPC 端口。
- Go 对外只提供 REST API（`/api/...` 与 `/apps/downloader/api/...` 双
  前缀），内部把需要的 JSON-RPC 方法映射过去。
- 子进程优雅停止：先转发 `SIGTERM`，等待至多 10 秒后 `Kill`；子进程意外
  退出后 3 秒退避自动重启。

## 本地调试

```bash
cd examples/downloader
bash fetch-aria2.sh   # 首次构建前拉取 aria2c
mkdir -p /tmp/downloader-storage /tmp/downloader-data
STORAGE_DIR=/tmp/downloader-storage DATA_DIR=/tmp/downloader-data PORT=8093 go run .
```

## 测试

```bash
cd examples/downloader
GOSUMDB=off go build ./...
GOSUMDB=off go vet ./...
gofmt -l .
```

单测覆盖 settings 读写往返/非法值拒绝/选项换算、aria2.conf 生成内容、
内嵌二进制提取（含 sha 不符重写场景）、JSON-RPC 客户端（`httptest` 伪造
服务端）、SSO 验签四种场景、REST handler 的参数校验与错误分支。

## 打包发布

```bash
bash scripts/mkapp.sh examples/downloader out/downloader-1.0.0.tar.gz --dev-key
```
