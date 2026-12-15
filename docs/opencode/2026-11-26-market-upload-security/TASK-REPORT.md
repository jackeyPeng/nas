# TASK-REPORT：应用签名链正式/开发公钥隔离 + market-upload.py 发布安全加固

## 范围

本轮只touch 应用签名链相关文件：`web/modules/apps/{sign,lifecycle}*.go`、
`scripts/{mkapp,release}.sh`、`scripts/market-upload.py`、`docs/APP-SPEC.md`
及对应测试。明确不动 `web/modules/filemgmt/`、`web/modules/diskmgmt/`
（这两处已有不相关的未提交改动，本轮全程未碰）。未提交，未访问任何远程
网络/服务，未读取/生成/打印任何正式私钥。

## 现状核查结论：Go 侧签名链（本轮未修改）

进入本轮时，`web/modules/apps/sign.go`、`sign_test.go`、`lifecycle.go`、
`lifecycle_test.go` 以及 `scripts/release.sh`、`scripts/mkapp.sh`、
`docs/APP-SPEC.md`、`examples/nas-photos/README.md` 已经是正确实现，逐项核对：

- `resolveTrustedPublicKey()`：fail-closed，未配置 `TrustedPublicKeyB64`（或
  长度非法）直接报错，绝不回退到开发公钥。
- `DevPublicKeyB64` 仅用于文档/拒绝判断场景，代码里未出现把它当作验签默认值
  的路径。
- `testTrustedPublicKeyOverride` 是仅测试可写的包级变量，生产路径不读它以外
  的任何可变全局状态来决定信任锚。
- `scripts/release.sh` 通过 `-ldflags` 把 `APP_TRUSTED_PUBKEY` 注入
  `TrustedPublicKeyB64`，未设置时给出明确警告（不是静默回退）。
- `scripts/mkapp.sh` 要求显式传 `--dev-key` 或正式 `key-dir`，没有隐式默认值。
- `docs/APP-SPEC.md` §1.1/§1.2 已记录信任锚机制与旧面板/开发签名包的兼容说明。

这部分判定为已满足任务要求，本轮未作任何改动。

## 本轮改动：`scripts/market-upload.py`

重写发布脚本，新增/强化以下行为（详细设计见文件头注释）：

1. **拒绝开发公钥**：`reject_dev_pubkey()` 在验签之前执行，`--pubkey` 字节级
   等于入仓开发公钥（`web/modules/apps/sign.go` 的 `DevPublicKeyB64`，硬编码
   为脚本内常量 `DEV_PUBLIC_KEY_B64`）即中止，不产生任何上传副作用。即便
   签名本身无效也会先报"开发公钥"而不是"签名无效"，因为检查顺序在前。
2. **先上传后读回校验**：`put_and_verify_readback()`——每个对象 `put_object`
   后立即 `get_object` 读回，sha256 比较，不一致或读回本身报错都中止且不写
   索引，已上传对象也不会被索引引用。
3. **同版本默认拒绝覆盖**：`find_version_entry()` 判断 id+version 是否已在
   线上索引，已存在且未传 `--allow-overwrite` 直接中止；传了该 flag 才替换
   `versions` 数组里对应的那一条，不影响同应用其它版本或其它应用。
4. **写索引前的乐观并发检测**：步骤 5 重新读一次线上索引（不沿用步骤 2 的
   缓存），比较目标 id+version 条目是否与步骤 2 读到的一致；不一致（被并发
   发布抢先改写）则中止，不用本次基于旧索引算出的"合并结果"覆盖对方刚发布
   的内容。资源对象已上传，可安全重跑。
5. **可测试性重构**：主流程改为 `run(argv, s3_factory=make_s3_client,
   env_loader=load_env)`，`main()` 只是默认参数的薄封装，测试可注入假 S3/
   假环境变量，不碰真实网络。
6. 顺手修掉两处文件句柄资源泄漏（`open(...).read()` 未显式 close，改为
   `with open(...) as f`）——`ResourceWarning` 在加测试后暴露出来，一并修复。

