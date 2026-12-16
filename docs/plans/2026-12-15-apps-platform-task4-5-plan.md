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
---

# Task 6 拆解与 6a 详细实施（2026-12-15 追加）

Task 6 的目标是"把现有托管包装载迁到 managed-package + native-systemd"，但一次性替换 `lifecycle.go` 的装/升/删会让真实副作用和状态机同时变更，回归面太大。因此拆成四片，每片单独可测、可回滚：

| 切片 | 内容 | 是否改变线上行为 |
|---|---|---|
| 6a | `managed-package` Provider 适配器：staged 源 → 验签 → 解包 → 映射 `platform.ApplicationSpec` | 否（只新增，不接线） |
| 6b | `native-systemd` Runtime 适配器：Prepare/Start/Stop/Remove 委托现有 `Executor` + unit 渲染 + `waitHealthz` | 否（只新增） |
| 6c | `InitApps` 里注册 provider/runtime + `Allow(managed-package, native-systemd)` | 否（注册表就绪，旧 handler 仍走老路径） |
| 6d | `handleInstall/handleUpgrade/handleAppDelete` 改调 `Orchestrator.Execute` | **是**——必须有 6a-6c 全绿 + 测试机装/升/删回归通过才做 |

**回归基线（2026-12-15 建立，两台测试机、master `4973404`）**：

| 机器 | go build | go vet | go test ./... -count=1 | ok 包数 | FAIL 包数 |
|---|---|---|---|---|---|
| 10.216.10.57 | 0 | 0 | 0 | 27 | 0 |
| 10.216.10.48 | 0 | 0 | 0 | 27 | 0 |

两台机器结果一致，全部 27 个测试包通过、无失败、无跳过。这同时说明 10.216.10.48 之前那条 `TestHandlePoolDeleteRejectsUnmatchedLivePool`（宿主存在真实纳管池导致 500 vs 409）已被 `5a31a88` 修好——6a-6d 的改动都应以这张基线为准做前后对比。

## Task 6a: managed-package Provider 适配器

**Files:**
- Create: `web/modules/apps/managed_package_provider.go`
- Test: `web/modules/apps/managed_package_provider_test.go`

**Interfaces:**
- Consumes: `platform.Provider`/`ResolvedApplication`/`ResolveRequest`/`ApplicationSpec`/`NewError`/`ErrorCodePrepareFailed`/`ProviderManagedPackage`/`RuntimeNativeSystemd`；`apps.Manifest`、`Permissions`、`AppPackage`、`verifyAppSignatureTrusted(tarball, sig []byte) error`、`UnpackAppPackage(tarball []byte) (*AppPackage, error)`
- Produces:
  - `type ManagedPackageProvider struct{ ... }`；`NewManagedPackageProvider(load func(reference string) (tarball, sig []byte, err error)) *ManagedPackageProvider`
  - `func (p *ManagedPackageProvider) Kind() platform.ProviderKind`
  - `func (p *ManagedPackageProvider) Resolve(ctx context.Context, req platform.ResolveRequest) (platform.ResolvedApplication, error)`
  - `func (p *ManagedPackageProvider) Verify(ctx context.Context, resolved platform.ResolvedApplication) error` —— 验签已在 `Resolve` 内完成，这里返回 nil（保留接口语义，不重复验）
  - `func applicationSpecFromManifest(m *Manifest, sourceDigest, reference string) platform.ApplicationSpec`
  - ~~`func sha256Hex(b []byte) string`~~ —— 包内 `market.go:32` 已有同签名同实现的 `sha256Hex`，直接复用，不重复定义（实现时发现，见下方实现记录）
- **边界**：`UnitTemplate`/`UnitName` 留空。unit 的命名与渲染属于 `native-systemd` Runtime（6b）的职责，在这里复制一份会立刻产生两套 unit 生成逻辑。`RuntimeKind` 固定填 `platform.RuntimeNativeSystemd`——托管包的运行方式由装载形态决定，不由 manifest 声明。

- [ ] **Step 1: 写失败测试**

