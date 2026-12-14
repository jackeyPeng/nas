# market-upload.py 发布审查问题修复 — 设计

> 状态：待人工确认后执行。不提交、不访问真实网络、不读取/生成正式私钥。

## 背景与问题

`scripts/market-upload.py` 此前一轮改动（工作区未提交状态）加入了开发公钥
拒绝、上传读回校验、覆盖保护、"并发检测"，但安全审查发现四处仍不达标：

1. **信任锚绑定缺失**：`--pubkey` 只拒绝"等于开发公钥"，任何其它合法
   ed25519 公钥都会被接受——相当于谁都能自带一对 key 发布"看起来正式"的
   市场包，脚本本身不绑定到唯一的正式信任锚。
2. **manifest/tarball 校验弱于核心**：脚本只检查"存在 `<root>/manifest.json`
   且 `root` 是两段路径"，没有强制 basename 必须是 `<id>-<version>.tar.gz`、
   没有"恰好一个 manifest.json"、没有拒绝未知字段、根目录比较不够严格。
   核心 `web/modules/apps/package.go` 的 `UnpackAppPackage` + `manifest.go`
   的 `ParseManifest` 已有更严格的基准实现。
3. **覆盖非不可变**：`--allow-overwrite` 原地 `put_object` 覆盖同一个
   `apps/<id>/<version>/<basename>` key，旧内容被物理覆盖，无法区分"这个
   key 曾经是另一份内容"，也无法安全回滚。
4. **"并发检测"不是 CAS**：步骤 5 只重读整份索引后比较**目标 app 的那一个
   version 条目**是否变化，不代表整份索引的 CAS；如果并发写入改的是**另一个**
   app/version 的条目，这次比较不会发现，仍可能产生"读-改-写"丢失更新。
   注释/文档也没有说清楚这一点，读者可能误以为这就是 CAS。

## 目标 / 非目标

**目标**：
- `--pubkey` 必须与唯一、显式配置的正式信任锚逐字节一致，任意其它合法
  公钥（包括攻击者自己生成的）一律拒绝。
- tarball/manifest 校验达到（至少等价于）核心 `UnpackAppPackage` 的基本
  约束：basename 格式、单一根目录、恰好一个 manifest.json、未知字段拒绝、
  路径穿越防护。
- 发布产生的资源对象不可变：同内容/同版本号的覆盖发布不改变已存在对象的
  字节，`--allow-overwrite` 只改变索引引用指向哪个对象。
- 并发发布要么被真正串行化（锁），要么在无法做到 CAS 时安全拒绝；不得在
  文档/代码里把"局部 entry 比较"包装成"CAS"。

**非目标**：
- 不实现真正的分布式锁服务；用 S3 对象模拟的"发布锁"只解决"手工单操作员
  工具，同一时刻只有一个发布在跑"这个问题，不是通用分布式系统设计。
- 不改 Go 侧 `web/modules/apps/`、`web/modules/filemgmt/`、
  `web/modules/diskmgmt/`。
- 不生成/读取/打印任何正式私钥；测试全部用运行时随机生成的 ed25519 密钥对
  和 fake S3，不联网。

## 约束

- 只改 `scripts/market-upload.py`、`scripts/market_upload_test.py`、
  `docs/APP-SPEC.md`，以及必要时 `scripts/release.sh`/`RELEASE.md` 等发布
  文档（若信任锚来源涉及它们）。
- 不提交（`git commit`）。
- 验证命令：
  - `python3 -W error::ResourceWarning scripts/market_upload_test.py -v`
  - `cd web && GOSUMDB=off go test ./modules/apps`
  - `git diff --check`

## 方案对比

### 需求1：--trusted-pubkey 信任锚绑定

