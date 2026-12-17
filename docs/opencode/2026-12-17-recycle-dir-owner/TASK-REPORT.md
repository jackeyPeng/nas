# 任务报告：回收站嵌套目录祖先链归属修复

日期：2026-12-17
范围 commit 基线：HEAD `0340308`（`mkdirRecycleDir` 逻辑来自 `24b6719`）

## 背景复述

全新安装的池根 `/data/nas1` 为 `root:root 0755`，面板以 `fm` 运行。删除嵌套路径
（如 `public/acc/deep.txt`）时，`MoveToRecycle` 的 `os.MkdirAll` 被拒，走 sudo
回退 `mkdir -p .../.recycle/fm/public/acc`；旧实现只对叶子目录 `acc` 做
`chmod 700` + `chown fm:fm`，父目录 `.recycle`、`.recycle/fm`、
`.recycle/fm/public` 仍为 `root:root 0755`。合并式恢复把文件移回原位能成功，
但 `mergeTreeRestore` 清理空源目录 `os.Remove(src)` 时，`fm` 对 `root` 属主的
父目录无写权限，EACCES，留下空目录并报"合并恢复完成子项但清理源目录失败"。

## 改动文件

只修改了两个文件，未触碰其它文件：

- `web/modules/filemgmt/export.go`
- `web/modules/filemgmt/export_test.go`

未改动 `diskmgmt/recycle.go`、`scripts/setup.sh`、`go.mod`、`go.sum`。

## 语义落点

### 1. 新增 `recycleActorRoot(dir string) string`（export.go）

- 用 `string(filepath.Separator) + ".recycle" + string(filepath.Separator)`
  作为 marker，在 `dir` 中定位 `/.recycle/<actor>` 这一段。
- 找到后截取 marker 后的下一段作为 `actor`，拼回
  `<marker 前缀> + marker + actor`，即 `<share|池根>/.recycle/<actor>`。
- 找不到 marker（理论上不会发生，防御性兜底）时原样返回 `dir`，使调用方
  的祖先链循环退化为只处理 `dir` 自身，行为与修复前等价。
- `dir` 恰为 `.recycle/<actor>` 本身时，idx 对应那段，截出的 actor 段就是
  紧跟 marker 的唯一剩余段，拼接结果等于 `dir` 自身（原样返回）。

### 2. `mkdirRecycleDir(dir, actor)` 改造（export.go）

- **正常路径不变**：`os.MkdirAll(dir, 0700)` 成功即直接返回，零 sudo 调用。
  （未改动这一行代码本身，只在权限回退分支内扩展逻辑。）
- 权限回退分支：
  1. `sudoExecFn("mkdir", "-p", dir)` 不变，失败即返回
     `创建回收站目录失败: %s: %w`。
  2. mkdir 成功后，计算 `base := recycleActorRoot(dir)`，用
     `for cur := dir; ; cur = filepath.Dir(cur) { ...; if cur == base { break } }`
     从 `dir` 向上直到并包含 `base`（即 `.recycle/<admin>`）的每一级，依次：
     - `sudoExecFn("chmod", "700", cur)`，失败返回
       `设置回收站目录权限失败: %s: %w`（与旧实现错误文案一致）。
     - `sudoExecFn("chown", actor+":"+actor, cur)`，失败返回
       `设置回收站目录属主失败: %s: %w`（与旧实现错误文案一致）。
  3. 循环在 `cur == base` 时 `break`，绝不会继续上探到 `.recycle` 根、
     共享目录（`public`）或池根本身——这几层目录的属主/权限保持不变，
     不同 actor 的回收站子树互不影响，也不会误改共享目录本身的所有权。
  4. 不递归处理回收站内已存在的文件/子目录——只处理"承载它们的目录骨架"
     （dir 到 base 的这条链路），被回收内容自身的属主不受影响。
- 更新了函数上方注释：解释为何要把 `.recycle/<admin>` 到 `dir` 的整条
  祖先链一并归 actor（否则合并恢复清理空源目录时 EACCES、留空目录），
  以及安全边界（循环止于 `recycleActorRoot(dir)`，不碰 `.recycle` 根/
  共享/池根）。
- sudoers 白名单已放行 `/bin/chmod * /data/*` 与 `/bin/chown *:* /data/*`
  （对照 export.go 顶部既有注释），祖先链上每一级路径都落在
  `/data/<pool>/...` 形状内，无需新增白名单；未改 `scripts/setup.sh`。