```go
package apps

import (
	"context"
	"errors"
	"testing"

	"nas-panel/modules/apps/platform"
)

func fakeManifest() *Manifest {
	return &Manifest{
		ID: "demo", Name: "Demo", Version: "1.2.3", Spec: "0.1",
		Port: 9000, Entry: "app/main", Healthz: "/healthz",
		Permissions: Permissions{
			Storage: []string{"/data/nas1/Demo"},
			DB:      "pgsql",
			Cache:   true,
			MQTT:    MQTTPermission{Sub: []string{"in/t"}, Pub: []string{"out/t"}},
		},
	}
}

func newTestProvider(t *testing.T, m *Manifest) *ManagedPackageProvider {
	t.Helper()
	p := NewManagedPackageProvider(func(reference string) ([]byte, []byte, error) {
		if reference != "staged-1" {
			return nil, nil, errors.New("not staged")
		}
		return []byte("tarball-bytes"), []byte("sig"), nil
	})
	p.verify = func(tarball, sig []byte) error { return nil }
	p.unpack = func(tarball []byte) (*AppPackage, error) {
		return &AppPackage{Manifest: m, Tarball: tarball}, nil
	}
	return p
}

func TestManagedPackageProviderResolveMapsManifest(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	got, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "staged-1"})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	spec := got.Spec
	if spec.ID != "demo" || spec.Version != "1.2.3" || spec.SpecVersion != "0.1" {
		t.Fatalf("identity mapping: %#v", spec)
	}
	if spec.ProviderKind != platform.ProviderManagedPackage || spec.RuntimeKind != platform.RuntimeNativeSystemd {
		t.Fatalf("kinds: %s / %s", spec.ProviderKind, spec.RuntimeKind)
	}
	if spec.RequestedPort != 9000 || spec.Entry != "app/main" || spec.Healthz != "/healthz" {
		t.Fatalf("runtime fields: %#v", spec)
	}
	if spec.SourceDigest != sha256Hex([]byte("tarball-bytes")) {
		t.Fatalf("source digest: %s", spec.SourceDigest)
	}
	if spec.SourceReference != "staged-1" {
		t.Fatalf("source reference: %s", spec.SourceReference)
	}
	want := map[string]bool{
		"storage:/data/nas1/Demo": true, "db:pgsql": true, "cache": true,
		"mqtt:sub:in/t": true, "mqtt:pub:out/t": true,
	}
	for _, perm := range spec.RequestedPermissions {
		delete(want, perm)
	}
	if len(want) != 0 {
		t.Fatalf("missing permissions: %#v (got %#v)", want, spec.RequestedPermissions)
	}
	if spec.UnitTemplate != "" || spec.UnitName != "" {
		t.Fatalf("unit fields must stay empty at spec stage: %#v", spec)
	}
}

func TestManagedPackageProviderRejectsUntrustedSignature(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	p.verify = func(tarball, sig []byte) error { return errors.New("ed25519: bad signature from 10.1.2.3 /opt/nas/secret") }
	_, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "staged-1"})
	if !errors.Is(err, platform.ErrPrepareFailed) {
		t.Fatalf("want ErrPrepareFailed, got %v", err)
	}
	if string(platform.NewError(platform.ErrorCodePrepareFailed, nil).Error()) != err.Error() {
		t.Fatalf("error text must be the bare code, got %q", err.Error())
	}
}

func TestManagedPackageProviderFailsWhenSourceMissing(t *testing.T) {
	p := newTestProvider(t, fakeManifest())
	_, err := p.Resolve(context.Background(), platform.ResolveRequest{Reference: "not-staged"})
	if !errors.Is(err, platform.ErrPrepareFailed) {
		t.Fatalf("want ErrPrepareFailed, got %v", err)
	}
}
```

- [ ] **Step 2: 跑测试确认失败**（测试机）

`cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps -run 'TestManagedPackageProvider' -v`
Expected: FAIL —— `undefined: NewManagedPackageProvider`、`p.verify undefined`

- [ ] **Step 3: 实现最小版本**

```go
package apps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"nas-panel/modules/apps/platform"
)

type ManagedPackageProvider struct {
	load   func(reference string) (tarball, sig []byte, err error)
	verify func(tarball, sig []byte) error
	unpack func(tarball []byte) (*AppPackage, error)
}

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

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
```

- [ ] **Step 4: 跑测试确认通过**（测试机）

`cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go test ./modules/apps -count=1` → 期望全绿（含既有 manifest/package/unit 用例）

- [ ] **Step 5: 提交**

`git add web/modules/apps/managed_package_provider.go web/modules/apps/managed_package_provider_test.go && git commit -m "feat(apps-platform): 6a managed-package Provider 适配器（验签+解包→ApplicationSpec）"`

## 6a 完成判据

1. 测试机 `go test ./modules/apps -count=1` 全绿，新增 3 条用例 PASS
2. `go test ./... -run TestArchBoundaries` 通过（apps 未新增跨模块 import）
3. 未修改 `lifecycle.go`/`executor.go`/`unit.go`/`manifest.go`/`sign.go`/`package.go`（`git status` 只有两个新文件）
4. 发布红线 grep 为空

### 6a 实现记录（2026-12-15）

