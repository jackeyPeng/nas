任务：让 `make check-shell` 在 /home/jacky/soft/nas 通过。

## 硬约束（违反=返工）
- 只允许修改 `scripts/*.sh`。禁止改 Makefile、.github/、docs/、web/ 下任何文件。
- 禁止执行仓库内任何 .sh（不得 bash 运行脚本）；禁止 sudo；禁止读写 /etc、/var/lib/nas、/data、/opt/nas；禁止访问仓库外任何文件（含 ~/go/pkg/mod、/tmp 探针、家目录其它路径）——沙箱会拒绝并中断整轮。
- 只允许运行这些验证命令：`cd /home/jacky/soft/nas && shellcheck scripts/*.sh`、`bash -n scripts/<文件>`、`cd /home/jacky/soft/nas && make check-shell`（该目标只跑 shellcheck，静态）。
- 禁止新增 `.shellcheckrc`，禁止整文件 `# shellcheck disable=all`，禁止用 `shellcheck -S` 或改 Makefile 降低严格度。

## 任务
消除 `shellcheck scripts/*.sh`（本机版本 0.11.0）的全部告警。warning 与 note 都计入失败，必须清零。当前清单（file:line:severity:message [CODE]）：

- scripts/apply-upgrade.sh:49:1: warning: i appears unused. Verify use (or export if used externally). [SC2034]
- scripts/backup-config.sh:224:15: note: Use find instead of ls to better handle non-alphanumeric filenames. [SC2012]
- scripts/backup-config.sh:228:16: note: Use find instead of ls to better handle non-alphanumeric filenames. [SC2012]
- scripts/backup-config.sh:232:5: note: Use find instead of ls to better handle non-alphanumeric filenames. [SC2012]
- scripts/backup-config.sh:232:65: note: read without -r will mangle backslashes. [SC2162]
- scripts/backup-config.sh:234:32: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/backup-config.sh:244:16: note: Use find instead of ls to better handle non-alphanumeric filenames. [SC2012]
- scripts/cleanup.sh:50:5: note: read without -r will mangle backslashes. [SC2162]
- scripts/cleanup.sh:203:59: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/disk-cleanup.sh:8:1: warning: RED appears unused. Verify use (or export if used externally). [SC2034]
- scripts/disk-cleanup.sh:34:1: warning: TOTAL_FREED appears unused. Verify use (or export if used externally). [SC2034]
- scripts/disk-cleanup.sh:86:57: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/disk-cleanup.sh:102:32: warning: Use "${var:?}" to ensure this never expands to /* . [SC2115]
- scripts/disk-cleanup.sh:103:67: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/disk-cleanup.sh:105:65: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/disk-cleanup.sh:124:42: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/disk-cleanup.sh:135:91: note: Consider using 'grep -c' instead of 'grep|wc -l'. [SC2126]
- scripts/disk-cleanup.sh:159:20: warning: Use "${var:?}" to ensure this never expands to /* . [SC2115]
- scripts/install.sh:311:77: note: read without -r will mangle backslashes. [SC2162]
- scripts/list-users.sh:84:17: warning: SOFT appears unused. Verify use (or export if used externally). [SC2034]
- scripts/monitor.sh:18:8: warning: ShellCheck can't follow non-constant source. Use a directive to specify location. [SC1090]
- scripts/monitor.sh:39:15: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:42:28: note: echo may not expand escape sequences. Use printf. [SC2028]
- scripts/monitor.sh:98:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:103:15: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:125:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:131:19: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:132:19: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:157:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:158:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:170:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:171:11: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:174:19: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:187:15: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:189:19: warning: Declare and assign separately to avoid masking return values. [SC2155]
- scripts/monitor.sh:189:41: note: Double quote to prevent globbing and word splitting. [SC2086]
- scripts/nas-app-provision.sh:203:16: warning: Use "${var:?}" to ensure this never expands to / . [SC2115]
- scripts/release.sh:44:5: warning: CLOUDFLARE_ID appears unused. Verify use (or export if used externally). [SC2034]
- scripts/restore-config.sh:20:5: note: Use find instead of ls to better handle non-alphanumeric filenames. [SC2012]
- scripts/restore-config.sh:22:5: note: read without -r will mangle backslashes. [SC2162]
- scripts/restore-config.sh:42:1: note: read without -r will mangle backslashes. [SC2162]
- scripts/restore-config.sh:87:30: note: read without -r will mangle backslashes. [SC2162]
- scripts/setup.sh:42:13: warning: GOARCH appears unused. Verify use (or export if used externally). [SC2034]
- scripts/setup.sh:621:48: warning: sudo doesn't affect redirects. Use ..| sudo tee file [SC2024]
- scripts/setup.sh:628:49: warning: sudo doesn't affect redirects. Use ..| sudo tee file [SC2024]
- scripts/system-health.sh:19:5: warning: JSON_MODE appears unused. Verify use (or export if used externally). [SC2034]
- scripts/system-health.sh:53:1: warning: CPU_USAGE appears unused. Verify use (or export if used externally). [SC2034]
- scripts/upgrade.sh:27:20: warning: CYAN appears unused. Verify use (or export if used externally). [SC2034]
- scripts/upgrade.sh:138:51: note: Don't use variables in the printf format string. Use printf '..%s..' "$foo". [SC2059]
- scripts/upload-r2.sh:38:8: warning: ShellCheck can't follow non-constant source. Use a directive to specify location. [SC1090]
- scripts/upload-r2.sh:43:1: warning: BUCKET_WEB appears unused. Verify use (or export if used externally). [SC2034]

## 处理原则（真修优先）
- SC2034 未用变量：先 search_files 全仓确认是否被其它脚本 source 后使用。确认无用则删除定义；确认被外部使用则保留并加行级 `# shellcheck disable=SC2034  # 理由`。
- SC2155：拆成两行（先 `local x` 再 `x=$(...)`）。
- SC2162：改成 `read -r`。
- SC2086：给变量加引号；若该处确实依赖词分割（如拼参数列表），改成数组，或在紧邻行加 disable + 明确理由。
- SC2012（解析 ls 输出）：优先改 find（保持时间排序用 `find ... -printf '%T@ %p\n' | sort`）；若必须用 ls（列宽/人性化单位），加 disable + 理由。
- SC2115：核对上游是否已有非空或 `-d` 校验；有则加 disable + 理由，无则改用 `${var:?}` 形式。
- SC2024：`sudo cmd > file` 改成 `cmd | sudo tee "$file"`（需丢弃 stdout 时接 `>/dev/null`）。
- SC1090：加 `# shellcheck source=<已知绝对路径或 /dev/null>` 指令。
- SC2028 / SC2059 / SC2126：按建议分别改 printf、`printf '..%s..' "$var"`、`grep -c`。

行为必须与改前完全等价。任何“照建议改就会改变行为”的点：代码保持原样 + 行级 disable + 理由，并写入报告「需要人工裁决」小节，不要自行改变行为。

## 验收（必须自己跑出来，报告里贴真实输出）
1. `cd /home/jacky/soft/nas && shellcheck scripts/*.sh` 无任何输出、退出码 0。
2. 每个改动过的文件 `bash -n scripts/<文件>` 通过。
3. `cd /home/jacky/soft/nas && make check-shell` 打印 `✓ Shell 检查通过`。
4. 报告里列出：改动文件清单、每条 SC 编号的处理方式（真修 or disable+理由）、需要人工裁决的条目。

## 提交与报告
- 只 stage `scripts/` 下的改动，提交信息严格为：`style(scripts): 消除 shellcheck 告警，使 make check-shell 通过`
- 不要 push，不要动其它分支。
- 报告写到 `/home/jacky/soft/nas/TASK-REPORT-SHELLCHECK.md`（不要 git add 它）。
- 备注：测试机 shellcheck 是 0.10.0，可能报不同集合。用保守改法（真修优先），不要只为消 0.11 特有告警而加无谓 disable。
- 完成全部条目后直接提交并写报告，不要停在中间询问。