| 方案 | 说明 | 取舍 |
|---|---|---|
| **A. 复用 `~/.hermes/.env` 的 `APP_TRUSTED_PUBKEY`（推荐）** | `scripts/release.sh` 已经从同一文件读取同名变量去注入 Go 二进制的 `TrustedPublicKeyB64`（§1.1）。脚本新增 `--trusted-pubkey` 可选覆盖项，缺省从该 env 读取；`--pubkey` 必须与它逐字节相等（base64 解码后比较原始字节，避免编码表示差异）。 | 与现有构建发布链路共用同一份"谁是正式信任锚"的事实来源，不新增配置面；`--trusted-pubkey` 命令行覆盖项保留给离线测试注入，不依赖真实文件。 |
| B. 新建独立配置文件 | 单独一个 `scripts/market-trust.json` 之类。 | 多一份需要人工保持同步的配置，容易和 Go 侧信任锚"各说各话"，没有实际收益。 |

**选 A**：新增 `--trusted-pubkey`（可选，base64），缺省从
`~/.hermes/.env` 的 `APP_TRUSTED_PUBKEY` 读取（与 `load_env()` 现有机制
一致，缺失即报错，不回退、不允许跳过）。运行时校验：

1. `--trusted-pubkey`/env 值本身必须是合法 32 字节 ed25519 公钥 base64，
   否则直接 `AbortUpload`（fail-closed，呼应核心 `resolveTrustedPublicKey`
   的"未配置或非法即拒绝"语义）。
2. `--pubkey` 解码后的原始字节必须与信任锚字节**完全相等**；不等则
   `AbortUpload`，报错信息包含"与信任锚不一致"而不仅仅是"是开发公钥"。
3. 开发公钥拒绝检查保留（即便信任锚检查已经能覆盖这个 case，开发公钥≠
   信任锚也会被步骤 2 拒绝），但报错信息优先给"开发公钥"这一更具体的原因
   （现有测试已断言这一点，继续满足）。
4. 测试新增：合法但错误的公钥（既不是开发公钥，也不是信任锚，是测试里
   随机生成的第三枚 key）必须被拒绝，且错误信息指向"与信任锚不一致"。

### 需求2：tarball/manifest 校验对齐核心基准

在已读入内存的 `data` 字节上（不重新打开文件，避免 TOCTOU），用
`tarfile.open(fileobj=io.BytesIO(data))` 解析，规则对齐
`web/modules/apps/package.go` 的 `UnpackAppPackage`：

- basename 必须严格匹配 `<id>-<version>.tar.gz`（`--id` 与文件名解析出的
  version）；当前实现用 `split("-")[-1]` 推断 version 比较粗糙（app id 里
  本身可能含 `-`），改为用正则 `^(?P<id>[a-z0-9-]{2,24})-(?P<version>\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?)\.tar\.gz$`
  一次性解析并与 `--id` 交叉校验，而不是先宽松切分再在别处比较。
- tar 内条目：拒绝绝对路径、`..` 片段、符号链接/硬链接/非常规文件；根目录
  必须单一且与 basename 推出的 `<id>-<version>` 一致；**恰好一个**
  `manifest.json`（直属根目录下，不是子目录），出现第二个直接拒绝（当前
  实现找到第一个就 `break`，不会发现"多 manifest"异常）。
- manifest.json 内容：用 `json.load` 配合"未知字段拒绝"——Python
  `json` 没有 Go `DisallowUnknownFields` 的内建等价物，手写一份最小必需
  字段白名单（与 `docs/APP-SPEC.md` §2 字段一致）+ 未知 key 即拒绝的校验
  函数，不需要完整复刻 Go 端全部语义校验（端口范围/权限枚举等核心会在
  安装时再校验一次），但至少要能拦住"多余字段"、"缺 id/version"。
- 这些规则作为 `validate_tarball_layout(data, expected_id) -> manifest dict`
  一个函数，替换现有 `read_manifest_from_tarball`（原函数按路径再次打开
  文件，新函数直接吃字节）。

### 需求3：不可变对象 key

| 方案 | 说明 | 取舍 |
|---|---|---|
| **A. key 内嵌内容 sha256（推荐）** | `apps/<id>/<version>/<sha256>/<basename>`（tarball 与 sig 各自用 tarball 的 sha256，sig 文件名不变但放在同一 sha256 目录下，保证一次发布的 tarball+sig 成对不可拆分引用）。相同内容 → 相同 key，自然去重；`--allow-overwrite` 发新内容 → 新 sha256 → 新 key，旧 key/旧对象永远不被 touch。索引条目的 `tarball`/`sig` URL 直接指向这个新 key。 | 和"发布物的 sha256 已经是索引字段"的现状天然契合（索引本来就要记 sha256），实现改动小；key 可能略长但不影响面板下载逻辑（URL 整体替换）。 |
| B. 发布 nonce 后缀 | `apps/<id>/<version>/<nonce>/<basename>`，nonce 用时间戳或随机数。 | 内容相同也会产生不同 key，无法去重；且"内容是否真的变了"这个事实不会体现在 key 里，排障时不如 sha256 直观。 |