- 交付：`web/modules/apps/managed_package_provider.go`（108 行）+ `managed_package_provider_test.go`，opencode 执行、人工复核、测试机验证。
- 与计划的两处修整（语义不变）：
  1. 计划里要新增的 `sha256Hex` 与既有 `market.go:32` 的同名函数冲突（`go build` 报 `redeclared`）——删除新定义、复用既有的（实现逐字相同：sha256 后 hex.EncodeToString）。
  2. `ManagedPackageProvider` 的 `verify`/`unpack` 字段保留为可注入项（测试桩用），生产构造仍指向 `verifyAppSignatureTrusted` / `UnpackAppPackage`。
- 遵守边界：`UnitTemplate`/`UnitName` 留空，unit 命名与渲染留给 6b；`RuntimeKind` 固定 `RuntimeNativeSystemd`。
- 验证：
  - opencode 侧：`go build ./...` / `go vet ./...` / `gofmt -l web/modules/apps` 全部干净（输出见 `docs/opencode/2026-12-15-managed-package-6a/TASK-REPORT.md`）
  - 测试机 10.216.10.57：`go vet ./modules/apps` → 0；三条新用例 `TestManagedPackageProviderResolveMapsManifest` / `…RejectsUntrustedSignature` / `…FailsWhenSourceMissing` 全部 PASS；`go test ./modules/apps -count=1` → 0 失败；`go test . -run TestArchBoundaries` → `ok nas-panel 0.018s`
  - 尚未跑全仓 `go test ./...`（对比基线 27/0）：留给 6c 接线后一并做，6a 只新增文件不影响其它包


## Task 6b: native-systemd Runtime 适配器（2026-12-16 追加）

**Files:**
- Create: `web/modules/apps/native_systemd_runtime.go`
- Test: `web/modules/apps/native_systemd_runtime_test.go`
- 不改动任何既有生产/测试文件；`platform` 包零改动。

**Payload 传递决策：采用方案 A（Runtime 内部维护 Prepare→Start 同进程 handle 表）**

- `PreparedRuntime` 保持纯领域值（仅 `App` + `RuntimeID`），不给它加 `PayloadRef`；`platform` 的 `types.go`/接口测试不做任何修改。理由：payload（解包后的 `AppPackage`、渲染所需秘密、端口/unit 等）属于 runtime 实现细节，塞进领域类型会把平台契约绑死在执行器形态上；而且「opaque 字段 + runtime 侧表」与方案 A 是同一份隐藏状态，只是多了一次契约变更和全量 fakeRuntime 重验。
- 约束（实现必须遵守，违反 = 返工）：
  1. handle 表是 `NativeSystemdRuntime` 的实例字段（`sync.Mutex` + `map[string]*nativePreparedPayload`），key 用 `Prepare` 生成的 `RuntimeID`；禁包级全局变量。
  2. `Start` 在入口处一次性取走并删除 handle（等价于成功/失败都 `defer delete`），Prepare 后被放弃或 Start 失败都不留残留；`Upgrade`/`Stop`/`Restart`/`Remove`/`Health` 对 `prepared.RuntimeID` 做 best-effort 取走删除（不存在不报错）。
  3. `Start` 拿不到 handle → `platform.NewError(platform.ErrorCodePrepareFailed, err)`，不得 panic、不得退化为重新解包；覆盖进程重启或跨实例 prepare/start。
  4. `Stop`/`Restart`/`Remove`/`Health` 不得依赖 handle，全部从 `prepared.App` 推导（id、unit、port、healthz）。
  5. handle 内 payload 未导出，不进日志、不入库、不进任何错误文本；返回给平台的全部错误必须是 `platform.NewError(platform.ErrorCodePrepareFailed, err)`（`Error()` 只给裸 code，不泄漏路径/凭据/底层消息）。
  6. 并发 `Prepare→Start` 无竞态（表访问全部持锁）。