## 新增测试：`scripts/market_upload_test.py`

纯 stdlib `unittest`（环境无 pytest），`FakeS3` 内存字典模拟 S3
`get_object`/`put_object`，不建立任何网络连接；测试用密钥全部是运行时随机
生成的 `Ed25519PrivateKey.generate()`，不以开发私钥作为隐式默认信任锚。

覆盖点（13 个测试，全部通过）：

- **happy path**：首次发布创建索引与对象；多应用发布不互相覆盖。
- **开发公钥拒绝**：用仓库内开发私钥（`web/modules/apps/testdata/devkey/
  dev.key`，已公开材料）签出*有效*签名，但 `--pubkey` 传开发公钥仍被拒绝，
  且无任何上传副作用；即便签名无效，报错原因也先指向"开发公钥"而非"签名
  无效"，验证检查顺序。（注：该私钥文件是 Go `ed25519.PrivateKey` 的 64
  字节格式即 32 字节 seed + 32 字节公钥，测试里只取前 32 字节 seed 喂给
  Python `cryptography` 库，且全程不打印/不输出这些字节，只用来签一个
  临时测试包。）
- **读回校验**：模拟读回内容被篡改/截断、模拟读回本身报错（连接中断）两种
  场景，均中止且不写索引。
- **覆盖保护**：同版本默认拒绝（索引与已上传对象保持原样）；显式
  `--allow-overwrite` 允许覆盖且只替换对应条目；覆盖不影响同应用其它版本
  或其它应用。
- **并发检测**：模拟"步骤 2 读索引之后、步骤 5 写索引之前"这段时间窗口内
  另一次发布抢先改写了线上索引，验证本次调用中止、不覆盖对方发布的内容，
  且已上传的资源对象不受影响（可安全重跑）。
- **既有校验维持**：签名无效、manifest id 不一致、索引读失败不能悄悄退化
  成空索引覆盖（权限错误等场景）。

运行方式：

```bash
python3 scripts/market_upload_test.py -v
```

## 验证结果

```
$ python3 -W error::ResourceWarning scripts/market_upload_test.py
Ran 13 tests in 0.033s
OK

$ cd web && GOSUMDB=off go vet ./...
(无输出，通过)

$ cd web && GOSUMDB=off go test ./... -count=1
ok  	nas-panel	...
ok  	nas-panel/modules/apps	...
（全部 25 个包 ok，与本轮无关的 diskmgmt/filemgmt 未改动，照常通过）

$ bash -n scripts/mkapp.sh scripts/release.sh
（语法检查通过）
```

## 安全自查

- 全程未读取、生成、打印任何正式私钥；唯一接触的私钥字节是仓库已公开的
  开发私钥文件，只用于签一次性测试用临时 tarball，从未出现在断言、日志、
  打印输出中（已用 grep 核实）。
- 未发起任何真实网络请求（S3/Cloudflare/Gitee 等），`FakeS3` 全内存操作。
- 未修改 `web/modules/filemgmt/`、`web/modules/diskmgmt/`（`git status` 核
  实这两处的改动是本轮开始前已存在的、与本任务无关的改动，未被触碰）。
- 未执行 `git commit`，所有改动保持未提交状态。

## 改动文件清单（本轮实际修改/新增）

- `scripts/market-upload.py`（修改）：开发公钥拒绝、上传读回校验、覆盖保护、
  并发检测、可测试性重构、文件句柄泄漏修复。
- `scripts/market_upload_test.py`（新增）：13 个离线回归测试，详见上文。

以下文件本轮**审查后确认已正确，未作修改**：
`web/modules/apps/sign.go`、`sign_test.go`、`lifecycle.go`、`lifecycle_test.go`、
`scripts/release.sh`、`scripts/mkapp.sh`、`docs/APP-SPEC.md`、
`examples/nas-photos/README.md`。
