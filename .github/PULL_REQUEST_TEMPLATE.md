---
name: Pull Request
about: 提交代码变更
---

## 变更级别（必填，M0～M3，见 docs/engineering/ENGINEERING-GOVERNANCE.md §6）

- [ ] M0：纯文档/注释，不触达代码执行路径
- [ ] M1：新增代码但不改变现有行为（新模块、新增测试、纯追加）
- [ ] M2：修改现有行为但不涉及特权操作/数据目录/签名
- [ ] M3：涉及 root/sudo、磁盘操作、防火墙、签名验证、数据目录、备份/恢复、OTA

> M2/M3 必须关联 Gitee issue（见下）；M3 必须有 Debian 13 真机验证证据，不允许自评估下调级别来绕过审批。

## Intent（必填，一句话）

<!-- 这个 PR 想达成什么，供冲突仲裁时参考（docs/COLLAB.md §2.4） -->

## 关联 Issue（M2/M3 必填）

Closes #（填写 Issue 编号；M0/M1 如无对应 issue 可留空并说明原因）

## 变更描述

<!-- 简述做了什么、为什么做 -->

## 触达的子系统/模块依赖（必填）

- 触达的子系统/目录（如 `web/modules/storage`、`scripts/`、`docs/`）：
- 是否新增/修改跨模块依赖（`web/modules/<X>` import `web/modules/<Y>`）：是 / 否
  - 若是：是否已更新 `allowedModuleDeps` 白名单并经 review：是 / 否
- 是否涉及 `coreModules` 反向依赖 `ai/tasks/triggers`：是 / 否

## 测试情况

### 本地基线门禁（任何级别变更都要跑，见 docs/engineering/TEST-GATES.md §1）

- [ ] `make verify-local` 通过（涵盖 `go test`/`go vet`/`go build`/`TestArchBoundaries`/`check-i18n.py`/`check-apt-deps.py`）
- [ ] `make check-format` 无差异（gofmt）
- [ ] `make check-shell` 通过（shellcheck，涉及 `scripts/*.sh` 改动时必填；无改动可填 N/A）
- [ ] `make build` 通过

退出码/命令输出摘要：

```
<!-- 粘贴关键命令的退出码和尾部输出，不得只写"通过"二字 -->
```

### 功能验收门禁（按 docs/engineering/TEST-GATES.md §2 选取测试 ID，取并集）

- 涉及的测试 ID（如 `STO-01`、`AUTH-02`，M0 纯文档可填"无"）：
- 结果（PASS/FAIL/BLOCKED/NOT RUN/N/A，逐条列出，不得笼统写"已测试"）：

| 测试 ID | 结果 | 证据位置 |
|---|---|---|
|  |  |  |

> `BLOCKED`/`NOT RUN` 不等于 `PASS`：M2/M3 级别变更如存在未解决的 `BLOCKED`/`NOT RUN` 项，不得合入。`N/A` 必须在上表或本节注明适用性依据。

### 环境要求（按实际情况勾选，未涉及的保持未勾选并可不展开）

- [ ] 需要 Debian 13 真机验证（涉及 systemctl/ufw/df/smartctl/mdadm 等系统命令路径）
- [ ] 需要 Chrome 实测（UI 变更，对应 `UI-01`，不能只凭代码审查或 API 200 断言）
- [ ] 需要真实协议客户端验证（SMB/NFS/FTP/WebDAV/S3，对应 `PROTO-01`）
- [ ] 需要故障注入验证（服务停用失败、RAID 换盘失败、删除队列错误等，隔离可销毁环境）

### 其他勾选项

- [ ] 涉及系统命令变更，已同步 sudoers 白名单
- [ ] 涉及新增/修改 API，已更新前端对应调用
- [ ] 涉及新增模块，已在 main.go 注册

## 回滚方式（M2/M3 必填）

<!-- 如何回退这次改动：revert commit / 配置还原 / 数据恢复路径。涉及数据目录、签名、特权操作的改动必须说明回滚验证证据，不能只写"可以 revert" -->

## 文档 / 知识库同步

- [ ] 本次改动涉及的文档（AGENTS.md / docs/ 下相关文档 / KB）已同步更新，无"代码变了但文档没变"的已知脱节
- [ ] 不涉及文档同步（说明原因）：

## 敏感信息检查（必填）

- [ ] 已确认本次 diff 不包含密码、token、私钥、连接串、真实用户数据、生产环境地址等敏感信息
- [ ] 证据/截图/日志已脱敏（参照 `docs/test-execution-and-feedback.md` §2）

## 额外说明（可选）

<!-- 需要 reviewer 特别关注的点，或部署注意事项 -->