**Interfaces:**
- Consumes: `platform.Runtime`/`PreparedRuntime`/`AuthorizedApplication`/`ApplicationSpec`/`EffectiveGrant`/`OperationResult`/`UpgradeResult`/`HealthResult`/`RemoveOptions`/`NewError`/`ErrorCodePrepareFailed`/`ErrPrepareFailed`/`RuntimeNativeSystemd`/`StateHealthy`/`StateStopped`/`StateRemoved`；`apps.Executor`、`appUnitName`、`appSystemUser`、`appProgramDir`、`appDataDir`、`systemdUnitPath`、`buildAppUnit`、`writeAppFiles`、`markExecutables`、`waitHealthz`、`UnpackAppPackage`、`sha256Hex`、`generateAppSecret`、`provisionBaseServices`、`deprovisionBaseServices`、`upgradeHealthzTimeout`、`randomSuffix`、`common.SudoExec`
- Produces:
  - `type NativeSystemdRuntime struct{ ... }`
  - `func NewNativeSystemdRuntime(exec Executor, load func(reference string) ([]byte, error), secretFor func(id string) (string, error)) *NativeSystemdRuntime`
    - 注入缺省/可替换字段（同包测试可改字段）：`unpack`（默认 `UnpackAppPackage`）、`newSecret`（默认 `generateAppSecret`）、`baseEnv`（默认 `provisionBaseServices`）、`deprovisionBase`（默认 `deprovisionBaseServices`）、`mkdirStorage`（默认 `common.SudoExec("mkdir","-p",path)`）、`healthTimeout`（默认 30s）、`upgradeHealthzTimeout`（默认包变量 `upgradeHealthzTimeout`）、`handles`。
    - `load`/`secretFor` 传 nil 不得 panic：使用时返回 `PlatformError`（`prepare_failed`）。
  - `func (r *NativeSystemdRuntime) Kind() platform.RuntimeKind` → `platform.RuntimeNativeSystemd`
  - 接口 7 方法：`Prepare` / `Start` / `Stop` / `Restart` / `Upgrade` / `Remove` / `Health`

**语义（逐条实现）：**

- 目标推导 helper `nativeSystemdTarget(app platform.AuthorizedApplication) (id, unit string, port int, healthz string, err error)`：
  - `id = app.Spec.ID` 非空；
  - `unit = app.Grant.UnitName`，空则 `appUnitName(id)`；非空且 ≠ `appUnitName(id)` → 错误；
  - `port = app.Grant.Port`，0 则 `app.Spec.RequestedPort`；必须 1..65535；
  - `healthz = app.Spec.Healthz` 非空。
- `Prepare(ctx, app)`：只做校验与内存登记，**零 Executor 调用、零文件系统写入、零 base 申领**：
  1. `nativeSystemdTarget(app)`；
  2. `tarball, err := r.load(app.Spec.SourceReference)`（load 为 nil → 错误）；
  3. `app.Spec.SourceDigest != ""` 时必须等于 `sha256Hex(tarball)`（防 Resolve→Prepare 之间暂存包被替换）；
  4. `pkg, err := r.unpack(tarball)`；
  5. 身份复核：`pkg.Manifest != nil && pkg.Manifest.ID == app.Spec.ID && pkg.Manifest.Version == app.Spec.Version`；
  6. `secret, err := r.newSecret()`；
  7. `RuntimeID` 用 `crypto/rand` 8 字节 hex（新 helper `newNativeRuntimeID()`，不依赖 `platform.randomID`）；
  8. 锁内登记 `handles[RuntimeID]`（payload：id/unit/port/healthz/username/programDir/dataDir/secret/pkg）；
  9. 返回 `platform.PreparedRuntime{App: app, RuntimeID: RuntimeID}`。
  - Runtime 不重复验签（签名在 `ManagedPackageProvider.Resolve` 内完成）；摘要 + 身份复核是防替换的补充。
- `Start(ctx, prepared)`：入口 `takeHandle(prepared.RuntimeID)`（锁内取出并删除）；缺失 → `prepare_failed`。随后按 `provisionApp` 的既有顺序执行（只用 payload，不重新从 `prepared.App` 推导）：
  1. `exec.AddAppUser(username)`（失败时 `exec.LookupUser(username)` 确认是否已存在，查不到才失败）；`exec.LookupUser(username)`；
  2. `exec.ProvisionAppDirs(id)`；`writeAppFiles(exec, programDir, pkg.Files)`；
  3. storage 逐条：`r.mkdirStorage(p)` → `exec.ChownApp(id, p)`；
  4. `extraEnv, err := r.baseEnv(id, pkg.Manifest.Permissions)`；
  5. `readWritePaths = [programDir, dataDir] + storage`；`unitContent := buildAppUnit(string(pkg.Files["unit.tpl"]), port, dataDir, secret, username, readWritePaths, extraEnv)`；
  6. `exec.WriteUnitFile(unit, unitContent)`；`markExecutables(programDir, unitContent)`；
  7. `exec.DaemonReload()`；`exec.EnableUnit(unit)`；`exec.StartUnit(unit)`；
  8. `waitHealthz(exec, port, healthz, r.healthTimeout)`；
  9. 返回 `platform.OperationResult{State: platform.StateHealthy}`。
