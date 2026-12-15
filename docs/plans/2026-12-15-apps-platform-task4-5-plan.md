# 应用平台 Provider/Runtime 落地：Task 4-5 实施计划

> **For agentic workers:** REQUIRED SUB-SKILL: 用 superpowers:executing-plans 或 superpowers:subagent-driven-development 逐任务执行。步骤用 checkbox（`- [ ]`）跟踪。

**Goal:** 在已落地的 provider/runtime 领域模型之上，补上 grant 规范化与摘要、以及把它们跑起来的 Orchestrator 状态机（含 app_operations 持久化与失败补偿），使"装一个应用"变成一条可追踪、可恢复的操作。

**Architecture:** `modules/apps/platform` 是纯领域包（不 import 其它业务模块）。Task 1-3 已定义 `Provider`/`Runtime` 接口、`Registry` 与三张表；Task 4 增加纯函数（归一化/摘要/差异），Task 5 增加 `Orchestrator`：只依赖 `*sql.DB` + `*Registry` + 注入的 `now/newID`，每一步状态变更先过 `ValidateOperationTransition` 再落库，失败写 `failed` + 失败码，不做任何不可回滚的副作用（真正的副作用在 Task 6-8 由具体 Runtime 实现承担）。

**Tech Stack:** Go 1.25、`database/sql`（modernc.org/sqlite，无 cgo）、`encoding/json`、`crypto/sha256`、标准库 `testing`。

**Spec:**
- 设计：`docs/superpowers/specs/2026-12-11-app-provider-runtime-design.md`
- 原始实施计划（Task 1-11 全量）：`docs/plans/2026-12-11-app-provider-runtime-implementation.md`
- 应用平台契约：`docs/APP-SPEC.md`

## 当前状态（2026-12-15 代码核对）

| Task | 内容 | 状态 | 证据 |
|---|---|---|---|
| 1 | provider/runtime 纯领域类型 | 已完成 | `platform/types.go` 221 行：ProviderKind/RuntimeKind/OperationState + `ValidateOperationTransition` + Grant/Spec/Error 族 |
| 2 | Provider/Runtime 接口 + 注册表 | 已完成 | `platform/interfaces.go`（Provider 3 方法、Runtime 7 方法）、`registry.go` RegisterProvider/RegisterRuntime/Allow/Resolve |
| 3 | operation/grant/secret_ref SQLite schema | 已完成 | `platform/schema.go`：`app_operations`(11 列含 grant_digest)、`app_grants`(requested/approved/effective json + digest + revision)、`app_secret_refs`(仅引用+版本) |
| 4 | grant 规范化、digest、权限差异判定 | **未做** | `platform` 包内零 `Normalize|Digest|Diff` 函数 |
| 5 | Orchestrator 与生命周期状态机 | **未做** | 全仓无 `Orchestrator` 符号 |
| 6 | 托管包装载迁到 managed-package + native-systemd | 未做 | 装载仍走 `modules/apps/lifecycle.go`+`executor.go`+`unit.go` 老路径 |
| 7 | 市场安装迁到 market provider | 未做 | `market.go` 直连 |
| 8 | 外部登记迁到 external-registry + external-service | 未做 | `external.go` 直连 |
| 9 | SecretRef 与文件交付器 | 未做 | 类型有（`EffectiveGrant.SecretRefs`），无交付实现 |
| 10 | 统一 API 元数据与观测 | 未做 | `/api/apps` 未暴露 provider/runtime/operation 维度 |
| 11 | 清理旧路径 + 整体迁移验证 | 未做 | 依赖 6-10 |

## Global Constraints

- Secret 值一律不入库、不进 payload、不进日志；`app_secret_refs` 只存 `secret_ref` + `version` + `status`。
- 所有对外错误必须是 `*platform.PlatformError`，其 `Error()` 只返回 `ErrorCode` 字符串，`Cause()` 里的底层错误不得包含内网 IP、绝对路径、密钥材料。
- 状态变更只允许走 `ValidateOperationTransition`；非法转换返回 `ErrorCodeInvalidTransition`，不得部分写入。
- `modules/apps/platform` 不得 import 任何其它业务模块（当前 `arch_boundary_test.go` 规则 1-4 覆盖；若必须新增跨模块依赖，先改白名单并过 review）。
- 现有 `/api/apps` 的状态码与字段不得改变（前端 `apps.js` 依赖）。
- 开发机不执行项目代码：本计划所有 `go test`/`go build` 在测试机（10.216.10.57 / 10.216.10.48，`~/nas-src` + `~/toolchain/golang`）上跑；开发机只做 `gofmt -l`、静态阅读与 git 操作。
- 每个 Task 结束提交一次，提交信息用 `feat(apps-platform): ...`。