**选 A**。改动点：
- `put_and_verify_readback` 调用处的 key 从
  `apps/{id}/{version}/{basename}` 改为
  `apps/{id}/{version}/{sha256}/{basename}`（tarball 和 sig 各自用
  **tarball 的 sha256**，保证两者分到同一目录，便于人工核对一次发布的
  产物对）。
- 索引 entry 的 `tarball`/`sig` URL 用新 key 拼。
- 覆盖同版本时：先计算新 tarball 的 sha256 → 得到新 key → 全新对象 put；
  旧对象（旧 sha256 对应的 key）不做任何操作，永久保留在 bucket 里（成本
  可接受，手工发布频率低；清理是另一个问题，不在本次范围）。
- 测试新增：`--allow-overwrite` 覆盖后，断言旧 sha256 对应的旧 key 仍存在
  于 `s3.objects` 且内容未变（不可变性的直接证据），新 key 是新对象，索引
  指向新 key。

### 需求4：并发发布保护——锁而不是伪 CAS

| 方案 | 说明 | 取舍 |
|---|---|---|
| **A. 发布锁对象（推荐）** | 用一个固定 key（`apps/.lock`）模拟"若存在则失败"的创建型写入：`FakeS3`/真实 S3 都没有原生 `If-None-Match` 可用（boto3 对 R2 的条件写支持不保证），所以锁本身也要在"检测到已存在就直接拒绝"这件事上诚实——`acquire_lock`：先 `get_object(LOCK_KEY)`，存在且未过期（记录时间戳，超过一个保守 TTL 如 10 分钟视为陈旧锁、允许强制处理）则 `AbortUpload`；不存在则 `put_object` 写入本次发布的标识（含时间戳），**写入后立即回读确认内容是自己刚写的**（防止两个进程几乎同时各自判断"不存在"后都写入——用回读 + 内容比较代替真正的原子 CAS，仍有极小概率的竞态窗口，但比"完全没有锁"强得多，且诚实标注这一限制），发布流程全程持有，finally 释放（`s3.delete_object` 或覆盖写回空状态）。真正 R2/S3 若支持条件写（`If-Match`/`If-None-Match`），封装一个 `_try_acquire_lock_conditional` 优先尝试，失败/不支持时回退到上面的"写入+回读确认"策略，并在日志里明确标注用的是哪种模式。 | 把"互斥"做成显式、独立的机制，不再把"检测目标 entry 是否被改"包装成 CAS；文档和代码注释统一改口径：这是"发布锁，非真正原子 CAS"。离线测试可以直接用 FakeS3 模拟"锁已被占用"（预置 `apps/.lock` 对象）与"锁获取后再次获取失败"两种场景。 |
| B. 不新增锁，只澄清现状不是 CAS | 保留步骤5的"重读整份索引比较目标 entry"，但去掉"乐观并发检查"这种误导性说法，文档里明确写"只检测目标 app/version 条目的变化，不能发现对其它 app/version 的并发写入导致的丢失更新；如需强保证，发布应全程串行执行（人工保证或锁）"。 | 改动更小，但没有真正解决"保护不到其它条目"的问题，只是说清楚局限——不满足任务要求"若无法 CAS 就实现发布锁或安全拒绝并发"的硬性要求（任务明确要求要有锁或安全拒绝，不能停在"说清楚局限"这一步）。 |

**选 A**：新增发布锁，整个 `run()` 在读索引之前获取锁，索引写完/或任何
`AbortUpload` 路径之后释放（`try/finally`），覆盖：
- 锁已被占用 → `AbortUpload`，不产生任何上传副作用（锁检查发生在验签/
  manifest 校验之后、读索引之前——即便拿不到锁，前面的本地校验仍先跑完，
  这样失败信息更友好；也可以选择在最前面检查，二者皆可，选择"验签/本地
  校验在先"是因为这些是本地纯计算、不触网，没必要因为锁的问题推迟暴露
  格式问题）。