- `Stop`：`nativeSystemdTarget` → `exec.StopUnit(unit)` → `{State: StateStopped}`。
- `Restart`：`nativeSystemdTarget` → `exec.RestartUnit(unit)` → `{State: StateHealthy}`。
- `Health`：`nativeSystemdTarget` → `exec.CheckHealthz(port, healthz)`；通过 `HealthResult{Healthy: true}`，否则 `HealthResult{Healthy: false, Message: "unhealthy"}`（Message 不含底层错误文本）。
- `Remove(ctx, prepared, opts)`：`nativeSystemdTarget`；best-effort 忽略错误：`StopUnit`、`DisableUnit`、`RemoveAll(systemdUnitPath(unit))`、`DaemonReload`；随后必须传播错误：`RemoveAppDirs(id, opts.KeepData)`、`DelAppUser(appSystemUser(id))`；`!opts.KeepData` 时调 `r.deprovisionBase(id)` 并忽略其返回错误（与现有 handler 的 log-and-continue 一致）；永不删除 manifest 声明的 storage 路径；返回 `{State: StateRemoved}`。
- `Upgrade(ctx, current, next)`：`nativeSystemdTarget(current.App)` 取 id/unit/port；`r.loadVerifiedPackage(next.Spec)` 复用 Prepare 第 2–5 步（load→摘要→unpack→身份复核）；`secret, err := r.secretFor(id)`（nil → 错误）；镜像 `upgradeApp`：
  1. `backupDir = programDir + ".bak-<unix>-<randomSuffix()>"`；`exec.Rename(programDir, backupDir)`；
  2. `exec.ProvisionAppDirs(id)`；`writeAppFiles(exec, programDir, nextPkg.Files)`；`exec.LookupUser(username)`；
  3. storage 逐条 `r.mkdirStorage(p)` + `exec.ChownApp(id, p)`；`extraEnv := r.baseEnv(id, nextPkg.Manifest.Permissions)`；
  4. `buildAppUnit(nextPkg.Files["unit.tpl"], port, dataDir, secret, username, readWritePaths, extraEnv)` → `exec.WriteUnitFile(unit, unitContent)` → `markExecutables`；
  5. `exec.DaemonReload()` → `exec.RestartUnit(unit)` → `waitHealthz(exec, port, nextPkg.Manifest.Healthz, r.upgradeHealthzTimeout)`；
  6. 任一步失败 → 回滚：`StopUnit(unit)`、`RemoveAll(programDir)`、`Rename(backupDir, programDir)`、`RestartUnit(unit)`；回滚成功或失败都返回 `PlatformError(prepare_failed)`；
  7. 成功 `exec.RemoveAll(backupDir)` → `platform.UpgradeResult{OperationResult: platform.OperationResult{State: platform.StateHealthy}}`。

**测试（`native_systemd_runtime_test.go`，复用 `executor_test.go` 的 `fakeExecutor`/`newFakeExecutor()`，勿重定义；每个用例 `fs.fsRoot = t.TempDir()`）：**
1. `Kind()` 返回 `RuntimeNativeSystemd`。
2. `Prepare` 成功：返回 `PreparedRuntime` 的 `App` 等于入参、`RuntimeID` 非空，`fakeExecutor.calls` 为空（Prepare 无副作用），handle 已登记。
3. `Prepare` 摘要不匹配 / manifest 身份（ID 或 Version）不匹配 / 源缺失 / 非法端口（0、70000）/ `Grant.UnitName` 非法 → 均 `errors.Is(err, platform.ErrPrepareFailed)` 且 `err.Error()` 等于裸 code。
4. `Prepare` 在 `load` 或 `secretFor` 为 nil 构造的 runtime 上返回 `prepare_failed`，不 panic。
5. `Start` 成功：返回 `StateHealthy`；`calls` 含 useradd → provision → 写文件 → chown-app → write-unit → daemon-reload → enable → start 的顺序；`lastUnitContent` 已替换 `__PORT__`/`__DATA_DIR__`/`__NAS_SECRET__` 且含硬化指令与 `extraEnv` 注入行；每个 storage 路径有 `mkdirStorage` + `chown-app`；Start 后 handle 表为空。
6. `Start` 失败（`failers["StartUnit"]`）：返回 `ErrPrepareFailed`，且 handle 仍被清空（不泄漏）。
7. `Start` 无 handle（未 Prepare / 已消费 / 别的实例的 RuntimeID）→ `ErrPrepareFailed`，`calls` 为空。
8. `Stop`/`Restart` 不依赖 handle：直接传 `PreparedRuntime{App: authorized}`（RuntimeID 未登记）可用；`calls` 有对应 `systemctl stop/restart nas-app-<id>.service`，返回状态正确。
9. `Health`：健康 → `{Healthy: true}`；`failers["CheckHealthz"]` 注入含敏感串的错误 → `{Healthy: false}` 且 `Message` 不含该错误文本。
10. `Remove`：`KeepData=true` 不调 `deprovisionBase`、调用 `RemoveAppDirs(id, true)`；`KeepData=false` 调 `deprovisionBase`；`calls` 含 stop/disable/`rm -rf /etc/systemd/system/nas-app-<id>.service`/daemon-reload；storage 路径不出现在任何 `rm -rf` 调用中。
11. `Upgrade` 成功（`CheckHealthz` 默认通过）：`calls` 含 `mv <programDir> <backup>`、`nas-app-provision.sh provision`、write-file、write-unit、restart、healthz-check、末尾 `rm -rf <backup>`；返回 `StateHealthy`。
12. `Upgrade` healthz 失败回滚：设 `r.upgradeHealthzTimeout = 30 * time.Millisecond`，`failers["CheckHealthz"]` 注入错误 → 返回 `ErrPrepareFailed`，`calls` 末尾含 stop → `rm -rf <programDir>` → `mv <backup> <programDir>` → restart 回滚序列。
13. 并发 `Prepare→Start`：8 个 goroutine 各自独立 id 同时跑完，全部成功、handle 表为空、无 panic（`go test` 不带 `-race` 也应跑）。