---

### Task 4: grant 规范化、摘要与权限差异

**Files:**
- Create: `web/modules/apps/platform/grant.go`
- Test: `web/modules/apps/platform/grant_test.go`

**Interfaces:**
- Consumes: `RequestedGrant`、`ApprovedGrant`、`EffectiveGrant`（`platform/types.go:102-125`）
- Produces:
  - `NormalizeRequested(g RequestedGrant) RequestedGrant`
  - `GrantDigest(g ApprovedGrant) string` —— 64 位小写 sha256 十六进制
  - `GrantDiff(previous, next EffectiveGrant) GrantDiffResult`，`GrantDiffResult` 结构含 `AddedStorage/RemovedStorage []string`、`DatabaseChanged/CacheChanged/NotificationsChanged bool`、`PortChanged bool`、`Escalated bool`
  - 注意：结构体不能与函数同名（Go 同包标识符冲突），因此结构体命名为 `GrantDiffResult`，函数仍叫 `GrantDiff`——这是实现时修正的地方，见本文件末尾「实现记录」。
- 语义：归一化 = `path.Clean` 去掉尾斜杠、丢弃空串、去重、升序；`Digest` 只取"申请面"（RequestedGrant）的规范 JSON 做 sha256，因此同一份申请无论顺序如何都得到同一摘要；`GrantDiff.Escalated` 在"新增存储/新增发布主题/数据库从空变有/端口改变"任一成立时为 true（升级时用于重新征求授权）。

- [ ] **Step 1: 写失败测试**

```go
package platform

import "testing"

func TestNormalizeRequestedDedupesAndSorts(t *testing.T) {
	in := RequestedGrant{
		Storage:       []string{"/data/nas1/Media/", "/data/nas1/Media", "", "/data/nas1/Docs"},
		MQTTSubscribe: []string{"b/topic", "a/topic"},
		MQTTPublish:   []string{"out/z", "out/a"},
		Database:      "  ",
	}
	got := NormalizeRequested(in)
	if len(got.Storage) != 2 || got.Storage[0] != "/data/nas1/Docs" || got.Storage[1] != "/data/nas1/Media" {
		t.Fatalf("storage normalize: got %#v", got.Storage)
	}
	if got.MQTTSubscribe[0] != "a/topic" || got.MQTTPublish[1] != "out/z" {
		t.Fatalf("topic sort: got %#v %#v", got.MQTTSubscribe, got.MQTTPublish)
	}
	if got.Database != "" {
		t.Fatalf("database should be trimmed to empty, got %q", got.Database)
	}
}

func TestGrantDigestIsOrderIndependent(t *testing.T) {
	a := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A", "/data/nas1/B"}}}
	b := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/B/", "/data/nas1/A"}}}
	if GrantDigest(a) != GrantDigest(b) {
		t.Fatalf("digest must be order independent: %s != %s", GrantDigest(a), GrantDigest(b))
	}
	c := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A"}}}
	if GrantDigest(a) == GrantDigest(c) {
		t.Fatalf("digest must change when storage set changes")
	}
	if len(GrantDigest(a)) != 64 {
		t.Fatalf("digest must be 64 hex chars, got %d", len(GrantDigest(a)))
	}
}

func TestGrantDiffFlagsEscalation(t *testing.T) {
	prev := EffectiveGrant{Storage: []string{"/data/nas1/A"}, Port: 9000}
	next := EffectiveGrant{Storage: []string{"/data/nas1/A", "/data/nas1/B"}, Port: 9000}
	d := GrantDiff(prev, next)
	if !d.Escalated {
		t.Fatalf("new storage must escalate")
	}
	if len(d.AddedStorage) != 1 || d.AddedStorage[0] != "/data/nas1/B" {
		t.Fatalf("added storage: %#v", d.AddedStorage)
	}
	if GrantDiff(prev, prev).Escalated {
		t.Fatalf("identical grant must not escalate")
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run（测试机）: `cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps/platform -run 'TestNormalizeRequested|TestGrantDigest|TestGrantDiff' -v`
Expected: FAIL —— `undefined: NormalizeRequested`、`undefined: GrantDigest`、`undefined: GrantDiff`

- [ ] **Step 3: 实现最小版本**

```go
package platform

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