- 正常发布：开始前获取锁，索引写完后释放；用 `try/finally` 保证
  `AbortUpload`（比如读回校验失败）也会释放锁，不留"锁泄漏"死锁。
- 索引层面的"重读整份索引比较目标 entry"检查保留作为锁失效时的兜底/双重
  保险，但注释与文档改口径为"配合发布锁的辅助检测，不是独立的 CAS 机制"。
- 测试新增：
  - 发布开始前锁已被占用（模拟另一进程在发布）→ 立即拒绝，不产生任何
    `put_object` 副作用。
  - 正常发布结束后锁被释放（下一次调用可以正常拿到锁）。
  - 发布中途失败（如读回校验不一致）→ 断言锁最终被释放（不留死锁），
    用 `finally` 保证。

## 文档更新

`docs/APP-SPEC.md`：
- §1.1 补充一句：市场发布脚本（`scripts/market-upload.py`）的
  `--pubkey` 必须与同一信任锚（`APP_TRUSTED_PUBKEY`/`--trusted-pubkey`）
  逐字节一致，拒绝任何其它合法公钥，呼应核心 `resolveTrustedPublicKey`
  的 fail-closed 语义——信任锚在"构建注入"和"发布校验"两处必须是同一枚
  公钥。
- §7（市场索引）补充：资源对象 key 不可变（含内容 sha256），
  `--allow-overwrite` 只改变索引引用、不改变已存在对象；并发发布由
  `apps/.lock` 发布锁串行化（非真正分布式 CAS，手工单操作员工具的务实
  折衷），并发下第二个发布会被直接拒绝而不是产生"悄悄覆盖"。
- §1.2 迁移说明：若有现成对象是旧 key 格式（不含 sha256 目录层）发布的，
  本次改动不回填旧对象的 key，新发布一律用新格式；旧对象与旧索引条目
  继续可用（不强制重新发布），只是以后的发布/覆盖都走新不可变 key 方案。

## 测试计划（market_upload_test.py 新增/调整）

1. `TestTrustedPubkeyBinding`
   - `--pubkey` 等于随机生成的"合法但不是信任锚"的第三方公钥 → 拒绝，
     报错含"与信任锚不一致"；无上传副作用。
   - `--pubkey` 等于信任锚本身，签名也用对应私钥签 → 通过（复用现有
     happy path 结构，signer 私钥对应"信任锚"而不是任意 self.priv）。
   - 缺省 `--trusted-pubkey` 且 env 没有 `APP_TRUSTED_PUBKEY` → 拒绝
     （fail-closed）。
   - `--trusted-pubkey` 本身格式非法（非 base64/长度不对）→ 拒绝。
2. `TestManifestLayoutHardening`
   - tarball 内两个 `manifest.json`（根目录下 + 子目录下，或两个不同根）
     → 拒绝。
   - 根目录与 `<id>-<version>` 不一致 → 拒绝。
   - basename 不是 `<id>-<version>.tar.gz`（如多一段、缺版本号）→ 拒绝。
   - manifest.json 含未知字段 → 拒绝。
3. `TestImmutableObjects`
   - `--allow-overwrite` 覆盖后旧 sha256 对应对象字节不变、新对象是新
     key，索引指向新 key。
4. `TestPublishLock`
   - 锁已占用 → 立即拒绝，无副作用。
   - 正常发布后锁释放，后续发布可正常进行。
   - 发布中途失败（读回校验不一致）→ 断言锁最终释放。

现有测试（开发公钥拒绝、读回校验、既有覆盖保护、既有"并发修改"检测、
既有签名/manifest 一致性校验）保留，按新 key 格式/新必填参数
（`--trusted-pubkey`）调整 `base_argv`。

## 验证命令（完成后运行并报告真实结果）

```bash
python3 -W error::ResourceWarning scripts/market_upload_test.py -v
cd web && GOSUMDB=off go test ./modules/apps
git diff --check
```