**运行命令（开发机）：** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l modules/apps`（无输出）；`go test` 留测试机验证：
`cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH go vet ./modules/apps && go test ./modules/apps ./modules/apps/platform -count=1 && go test . -run TestArchBoundaries`

**Step 提交：** `git add web/modules/apps/native_systemd_runtime.go web/modules/apps/native_systemd_runtime_test.go && git commit -m "feat(apps-platform): 6b native-systemd Runtime 适配器（Prepare handle 表 + Start/Stop/Remove/Health/Upgrade 委托 Executor）"`

## 6b 完成判据

1. 只新增 `native_systemd_runtime.go` / `native_systemd_runtime_test.go`（加本计划文档与报告），既有生产文件零改动、`platform` 包零改动、无新依赖。
2. 测试机 `go test ./modules/apps ./modules/apps/platform -count=1` 全绿；新增 13 组用例 PASS；`go test . -run TestArchBoundaries` 通过。
3. 方案 A 六条约束逐条落到代码（handle 表为实例字段、Start 入口消费、缺 handle 报错不 panic、其余方法不依赖 handle、错误只出裸 code、并发无竞态）。
4. 发布红线 grep 为空。


### 6b 实现记录（2026-12-16）

- 交付：`web/modules/apps/native_systemd_runtime.go`（488 行）+ `native_systemd_runtime_test.go`（769 行，13 组用例），opencode 执行、parent 逐行复核 + 测试机验证；既有生产/测试文件与 `platform` 包零改动，`go.mod`/`go.sum` 未动。
- 方案 A 落点：handle 表为 `NativeSystemdRuntime` 实例字段（`mu sync.Mutex` + `handles map[string]*nativePreparedPayload`，key 为 `crypto/rand` 8 字节 hex 的 `RuntimeID`）；`Start` 入口 `takeHandle` 锁内取出并删除（成功/失败都不残留）；其余方法 `dropHandle` best-effort；缺 handle → `prepare_failed`；`Stop`/`Restart`/`Remove`/`Health` 只用 `nativeSystemdTarget(prepared.App)` 推导；对外错误全部经 `prepareFailed()` 归一化为裸 code。
- 与计划的四处实现说明（均不改语义）：
  1. `Prepare` 开头即检查 `load`/`unpack`/`newSecret`/`secretFor` 非 nil（`secretFor` 在 Prepare 不直接使用，前置校验是为了让「构造传 nil → Prepare 返回 prepare_failed 不 panic」成立）。
  2. `Upgrade` 失败回滚固定执行 `StopUnit → RemoveAll(programDir) → Rename(backupDir, programDir) → RestartUnit` 四步（既有 `upgradeApp` 在 Rename 回滚失败时会跳过 RestartUnit）；回滚成败都返回 `prepare_failed`。
  3. `Upgrade` 成功后 `RemoveAll(backupDir)` 忽略错误，沿用既有 `upgradeApp` 写法。
  4. `Health` 探测失败返回 `HealthResult{Healthy: false, Message: "unhealthy"}`（不返回 error、不携带底层错误文本）。
- 验证：
  - 开发机（opencode）：`cd web && GOSUMDB=off go build ./...` / `go vet ./...` / `gofmt -l modules/apps` 全部无输出 exit 0（输出见 `docs/opencode/2026-12-16-native-systemd-6b/TASK-REPORT.md`）。
  - 测试机 10.216.10.57（`~/nas-src`，go1.27.5）：`go vet ./modules/apps` → 0；`go test ./modules/apps ./modules/apps/platform -count=1` 全绿；`go test ./modules/apps -run TestNativeSystemdRuntime -v` → 13 组用例全 PASS；`go test . -run TestArchBoundaries` → ok；全量 `go test ./... -count=1` → 27 个包 ok、0 FAIL（与 6a 基线一致）。
  - `-race` 未跑：本机 `CGO_ENABLED=0`，`go test -race` 报 requires cgo；并发用例 `TestNativeSystemdRuntimeConcurrentPrepareStart`（8 goroutine）在普通模式下通过。
- 下一任务：6c（`InitApps` 注册 provider/runtime + `Allow(managed-package, native-systemd)`），纯接线、无行为变更。


## Task 6c: InitApps 接线（注册 managed-package + native-systemd 并 Allow，2026-12-16 追加）

**Files:**
- Modify: `web/modules/apps/lifecycle.go`（仅三处：`registry` 增 `platformReg *platform.Registry` 字段、import `nas-panel/modules/apps/platform`、`InitApps` 末尾调用 `newPlatformRegistry`）
- Create: `web/modules/apps/platform_registry.go`
- Test: `web/modules/apps/platform_registry_test.go`
- 不改任何 handler、不碰 `platform` 包、不加依赖、不注册 `external-service`。

**边界：** 6c 只让注册表就绪（`reg.platformReg` 可 `Resolve(managed-package, native-systemd)`），旧 handler 仍走老路径，行为零变化。

**语义：**

- `newPlatformRegistry(dataDir string, exec Executor, db *sql.DB) (*platform.Registry, error)`：
  - `dataDir == ""` 或 `exec == nil` 或 `db == nil` → 返回 error（不 panic）；
  - `r := platform.NewRegistry()`；
  - `r.RegisterProvider(NewManagedPackageProvider(newStagedPackageLoader(dataDir)))`；
  - `r.RegisterRuntime(NewNativeSystemdRuntime(exec, newStagedTarballLoader(dataDir), installedSecretFor(db)))`；
  - `r.Allow(platform.ProviderManagedPackage, platform.RuntimeNativeSystemd)`；
  - 任一步错误原样返回，由 `InitApps` 包成 `fmt.Errorf("初始化 apps platform 注册表失败: %w", err)`。
- `stagedSignaturePath(dataDir, id string) string` → `filepath.Join(appsTmpDir(dataDir), id+".sig")`。与 `stagedTarballPath` 同目录；**6d 前提**：install/upgrade 写 staged tarball 时把 detached 签名原始字节写入该路径（0600），confirm/delete 清理时一并删除（6c 不改写盘/清理逻辑）。
- `newStagedPackageLoader(dataDir string) func(reference string) (tarball, sig []byte, err error)`：`reference` 必须匹配 `idPattern`（`manifest.go` 已有 `[a-z0-9-]{2,24}`，防路径穿越），不匹配直接 error 不触盘；读 `stagedTarballPath(dataDir, reference)` 与 `stagedSignaturePath(dataDir, reference)`，任一读失败返回 error。
- `newStagedTarballLoader(dataDir string) func(reference string) ([]byte, error)`：同样 `idPattern` 校验后读 `stagedTarballPath`。
- `installedSecretFor(db *sql.DB) func(id string) (string, error)`：`getInstalledApp(db, id)`；查询失败、无记录、或 `Secret == ""` → error；否则返回 `Secret`（供 `Runtime.Upgrade` 复用旧密钥；Task 9 SecretRef 后替换）。
- `InitApps`：`reg = &registry{...}` 之后调 `newPlatformRegistry(reg.dataDir, reg.executor, reg.db)`；失败返回 `fmt.Errorf("初始化 apps platform 注册表失败: %w", err)`；成功写 `reg.platformReg`。`registry` 结构体其余字段与全部 handler 逻辑不动。

**测试（`platform_registry_test.go`，复用 `executor_test.go` 的 `fakeExecutor`/`newFakeExecutor` 与 `openAppsDB`/`insertInstalledApp`，勿重定义）：**

1. `TestInitAppsWiresPlatformRegistry`：`InitApps(t.TempDir())` 成功；`reg.platformReg != nil`；`Resolve(ProviderManagedPackage, RuntimeNativeSystemd)` 返回 `*ManagedPackageProvider` 与 `*NativeSystemdRuntime`（Kind 匹配）；`Resolve(ProviderMarket, RuntimeNativeSystemd)` → `platform.ErrUnknownProvider`；`Resolve(ProviderManagedPackage, RuntimeExternalService)` → `platform.ErrUnknownRuntime`；测试前后保存/恢复包级 `reg`（用 `t.Cleanup`）。
2. `TestNewPlatformRegistryRejectsMissingDependencies`：`exec=nil` / `db=nil` / `dataDir=""` 各自返回 error。
3. `TestStagedPackageLoader`：在 `appsTmpDir(dataDir)` 写 `<id>.tar.gz` 与 `<id>.sig` → 返回逐字节一致；缺 sig → error；缺 tarball → error；非法 reference（`"../x"`、`"a/b"`、`""`、`"A"`）→ error 且不写任何文件。
4. `TestStagedSignaturePath`：结果等于 `filepath.Join(appsTmpDir(dir), id+".sig")`。
5. `TestStagedTarballLoader`：成功返回逐字节一致；缺文件 → error；非法 reference → error。
6. `TestInstalledSecretFor`：`openAppsDB` 后 `insertInstalledApp` 含 `Secret: "supersecret"` → 返回 `"supersecret"`；未知 id → error；`Secret: ""` → error。

**运行命令（开发机）：** `cd web && GOSUMDB=off go build ./... && GOSUMDB=off go vet ./... && gofmt -l modules/apps`；测试机：`cd ~/nas-src/web && PATH=~/toolchain/golang/bin:$PATH GOSUMDB=off go vet ./modules/apps && go test ./modules/apps ./modules/apps/platform -count=1 && go test . -run TestArchBoundaries`。

**Step 提交：** `git add web/modules/apps/lifecycle.go web/modules/apps/platform_registry.go web/modules/apps/platform_registry_test.go && git commit -m "feat(apps-platform): 6c InitApps 注册 managed-package provider + native-systemd runtime 并 Allow"`

## 6c 完成判据

1. 只改 `lifecycle.go` 上述三处 + 新增 `platform_registry.go` / `platform_registry_test.go`（加计划与报告）；`platform` 包零改动、无新依赖、不注册 `external-service`、handler 行为零变化。
2. 开发机 build/vet/gofmt 干净；测试机 `go test ./modules/apps ./modules/apps/platform -count=1` 全绿、新增 6 组用例全 PASS、`go test . -run TestArchBoundaries` ok、全量 `go test ./... -count=1` 27 包 ok / 0 FAIL。
3. 发布红线 grep 为空。


### 6c 实现记录（2026-12-16）

- 交付：新增 `web/modules/apps/platform_registry.go`（91 行）+ `platform_registry_test.go`（219 行，6 组用例）；`web/modules/apps/lifecycle.go` 仅 3 处改动（import platform、`registry` 增 `platformReg *platform.Registry`、`InitApps` 末尾调用 `newPlatformRegistry` 并赋值），全部 handler 与既有 helper 零改动；`platform` 包、`go.mod`/`go.sum` 未动；opencode（claude-sonnet-5）执行、parent 复核 + 测试机验证，无偏离。
- 接线内容：`NewManagedPackageProvider(newStagedPackageLoader(dataDir))` + `NewNativeSystemdRuntime(exec, newStagedTarballLoader(dataDir), installedSecretFor(db))` + `Allow(ProviderManagedPackage, RuntimeNativeSystemd)`；未注册 `external-service`。两个 loader 先过 `idPattern` 再触盘（防路径穿越）；`stagedSignaturePath = <dataDir>/tmp/apps/<id>.sig`。
- **6d 前提（尚未实现，6d 必须补）**：`installFromTarball`（手工上传 + 市场安装共用）与升级入口在写 staged tarball 的同时，把 detached 签名原始字节（0600）写入 `stagedSignaturePath(dataDir, id)`；confirm 成功与 delete 清理 staged 包时一并删除该 `.sig` 文件。否则 6d 里 `ManagedPackageProvider.Resolve` 的 loader 会因缺 `.sig` 返回 `prepare_failed`。
- 验证：
  - 开发机（opencode）：`go build ./...` / `go vet ./...` / `gofmt -l modules/apps` 无输出 exit 0（输出见 `docs/opencode/2026-12-16-platform-registry-6c/TASK-REPORT.md`）。
  - 测试机 10.216.10.57（`~/nas-src`）：`go vet ./modules/apps` → 0；`go test ./modules/apps ./modules/apps/platform -count=1` 全绿；新增 6 组用例（`TestInitAppsWiresPlatformRegistry`、`TestNewPlatformRegistryRejectsMissingDependencies`、`TestStagedPackageLoader`、`TestStagedSignaturePath`、`TestStagedTarballLoader`、`TestInstalledSecretFor`）全 PASS；`go test . -run TestArchBoundaries` ok；全量 `go test ./... -count=1` → 27 包 ok / 0 FAIL（与基线一致）。
- 下一任务：6d（`handleInstall`/`handleUpgrade`/`handleAppDelete` 改调 `Orchestrator.Execute`，含上述 `.sig` 暂存前提；有行为变更，必须 6a-6c 全绿（已满足）+ 测试机装/升/删回归通过才做）。