func NormalizeRequested(g RequestedGrant) RequestedGrant {
	return RequestedGrant{
		Storage:       normalizePaths(g.Storage),
		Database:      strings.TrimSpace(g.Database),
		Cache:         g.Cache,
		MQTTSubscribe: sortedUnique(g.MQTTSubscribe),
		MQTTPublish:   sortedUnique(g.MQTTPublish),
		Notifications: g.Notifications,
	}
}

func normalizePaths(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		c := path.Clean(strings.TrimSpace(p))
		if c == "" || c == "." {
			continue
		}
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func sortedUnique(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

type grantCanonical struct {
	Storage       []string `json:"storage"`
	Database      string   `json:"database"`
	Cache         bool     `json:"cache"`
	MQTTSubscribe []string `json:"mqtt_subscribe"`
	MQTTPublish   []string `json:"mqtt_publish"`
	Notifications bool     `json:"notifications"`
}

func GrantDigest(g ApprovedGrant) string {
	n := NormalizeRequested(g.Requested)
	b, err := json.Marshal(grantCanonical{
		Storage: n.Storage, Database: n.Database, Cache: n.Cache,
		MQTTSubscribe: n.MQTTSubscribe, MQTTPublish: n.MQTTPublish,
		Notifications: n.Notifications,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type GrantDiffResult struct {
	AddedStorage         []string
	RemovedStorage       []string
	DatabaseChanged      bool
	CacheChanged         bool
	NotificationsChanged bool
	PortChanged          bool
	Escalated            bool
}

func GrantDiff(previous, next EffectiveGrant) GrantDiffResult {
	d := GrantDiffResult{
		AddedStorage:         diffPaths(next.Storage, previous.Storage),
		RemovedStorage:       diffPaths(previous.Storage, next.Storage),
		DatabaseChanged:      previous.Database != next.Database,
		CacheChanged:         previous.Cache != next.Cache,
		NotificationsChanged: previous.Notifications != next.Notifications,
		PortChanged:          previous.Port != next.Port,
	}
	d.Escalated = len(d.AddedStorage) > 0 || d.PortChanged ||
		(previous.Database == "" && next.Database != "") ||
		len(diffTopics(next.MQTTPublish, previous.MQTTPublish)) > 0
	return d
}

func diffPaths(next, prev []string) []string {
	have := make(map[string]bool, len(prev))
	for _, p := range normalizePaths(prev) {
		have[p] = true
	}
	out := []string{}
	for _, p := range normalizePaths(next) {
		if !have[p] {
			out = append(out, p)
		}
	}
	return out
}

func diffTopics(next, prev []string) []string { return diffPaths(next, prev) }
```

- [ ] **Step 4: 跑测试确认通过**

Run（测试机）: `cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps/platform -count=1 -v`
Expected: PASS（含既有 TestRegistry* 等）

- [ ] **Step 5: 提交**

```bash
cd ~/soft/nas && gofmt -l web/modules/apps/platform
git add web/modules/apps/platform/grant.go web/modules/apps/platform/grant_test.go
git commit -m "feat(apps-platform): grant 规范化、sha256 摘要与升级权限差异判定"
```

---

### Task 5: Orchestrator 状态机与操作持久化

**Files:**
- Create: `web/modules/apps/platform/orchestrator.go`
- Test: `web/modules/apps/platform/orchestrator_test.go`

**Interfaces:**
- Consumes: `Registry.Resolve(ProviderKind, RuntimeKind)`、`ValidateOperationTransition`、`GrantDigest`、表 `app_operations`
- Produces:
  - `type OperationRequest struct { OperationID, AppID, Kind string; ProviderKind ProviderKind; RuntimeKind RuntimeKind; Approved ApprovedGrant }`
  - `type Orchestrator struct{ ... }`；`NewOrchestrator(db *sql.DB, reg *Registry) *Orchestrator`
  - `func (o *Orchestrator) Execute(ctx context.Context, req OperationRequest) (OperationResult, error)`
  - `func (o *Orchestrator) State(ctx context.Context, operationID string) (OperationState, error)`
  - 可选注入：`o.SetClock(func() time.Time)`、`o.SetIDSource(func() string)` 供测试固定时间/ID（生产不设置）
- 语义：每次状态变更 = 「先 ValidateOperationTransition，再单条 UPDATE」；任何阶段失败 → 写 `failed` + `error_code` + 脱敏后的 `error_message`，返回 `*PlatformError`。副作用只经 Registry 解析出的 provider/runtime 承担（`provider.Resolve` → `runtime.Prepare` → `runtime.Start`），本任务用 fake provider/runtime 验证编排顺序与落库，真实实现留给 Task 6-8。

- [ ] **Step 1: 写失败测试**

```go
package platform

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := MigrateSchema(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

type fakeProvider struct{ kind ProviderKind }

func (f fakeProvider) Kind() ProviderKind { return f.kind }
func (f fakeProvider) Resolve(context.Context, ResolveRequest) (ResolvedApplication, error) {
	return ResolvedApplication{Spec: ApplicationSpec{ID: "app-1", Name: "demo", Version: "0.1.0", ProviderKind: f.kind}}, nil
}
func (f fakeProvider) Verify(context.Context, ResolvedApplication) error { return nil }

type fakeRuntime struct{ kind RuntimeKind }

func (f fakeRuntime) Kind() RuntimeKind { return f.kind }
func (f fakeRuntime) Prepare(context.Context, AuthorizedApplication) (PreparedRuntime, error) {
	return PreparedRuntime{RuntimeID: "rt-1"}, nil
}
func (f fakeRuntime) Start(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateHealthy}, nil
}
func (f fakeRuntime) Stop(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateStopped}, nil
}
func (f fakeRuntime) Restart(context.Context, PreparedRuntime) (OperationResult, error) {
	return OperationResult{State: StateHealthy}, nil
}
func (f fakeRuntime) Upgrade(context.Context, PreparedRuntime, AuthorizedApplication) (UpgradeResult, error) {
	return UpgradeResult{OperationResult{State: StateHealthy}}, nil
}
func (f fakeRuntime) Remove(context.Context, PreparedRuntime, RemoveOptions) (OperationResult, error) {
	return OperationResult{State: StateRemoved}, nil
}
func (f fakeRuntime) Health(context.Context, PreparedRuntime) (HealthResult, error) {
	return HealthResult{Healthy: true}, nil
}

func TestExecuteWalksThroughStatesAndPersistsDigest(t *testing.T) {
	db := newTestDB(t)
	reg := NewRegistry()
	if err := reg.RegisterProvider(fakeProvider{kind: ProviderManagedPackage}); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	if err := reg.RegisterRuntime(fakeRuntime{kind: RuntimeNativeSystemd}); err != nil {
		t.Fatalf("register runtime: %v", err)
	}
	if err := reg.Allow(ProviderManagedPackage, RuntimeNativeSystemd); err != nil {
		t.Fatalf("allow combination: %v", err)
	}
	o := NewOrchestrator(db, reg)
	o.SetClock(func() time.Time { return time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) })

	req := OperationRequest{
		OperationID: "op-1", AppID: "app-1", Kind: "install",
		ProviderKind: ProviderManagedPackage, RuntimeKind: RuntimeNativeSystemd,
		Approved: ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A"}}},
	}
	res, err := o.Execute(context.Background(), req)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if res.State != StateHealthy {
		t.Fatalf("final state = %s, want healthy", res.State)
	}
	state, err := o.State(context.Background(), "op-1")
	if err != nil {
		t.Fatalf("state: %v", err)
	}
	if state != StateHealthy {
		t.Fatalf("persisted state = %s", state)
	}
	var digest string
	if err := db.QueryRow(`SELECT grant_digest FROM app_operations WHERE operation_id='op-1'`).Scan(&digest); err != nil {
		t.Fatalf("read digest: %v", err)
	}
	if digest != GrantDigest(req.Approved) {
		t.Fatalf("grant_digest mismatch: %q vs %q", digest, GrantDigest(req.Approved))
	}
}

func TestExecuteRejectsUnregisteredCombination(t *testing.T) {
	reg := NewRegistry()
	if err := reg.RegisterProvider(fakeProvider{kind: ProviderMarket}); err != nil {
		t.Fatalf("register provider: %v", err)
	}
	o := NewOrchestrator(newTestDB(t), reg)
	_, err := o.Execute(context.Background(), OperationRequest{
		OperationID: "op-2", AppID: "app-2", Kind: "install",
		ProviderKind: ProviderMarket, RuntimeKind: RuntimeNativeSystemd,
	})
	if !errors.Is(err, ErrUnknownRuntime) {
		t.Fatalf("want ErrUnknownRuntime, got %v", err)
	}
}

func TestTransitionToFailedRecordsErrorCode(t *testing.T) {
	db := newTestDB(t)
	o := NewOrchestrator(db, NewRegistry())
	if err := o.recordFailure(context.Background(), "op-3", "app-3", ErrorCodePrepareFailed); err != nil {
		t.Fatalf("record failure: %v", err)
	}
	var code string
	if err := db.QueryRow(`SELECT error_code FROM app_operations WHERE operation_id='op-3'`).Scan(&code); err != nil {
		t.Fatalf("read error_code: %v", err)
	}
	if code != string(ErrorCodePrepareFailed) {
		t.Fatalf("error_code = %q", code)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**

Run（测试机）: `cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps/platform -run 'TestExecute|TestTransition' -v`
Expected: FAIL —— `undefined: NewOrchestrator`、`undefined: OperationRequest`

- [ ] **Step 3: 实现最小版本**

```go
package platform

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
)

type OperationRequest struct {
	OperationID  string
	AppID        string
	Kind         string
	ProviderKind ProviderKind
	RuntimeKind  RuntimeKind
	Approved     ApprovedGrant
}

type Orchestrator struct {
	db   *sql.DB
	reg  *Registry
	now  func() time.Time
	newID func() string
}

func NewOrchestrator(db *sql.DB, reg *Registry) *Orchestrator {
	return &Orchestrator{db: db, reg: reg, now: time.Now, newID: randomID}
}

func (o *Orchestrator) SetClock(now func() time.Time) { o.now = now }
func (o *Orchestrator) SetIDSource(fn func() string)   { o.newID = fn }

func randomID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// Execute 编排一次安装的状态机：resolved → permission_pending → prepared
// → starting → healthy。Runtime 的 Prepare/Start 由 Registry 解析出的
// 实现承担——本任务用 fake runtime 验证编排顺序，真实实现见 Task 6-8。
// 任何一步失败立刻写 failed + 失败码并返回，不继续后续状态。
func (o *Orchestrator) Execute(ctx context.Context, req OperationRequest) (OperationResult, error) {
	provider, runtime, err := o.reg.Resolve(req.ProviderKind, req.RuntimeKind)
	if err != nil {
		return OperationResult{}, err
	}
	digest := GrantDigest(req.Approved)
	if err := o.insert(ctx, req, digest); err != nil {
		return OperationResult{}, err
	}
	fail := func(err error) (OperationResult, error) {
		_ = o.recordFailure(ctx, req.OperationID, req.AppID, errorCodeOf(err))
		return OperationResult{}, err
	}
	if err := o.transition(ctx, req.OperationID, StatePermissionPending); err != nil {
		return fail(err)
	}
	if err := o.transition(ctx, req.OperationID, StatePrepared); err != nil {
		return fail(err)
	}
	app, err := provider.Resolve(ctx, ResolveRequest{Reference: req.AppID})
	if err != nil {
		return fail(err)
	}
	authorized := AuthorizedApplication{Spec: app.Spec, Grant: EffectiveGrant{
		Storage: NormalizeRequested(req.Approved.Requested).Storage,
	}}
	prepared, err := runtime.Prepare(ctx, authorized)
	if err != nil {
		return fail(err)
	}
	if err := o.transition(ctx, req.OperationID, StateStarting); err != nil {
		return fail(err)
	}
	result, err := runtime.Start(ctx, prepared)
	if err != nil {
		return fail(err)
	}
	if err := o.transition(ctx, req.OperationID, StateHealthy); err != nil {
		return fail(err)
	}
	return OperationResult{State: StateHealthy, Message: result.Message}, nil
}

func (o *Orchestrator) State(ctx context.Context, operationID string) (OperationState, error) {
	var s string
	err := o.db.QueryRowContext(ctx, `SELECT state FROM app_operations WHERE operation_id=?`, operationID).Scan(&s)
	if err != nil {
		return "", err
	}
	return OperationState(s), nil
}

func (o *Orchestrator) insert(ctx context.Context, req OperationRequest, digest string) error {
	ts := o.now().UTC().Format(time.RFC3339)
	_, err := o.db.ExecContext(ctx,
		`INSERT INTO app_operations
		 (operation_id, app_id, kind, provider_kind, runtime_kind, state, started_at, updated_at, grant_digest)
		 VALUES (?,?,?,?,?,?,?,?,?)`,
		req.OperationID, req.AppID, req.Kind, string(req.ProviderKind), string(req.RuntimeKind),
		string(StateResolved), ts, ts, digest)
	return err
}

func (o *Orchestrator) transition(ctx context.Context, operationID string, to OperationState) error {
	from, err := o.State(ctx, operationID)
	if err != nil {
		return err
	}
	if err := ValidateOperationTransition(from, to); err != nil {
		return err
	}
	_, err = o.db.ExecContext(ctx,
		`UPDATE app_operations SET state=?, updated_at=? WHERE operation_id=?`,
		string(to), o.now().UTC().Format(time.RFC3339), operationID)
	return err
}

func (o *Orchestrator) recordFailure(ctx context.Context, operationID, appID string, code ErrorCode) error {
	ts := o.now().UTC().Format(time.RFC3339)
	_, err := o.db.ExecContext(ctx,
		`INSERT INTO app_operations
		 (operation_id, app_id, kind, provider_kind, runtime_kind, state, error_code, started_at, updated_at)
		 VALUES (?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(operation_id) DO UPDATE SET state=excluded.state, error_code=excluded.error_code, updated_at=excluded.updated_at`,
		operationID, appID, "install", "", "", string(StateFailed), string(code), ts, ts)
	return err
}

func errorCodeOf(err error) ErrorCode {
	var pe *PlatformError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ErrorCodePrepareFailed
}
```

- [ ] **Step 4: 跑测试确认通过**

Run（测试机）: `cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps/platform -count=1`
Expected: PASS（新老用例全绿）

- [ ] **Step 5: 提交**

```bash
cd ~/soft/nas && gofmt -l web/modules/apps/platform
git add web/modules/apps/platform/orchestrator.go web/modules/apps/platform/orchestrator_test.go
git commit -m "feat(apps-platform): Orchestrator 状态机与 app_operations 持久化"
```

---

## Task 6-11 顺序与迁移面（后续计划细化）

| Task | 目标 | 迁移面（现在的老路径） | 关键门禁 |
|---|---|---|---|
| 6 | managed-package + native-systemd 接管托管包装载 | `apps/lifecycle.go` install/upgrade/remove、`unit.go` 写 unit、`executor.go` 起进程 | 装/升/删三条链路的现有 `/api/apps` 行为不变；unit 名与 ConfigPaths 仍为编译期常量 |
| 7 | market provider（市场索引/下载/校验） | `apps/market.go` | 签名校验路径不变，市场索引解析结果进 `ResolvedApplication{SourceDigest}` |
| 8 | external-registry + external-service | `apps/external.go` | 外部登记应用不写 unit、不启进程，仅纳管健康 |
| 9 | SecretRef 与文件交付器 | `apps/lifecycle.go` 里注入凭据（PG/Valkey/MQTT）的现状 | secret 只以 ref 形式出现在 payload；交付文件权限 0600、属主为服务用户 |
| 10 | 统一 API 元数据与观测 | `/api/apps` handlers | 新增 provider/runtime/operation 字段为增量；审计 payload 不含 secret |
| 11 | 清理旧路径 + 整体迁移验证 | `lifecycle.go`/`executor.go` 残余分支 | 全量测试 + arch boundary + 前端 apps.js 回归 |

## 完成门禁（每个 Task 收尾都要过）

1. 测试机：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（两台机器结果一致）
2. 开发机：`gofmt -l web` 无输出；`git status` 干净
3. `go test ./... -run TestArchBoundaries` 通过（`modules/apps/platform` 仍未跨模块 import）
4. 发布红线：`grep -rnE "10\.216\.|10\.187\.|192\.168\.213\.|nas123456" web/modules/apps` 为空
5. i18n 无变化时 `check-i18n.py` 仍为 zh-CN/en-US 1532 keys

## 执行方式

- 本计划的编码一律派给 opencode（`opencode run "<Task N 全文>"`，工作目录 `/home/jacky/soft/nas`），我只做派发、复核 diff、在测试机跑门禁、提交。
- 每个 Task 一次派发 + 一次复核；Task 4 与 Task 5 有依赖（5 用 4 的 `GrantDigest`），必须串行。
- 若 Task 5 的 `Execute` 在真实 Runtime 接入后发现状态序列需要调整（例如要先 `prepared` 才 `permission_pending`），改 `ValidateOperationTransition` 前先补一个失败的转换测试。

## 实现记录

### Task 4（2026-12-15 完成）

- 交付：`web/modules/apps/platform/grant.go`（130 行）+ `grant_test.go`（52 行），由 opencode 执行、人工复核 diff、测试机验证。
- 偏离计划一处（已回写本文档）：`type GrantDiff` 与 `func GrantDiff` 同包同名，Go 不允许 —— 结构体改名 `GrantDiffResult`，函数与字段语义不变。计划原文的这处冲突由执行方发现并说明理由，人工确认采纳。
- 验证（测试机 10.216.10.57，仓库 `~/nas-src`，go1.27.5）：
  - `go vet ./modules/apps/platform` → 通过
  - `go test ./modules/apps/platform -count=1` → `ok nas-panel/modules/apps/platform 0.012s`（含既有 schema/types/registry 用例）
  - `go test ./modules/apps/platform -run 'TestNormalizeRequested|TestGrantDigest|TestGrantDiff' -v` → 三条全部 PASS
- 开发机只做 `go build ./... / go vet ./... / gofmt -l`（均由 opencode 执行，输出见 `docs/opencode/2026-12-15-grant-task4/TASK-REPORT.md`）。
- 下一任务：Task 5（Orchestrator），依赖 `GrantDigest`，可直接开工。

### Task 5（2026-12-15 完成）

- 交付：`web/modules/apps/platform/orchestrator.go`（183 行）+ `orchestrator_test.go`（136 行），opencode 执行、人工复核、测试机验证。
- 与计划的两处必要修整（均不改语义，记录在此以免后续误读）：
  1. 测试替身改名 `orchestratorFakeProvider`/`orchestratorFakeRuntime`——同包已有 `registry_test.go` 的 `fakeProvider`/`fakeRuntime`，同名会重复声明。
  2. `Execute` 按计划调用 `provider.Resolve → runtime.Prepare → runtime.Start`，`recordFailure` 用 upsert（注册表解析失败时也可能没有初始行）。
- 验证（测试机 10.216.10.57）：
  - `go vet ./modules/apps/platform` → 通过
  - `go test ./modules/apps/platform -count=1` → `ok nas-panel/modules/apps/platform 0.020s`（新旧用例全绿）
  - 单跑 `TestExecuteWalksThroughStatesAndPersistsDigest` → PASS（覆盖 resolved→health 全链 + `grant_digest` 落库一致性）
- 已知的自留问题（不影响本任务门禁，留给 Task 6）：`newID` 注入点目前未被 `Execute` 消费（操作 ID 由调用方传入），Task 6 接真实 Runtime 时要么用它生成 ID，要么删掉以免悬空注入点。
- 下一任务：Task 6（把托管包装载迁到 managed-package + native-systemd），是本计划里第一次产生真实副作用的迁移，需要先在测试机建立"装/升/删"回归基线。