### 3. 测试改动（export_test.go）

- **逐条核对后结论：现有用例无需改动调用序列断言。** 原因：
  - `makeUnwritableParent` 产生的 `dir`（形如 `locked/admin/sub`）不含
    `.recycle` 段，`recycleActorRoot` 对其原样返回 `dir` 本身，循环只跑
    一次——与修复前的单层 chmod/chown 行为完全一致。受影响用例：
    `TestMkdirRecycleDirPermissionDeniedFallsBackToSudo`、
    `TestMkdirRecycleDirSudoMkdirFailurePropagates`、
    `TestMkdirRecycleDirSudoChmodFailurePropagates`（均已逐条重新验证，
    未作改动）。
  - `TestMoveToRecycleFallsBackToSudoWhenShareUnwritable` 中
    `dir = sharePath/.recycle/alice`，恰好等于 `recycleActorRoot(dir)`，
    循环同样只跑一次；且该用例的断言本就是宽松的"是否出现过某条调用"
    （`sawMkdir`/`sawMv`），未对 chmod/chown 做精确断言，无需改动。
  - `TestMkdirRecycleDirSuccessDoesNotCallSudo`、
    `TestMkdirRecycleDirNonPermissionErrorDoesNotFallBack`、
    `renameIntoRecycle` 相关用例均不涉及 `mkdirRecycleDir` 的祖先链分支，
    无需改动。
- **新增 `TestRecycleActorRoot`**：三个子用例（`t.Run` 表驱动）：
  1. 嵌套路径 `.../.recycle/fm/public/acc` → 返回 `.../.recycle/fm`。
  2. `dir` 恰为 `.../.recycle/fm` → 返回自身。
  3. 路径不含 `.recycle` 段（`locked/admin/sub`）→ 原样返回 `dir`。
- **新增 `TestMkdirRecycleDirChownsAncestorChain`**：
  - 构造 `<tmp>/share/.recycle/alice/public/acc`，把 `.recycle` 根 chmod
    0500（无写位）制造 EACCES，强制走 sudo 回退（沿用既有测试"造阻塞"
    手法，对照 `makeUnwritableParent`/
    `TestMoveToRecycleFallsBackToSudoWhenShareUnwritable` 的模式：sudo
    seam 内在"特权操作执行期间"临时放宽权限真正落盘 mkdir，验证完调用
    形状后立即还原）。
  - 断言 sudo 调用形状严格为：
    `mkdir -p <dir>`，随后 `acc`→`public`→`alice` 三级分别
    `chmod 700 <p>` + `chown alice:alice <p>`（共 1+6=7 次调用，逐条按
    序比对）。
  - 额外断言：调用序列中**不得**出现对 `.../share/.recycle` 本身或
    `<tmp>/share` 的 `chmod`/`chown`（用 `notWant` 列表逐条扫描否定）。

## 命令原样输出

```
$ cd /home/jacky/soft/nas/web && go build ./...
EXIT:0
(无输出)

$ go vet ./...
EXIT:0
(无输出)

$ gofmt -l modules/filemgmt
EXIT:0
(无输出，表示两个改动文件均已是 gofmt 标准格式)
```

实际执行记录（合并一次性跑的三条，输出与退出码一致）：

```
--- build ---
EXIT:0
--- vet ---
EXIT:0
--- gofmt -l modules/filemgmt ---
EXIT:0
```

`git status --porcelain` 确认仅以下两文件被修改（加上本报告新建）：

```
 M web/modules/filemgmt/export.go
 M web/modules/filemgmt/export_test.go
```

## 未执行项（按约束）

- 未执行 `go test`（约束禁止）。
- 未执行任何 `.sh` 脚本或 `sudo` 命令。
- 未读写仓库根 `/home/jacky/soft/nas` 之外的路径。
- 未改动 `go.mod`/`go.sum`、`diskmgmt/recycle.go`、`scripts/setup.sh`。

## 与说明的偏离

无偏离。`recycleActorRoot` 签名、marker 拼法、`mkdirRecycleDir` 正常路径
零 sudo 调用的保持、祖先链循环写法（`for cur := dir; ; cur = filepath.Dir(cur) { ...; if cur == base { break } }`）、
错误文案（`设置回收站目录权限失败`/`设置回收站目录属主失败`，语义同现有）、
不递归 chown 回收站内已有文件、两个新增测试用例的覆盖点，均按任务描述
逐条落实。
