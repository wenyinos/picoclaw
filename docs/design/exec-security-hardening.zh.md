# PicoClaw 执行安全增强计划（P0–P2）

> 状态：P0/P1/P2 主体已随 0.9.5 发布；2026-12-05 按用户要求调整 workspace 删除权限并增加 memory 保护（见 §12.1）；P1 的审批 cwd 绑定与 MCP 参数级沙箱列为后续观察
> 基线：0.9.6，`main` 分支，2026-12-06
> 范围：`exec`、`run_program`、cron 命令、脚本维护 SQLite、隔离与审批
> 目标：在不牺牲私聊可用性的前提下，把“正则拦截”升级为可验证的权限边界

## 1. 结论

当前 deny list 不是安全边界，继续增加正则没有收益。正确方向是分三层：

1. **入口策略**：由宿主可信上下文判断 `private/group/public`，私聊脚本默认允许，群聊/公开会话永久拒绝。
2. **进程隔离**：私聊脚本可写 workspace，直接维护默认的 `memory/memory.db`；但不能读写 `config.json`、`.security.yml` 等实例配置，也不能默认访问宿主机 home 和网络。
3. **结构化替代**：新增不经过 `sh -c` 的 `run_program`，用程序和子命令 allowlist 承担日常操作；`exec` 保留给确实需要 shell 的私聊维护脚本。

联网工具边界：`web_search`、`send_image`、`send_tts` 等联网能力在主进程的 HTTP 客户端中执行，不经过 `exec` 子进程隔离；本计划的网络开关只影响 `exec`/`run_program` 子进程，不得影响这些功能的正常联网。

直接修改 SQLite 在默认配置下可行：`memory.db_path` 默认是 `memory/memory.db`，位于 `<workspace>` 内；workspace 可写即可维护，不需要放开整个 `PICOCLAW_HOME`。如果用户把 `memory.db_path` 配到 workspace 外，默认应拒绝，必须显式增加维护路径。

## 2. 需求与威胁模型

### 2.1 已确认的用户策略

- 所有私聊渠道默认允许执行脚本：Pico Web、Telegram 私聊、QQ C2C 等。
- 群聊和公开频道默认禁止执行脚本。
- 私聊中允许直接使用 `sqlite3` 等工具维护 `memory/memory.db`。
- 群聊和公开频道不是“少给一点权限”，而是永久不能调用脚本执行入口；不存在通过配置重新开启群聊脚本的开关。

### 2.2 威胁模型

必须同时防住：

- 群聊成员或公开频道中的 prompt injection 诱导模型执行命令。
- 私聊中由网页、文档、仓库内容触发的间接 prompt injection。
- workspace 内不可信脚本、`Makefile`、`.git` 指针、符号链接和构建工具子进程。
- MCP stdio server、CLI Provider、Hook 等旁路，不能只保护内置文件工具。
- 审批钩子重载失败、审批后 cwd 被替换等审批完整性问题。
- 直接 SQLite 维护期间的并发写、WAL、账本和备份一致性。

### 2.3 非目标

- 不把 shell 字符串解析成“安全 AST”；解析只能辅助提示，不能证明安全。
- 不承诺 `restrict_to_workspace` 能防住 TOCTOU、构建工具和任意子进程。
- 不在本计划中实现 macOS 的完整沙箱；macOS 只能明确标注未隔离或强制禁用高风险执行。
- 不引入 Tirith 等外部扫描器作为核心依赖；它们只能作为可选内容扫描，不是沙箱。

## 3. 现状评估

### 3.1 代码事实

| 项目 | 当前行为 | 影响 |
| --- | --- | --- |
| `exec` deny list | `pkg/tools/shell.go:52` 的正则匹配原始命令文本 | 引号、变量、管道、脚本、构建工具都可绕过 |
| `guardCommand` | `pkg/tools/shell.go:1152` | 先匹配 deny，再检查 allowlist/workspace；不是进程边界 |
| 远程执行 | `tools.exec.allow_remote` 默认 `true`（`pkg/config/defaults.go:388`） | 群聊目前也可能执行；P0 需要增加永久 chat kind 拒绝 |
| chat kind | pipeline 已通过 `ToolChatKind(ctx)` 提供 `private/group/public` | 可作为可信入口策略，但 exec 尚未使用 |
| workspace | 默认 `restrict_to_workspace=true` | `memory/memory.db` 在 workspace 内，可直接维护 |
| 隔离 | `isolation.enabled` 默认 `false`（`pkg/config/defaults.go:23`） | 默认没有进程隔离 |
| Linux 隔离挂载 | `DefaultExposePaths` 把 `PICOCLAW_HOME` 整个设为 `rw`（`pkg/isolation/runtime.go:208`） | 开启后脚本仍可改写配置、安全文件、记忆库 |
| MCP | `MCPTool.Execute` 直接转发模型参数（`pkg/tools/integration/mcp_tool.go:255`） | `restrict_to_workspace` 不覆盖任意 MCP 文件参数 |
| 文件工具 | `edit_file`/`append_file` 在主进程内执行 | 隔离只包住子进程，不覆盖这两个工具 |
| 审批钩子 | 重载失败只记 warn 后继续服务（`pkg/agent/agent.go:459`） | 审批门可能被卸载后继续执行工具 |
| 直接 SQLite | 默认 `memory.db` 位于 workspace 内 | 可直接维护；但运行中改 schema/并发写有风险 |

### 3.2 上游 issue 对照

以下记录用于确认问题不是本仓库独有；状态是查询时的 GitHub 状态，不代表修复状态。

| 上游记录 | 状态 | 与本计划关系 |
| --- | --- | --- |
| `sipeed/picoclaw#3479` | open | allow-path 兄弟目录、symlink 目录、检查后替换、`.git` 指针均可逃出 workspace；P1 处理 |
| `sipeed/picoclaw#3480` | open | MCP 不受 workspace 限制；隔离不覆盖 `edit_file/append_file`；引号可绕过 deny；P1/P2 处理 |
| `sipeed/picoclaw#1525`、`#1576` | closed，未合并 | 建议 `allow_remote` 默认 false；本计划改为 chat-kind 默认私聊，需明确与旧默认的差异 |
| `sipeed/picoclaw#3297` | closed | 曾提出远程 exec 默认关闭、逐次审批、配置 schema v4；本计划不升级配置 schema，改用可选字段和 fail-closed |
| `sipeed/picoclaw#3456` | closed（stale） | 审批 hook 重载失败后工具未受门禁，仍适用；P1 采用 fail-closed |
| `sipeed/picoclaw#3081` | closed（stale） | 审批后的 cwd symlink 可被替换；若启用审批，必须绑定解析后的目录身份 |
| `sipeed/picoclaw#3079` | closed | 自定义 allow 规则曾可绕过 deny；当前代码已把 deny 放在 allow 之前，仍要保留回归测试 |
| `sipeed/picoclaw#1932`、`#2877` | closed | Tirith 类预执行扫描曾提案，未合并；只适合作为可选辅助 |
| `sipeed/picoclaw#536` | open/WIP | Docker sandbox 仍不是现成能力；部署层容器化仍是最强隔离选项 |

### 3.3 对用户需求的评估结论

- “所有私聊渠道启用”可以通过可信 `chat kind` 实现，不需要把 `pico` 特殊化为 internal channel。
- “群聊禁用”必须默认生效，不能只靠文档或提示词；缺失 chat kind 时必须失败关闭。
- 直接修改默认 `memory.db` 不需要额外开放 `PICOCLAW_HOME`；workspace 可写即可。
- 若 `memory.db_path` 是 workspace 外的绝对路径，默认不能直接写；必须由 owner 显式配置维护路径，并接受更高风险。
- 直接改 SQLite 不是安全边界问题，但必须先备份、避免运行中做 schema 变更，并在之后检查 ledger/recovery 状态。

### 3.4 grilling 审查结论（已按推荐方案收口）

按设计树逐项收敛后，已确认：

| 分支 | 决策 | 落地含义 |
| --- | --- | --- |
| 隔离默认值 | 先 `preferred`，暂不强制 `required` | 有 bwrap 时使用严格隔离；没有时告警并回退。`required` 作为后续加固开关保留 |
| 远程总开关 | 保留 `allow_remote=true` | 是否允许非 internal 渠道由 `allowed_chat_kinds` 继续限制 |
| 私聊范围 | 所有私聊渠道 | Pico Web、Telegram DM、QQ C2C 等 `private` 均默认允许 |
| 群聊策略 | 永久禁止 | `group`/`public` 不进入可配置放行集合，配置校验直接拒绝 |
| MCP | 默认可用 | 不新增全局关闭开关；按现有 MCP server 配置使用，P1 只补隔离与文档披露 |
| 直接 SQLite | 默认库直接维护 | 默认 `<workspace>/memory/memory.db` 可直接写；workspace 外路径必须显式维护路径 |
| SQLite 备份 | 沿用现有备份方案 | 不新增停写模式，继续使用 `.backup` / `VACUUM INTO`、`memory audit` 和 ledger 检查 |
| `run_program` | 仍为可选增强 | 默认关闭；现有 `exec` 是私聊脚本入口，P2 不改变 P0/P1 的默认行为 |

设计树剩下的不是用户策略问题，而是实现细节：preferred 回退告警、MCP host 访问标记、P1 路径修复顺序和 bwrap 预检。这些在下文对应章节按推荐值展开。

## 4. 目标策略

### 4.1 配置草案

```json
{
  "tools": {
    "exec": {
      "enabled": true,
      "allow_remote": true,
      "allowed_chat_kinds": ["private"],
      "allow_network": true,
      "isolation": "preferred",
      "maintenance_paths": []
    },
    "run_program": {
      "enabled": false,
      "allow_remote": true,
      "allowed_chat_kinds": ["private"],
      "allow_network": true,
      "timeout_seconds": 60,
      "allowed_programs": {
        "git": ["status", "diff", "log"],
        "go": ["test", "build", "vet"],
        "sqlite3": ["*"]
      }
    }
  }
}
```

说明：

- `allow_remote` 保留为“是否允许非 internal 渠道”的总开关，默认 `true`；群聊/public 仍由硬性 chat kind 策略拒绝。
- `allowed_chat_kinds` 默认且仅接受 `["private"]`；`group`/`public` 不进入可配置放行集合，配置校验直接拒绝。
- `maintenance_paths` 只影响 exec 的写权限，不改变文件工具权限；默认空。
- `run_program` 默认关闭；现有 `exec` 已覆盖私聊脚本需求，P2 不改变这个默认。
- 不提升配置 schema 版本；新增字段均为可选，旧 `config.json` 继续加载。

### 4.2 策略矩阵

| 来源 | chat kind | exec 默认 | run_program 默认 | 说明 |
| --- | --- | --- | --- | --- |
| CLI / system / subagent | private/internal | 允许 | 允许（若启用） | 本地操作者 |
| Pico Web 私聊 | private | 允许 | 允许（若启用） | 聊天窗口维护脚本 |
| Telegram / QQ / 其他私聊 | private | 允许 | 允许（若启用） | “所有私聊渠道” |
| 群聊 | group | 拒绝 | 拒绝 | 永久拒绝，不可配置开启 |
| 公开频道 / 无 chat kind 的外部上下文 | public | 拒绝 | 拒绝 | 永久拒绝，fail closed |
| cron command，目标 private | private | 允许 | 允许（若启用） | 从任务的 `chat_type` 取得 |
| cron command，目标 group/public | group/public | 拒绝 | 拒绝 | 永久拒绝；旧任务缺少 chat_type 时按 public |

## 5. P0：入口策略与直接 SQLite 可用性

目标：先满足“私聊可用、群聊禁用”，不依赖 bwrap；风险最低，可单独发布。

### P0-1 配置与默认值

- [ ] `pkg/config/config.go`：`ExecConfig` 增加 `AllowedChatKinds []string`、`MaintenancePaths []string`、`AllowNetwork bool`、`Isolation string`
- [ ] `pkg/config/defaults.go`：`AllowedChatKinds=["private"]`；`AllowNetwork=true`；`Isolation="preferred"`（P0 只存储/校验，P1 才执行）
- [ ] 保持 `allow_remote` 字段可加载；不要删除旧字段，避免 0.7.3 式严格字段崩溃
- [ ] 配置校验：只接受 `private`；`group`/`public` 或未知值启动失败，不能通过配置重新开启群聊脚本
- [ ] 补旧配置回归测试：没有 `allowed_chat_kinds` 的 `config.json` 仍可加载，并得到 private-only 默认

### P0-2 ExecTool 的 chat kind 门禁

- [ ] `pkg/tools/shell.go`：`ExecTool` 保存 `allowedChatKinds` 和 `maintenancePaths`
- [ ] `executeRun` 在 channel 检查后增加可信 chat kind 检查
- [ ] kind 来源只使用 `ToolChatKind(ctx)`，不接受模型参数或 `args["chat_kind"]`
- [ ] 缺失 kind：internal channel 视为 private；外部渠道视为 public 并拒绝
- [ ] 群聊/公开是硬拒绝，不读取 `allowed_chat_kinds` 放行；错误信息说明“group/public scripts are permanently disabled”
- [ ] `exec` tool description 明确“private-only by default”

### P0-3 Cron 命令任务

- [ ] `pkg/tools/cron.go`：执行 command job 前，用 `job.Payload.ChatType` 设置 `WithToolChatKind`
- [ ] `group`/`public` 命令任务永久拒绝并写入 `lastError`
- [ ] `private` 命令任务放行；旧任务缺少 `chat_type` 按 public 处理
- [ ] `command_allowed_remotes` 不再能绕过 chat kind；只作为附加的远程允许名单
- [ ] 测试：群内创建/执行的 command job 被拒绝，私聊 command job 通过

### P0-4 直接 SQLite 维护

默认路径 `<workspace>/memory/memory.db` 已位于 workspace 内，P0 只需保证：

- [ ] 相对 `memory.db_path` 解析后仍在 workspace 内时，`sqlite3 memory/memory.db` 可由 private exec 执行
- [ ] `memory.db_path` 是 workspace 外绝对路径时，默认拒绝；错误信息提示 owner 配置 `maintenance_paths`
- [ ] `maintenance_paths` 中的路径必须绝对路径、存在、不能是 `/`、`$HOME`、`PICOCLAW_HOME` 本身；配置时写警告日志
- [ ] 不新增停写/维护模式；沿用现有 `.backup` / `VACUUM INTO` 备份和 `memory audit` 流程
- [ ] 文档要求维护前做 SQLite 一致性备份；不要在运行中的主库上做 schema 变更
- [ ] 维护后检查 `picoclaw memory audit`、`recovery-status`，涉及遗忘时再 `ledger-verify`

### P0-5 测试与文档

- [ ] `pkg/config`：默认值、旧配置、非法 kind、路径校验
- [ ] `pkg/tools`：Pico Web/Telegram DM/QQ C2C 私聊允许；群聊/public 拒绝；空 kind 外部拒绝
- [ ] `pkg/tools`：private 直接 `sqlite3` 默认库；workspace 外库拒绝；`maintenance_paths` 显式放行
- [ ] `pkg/tools`：cron command 的 private/group/legacy 矩阵
- [ ] 更新 `docs/reference/tools_configuration.md`、`.zh.md`
- [ ] 更新 `site/docs/configuration/exec.md` 及中文镜像
- [ ] 更新 `docs/reference/cron.md` 与站点 Cron 页面

**P0 验收**：默认配置下，Pico Web/Telegram 私聊/QQ C2C 可以运行脚本；QQ 群、Telegram 群、公开频道不能；默认 `memory/memory.db` 可直接 sqlite 维护。

## 6. P1：真正的进程与路径边界

目标：即使绕过 deny list，脚本也只能访问允许的目录，不能让配置/安全文件/宿主机 home 暴露。

### P1-1 隔离策略按调用方区分

当前 `isolation.Start()` 被 exec、CLI Provider、MCP、Hook 共用；不能直接把全局 root 设为只读。

- [ ] `pkg/isolation` 增加 `StartOptions` / `ExecPolicy`：
  - `WritablePaths []string`
  - `ReadOnlyRoots []string`
  - `Network bool`
  - `UnsharePID bool`
  - `FailClosed bool`
- [ ] 增加 `StartWithOptions(cmd, policy)`；保留 `Start()` 兼容
- [ ] `pkg/tools/shell.go` 的同步和后台执行改用 exec 隔离策略；`preferred` 下 bwrap 可用时走严格 profile
- [ ] `tools.exec.isolation` 是 exec 专用策略，不要求 `isolation.enabled=true`；`isolation.enabled` 继续控制 CLI/MCP/Hook 的旧 profile
- [ ] CLI Provider、MCP、Hook 暂时保留旧策略，并在文档标注“未收紧”

### P1-2 收紧 Linux bwrap

- [ ] `PICOCLAW_HOME` 不再整体 `rw`；配置、`.security.yml`、`sessions/` 不挂载或只读
- [ ] 只对 workspace、workspace/media、隔离实例 temp 开放 `rw`
- [ ] 默认不挂载宿主机 `~`、`.ssh`、云凭据目录
- [ ] `workspace` 在只读 root 后以 `rw` 覆盖挂载；`memory/` 随 workspace 可写，支持直接 SQLite
- [ ] bwrap 增加 `--unshare-pid`、`--new-session`、`--cap-drop ALL`、`--die-with-parent`
- [ ] exec 默认允许网络；只有 `tools.exec.allow_network=false` 时才添加 `--unshare-net`
- [ ] `preferred` 模式在 bwrap 缺失时告警并回退；`required` 模式 fail closed，不静默降级
- [ ] `preferred` 回退时无法保证 workspace/网络隔离，启动和工具结果必须明确提示当前未隔离
- [ ] Windows 保持 restricted token + Job Object，但明确不是完整文件系统隔离
- [ ] macOS 当前无后端：`required` 模式拒绝并给出手动隔离建议

### P1-3 路径与 workspace 修正

- [ ] `allow_read_paths` / `allow_write_paths` 默认按目录根精确匹配，不再让 `allowed` 匹配 `allowed-other`
- [ ] 如需正则，使用显式 `re:` 前缀，并在文档中标明风险
- [ ] exec 对不存在的路径使用 `resolvePathAgainstExistingAncestor` 解析最长的已存在祖先
- [ ] 解析失败或无法证明在 workspace 内的路径，拒绝执行
- [ ] 不再宣称文本路径检查能防 TOCTOU；TOCTOU 由 bwrap 挂载视图解决
- [ ] 对 `.git` 文件指向外部仓库的情况：优先依赖隔离；未隔离模式下检测并提示/拒绝明显的外部 `gitdir:`
- [ ] 回归测试覆盖 `#3479` 的四个场景

### P1-4 工具旁路一致性

- [ ] 文档明确 `restrict_to_workspace` 只覆盖内置文件工具和 exec，不覆盖 MCP 任意参数
- [ ] MCP 默认可用：不新增全局 MCP 关闭开关；stdio server 继续走 `isolation.Start` 的现有 profile（P1 暂不把 MCP 切到 exec 严格 profile）
- [ ] 文档披露 MCP 参数不受 `restrict_to_workspace` 约束；高风险 host-access MCP server 由 owner 通过 server allowlist/隔离控制，不默认禁用
- [ ] 记录残余风险：MCP 默认可用不等于 MCP 参数已受文件沙箱保护；后续可增加 `host_access` 标记和 per-server policy
- [ ] 群聊的脚本入口永久拒绝；MCP 工具是否暴露给群聊仍按现有 server 配置，但必须在文档中提示 host-access MCP 的风险
- [ ] `edit_file` / `append_file`：始终受 workspace/allow path 约束；`isolation.enabled=true` 不能替代它们
- [ ] 子代理、cron、hooks 使用同一 chat kind 和隔离策略
- [ ] 回归测试覆盖 `#3480` 的 MCP、文件工具、引号命令三个场景

### P1-5 审批完整性

- [ ] 审批请求保存规范化后的 cwd 身份（解析后的绝对路径 + inode/dev，可用时）
- [ ] 执行前校验 cwd 身份未变化；变化则拒绝并要求重新审批
- [ ] hook 重载失败保持旧 hook 或拒绝工具，不能继续无门禁服务
- [ ] 重载响应和健康状态暴露 hook 失败，不能只写日志
- [ ] 审批仅作为附加门禁，不能替代 chat kind 和隔离

### P1-6 测试与文档

- [ ] bwrap 集成测试：不能写 `config.json`，不能读宿主机 home，能写 workspace 和 `memory/memory.db`
- [ ] `preferred` 回退测试：无 bwrap 时产生明确告警，且不会伪装成已隔离
- [ ] 网络默认允许测试；`allow_network=false` 时才不可访问
- [ ] bwrap 缺失时 `required` fail closed；`preferred` 回退告警
- [ ] symlink、allow-path 兄弟目录、`.git` 指针、TOCTOU 回归测试
- [ ] `pkg/isolation/README.md` / `.zh.md`、配置指南、站点对应页面
- [ ] 发布说明：新增隔离依赖、网络默认允许、旧安装升级步骤

## 7. P2：`run_program` 结构化执行

目标：日常脚本操作不经过 shell，降低误用和注入面；它不替代 P1 隔离。

### P2-1 工具实现

- [ ] 新增 `pkg/tools/program.go`
- [ ] 工具名 `run_program`
- [ ] 参数：`program`、`args []string`、`cwd`、`timeout`
- [ ] 使用 `exec.CommandContext(ctx, program, args...)`，绝不调用 `sh -c`
- [ ] 复用 exec 的超时、进程组终止、输出截断
- [ ] 首版不支持 background、PTY、stdin
- [ ] 复用 P1 的严格隔离策略

### P2-2 Allowlist

- [ ] `tools.run_program.allowed_programs`：程序名 → 允许的子命令列表
- [ ] 空 allowlist 表示不允许任何程序；`"*"` 必须显式配置并告警
- [ ] `program` 用 `exec.LookPath` 解析；绝对路径也必须命中 allowlist
- [ ] 首个子命令不在 allowlist 内则拒绝
- [ ] `sh`、`bash`、`python`、`make` 默认不加入 allowlist
- [ ] `sqlite3` 可在 private allowlist 中启用，但仍受 workspace 和隔离约束

### P2-3 注册、工具卡片与签名

- [ ] `pkg/config/config.go`：`ToolsConfig.RunProgram`、`IsToolEnabled("run_program")`
- [ ] `pkg/agent/agent_init.go`：启用时注册 `NewRunProgramTool`
- [ ] `web/backend/api/tools.go`：`toolCatalog`、`applyToolState`
- [ ] `web/backend/api/gateway.go`：`computeConfigSignature` 加入 `run_program`
- [ ] 前端工具库出现可启停卡片（复用现有工具库页面）

### P2-4 测试与文档

- [ ] allowlist 命中/不命中、`sh` 拒绝、参数中的 `|; $()` 作为字面量传递
- [ ] 远程/群聊策略、private 放行
- [ ] cwd 越界、超时、输出截断、进程组终止
- [ ] 配置默认值、旧配置加载、API 工具状态、配置签名
- [ ] `docs/reference/tools_configuration.md` / `.zh.md`
- [ ] `site/docs/configuration/tools.md` / 中文镜像
- [ ] 明确 `run_program` 不是沙箱，allowlist 只限制入口

## 8. 直接 SQLite 维护流程

### 8.1 默认路径

`memory.db_path` 默认 `memory/memory.db`，相对 workspace 解析。因此在默认配置下：

```sh
sqlite3 memory/memory.db "PRAGMA integrity_check;"
```

可由 private exec 直接执行，不需要开放 `PICOCLAW_HOME`。

### 8.2 自定义绝对路径

如果 `memory.db_path` 指向 workspace 外：

- 默认拒绝执行；
- owner 必须显式把该目录加入 `tools.exec.maintenance_paths`；
- 该路径只对 private chat 的 exec 生效，不自动开放给群聊；
- 该目录不能是 `PICOCLAW_HOME`、`/`、`$HOME` 或包含 `config.json`/`.security.yml` 的目录；
- 启动日志和工具结果要提示“维护路径已开放”。

### 8.3 数据一致性

直接改 SQLite 不是普通的文件编辑：

- 沿用现有备份方案：维护前使用 `.backup` 或 `VACUUM INTO` 生成一致性快照，不能复制运行中的 `.db` 文件。
- 不新增强制停写/维护模式；是否停 gateway 由 owner 根据操作类型决定，schema 变更和批量修复仍建议停写。
- schema 变更、批量修复建议先停 gateway 或停写；运行中只做 SQLite 支持的并发读写。
- `forget-ledger.db` 与主库没有共同原子事务；涉及遗忘数据时必须先备份账本，维护后执行 `ledger-verify` 和 `recovery-status`。
- 维护后运行 `picoclaw memory audit`/完整性检查；不要把“脚本退出 0”当作数据一致。
- 维护脚本应在 workspace 内执行，避免把临时 DB、WAL、SHM 写到 `/tmp` 或宿主机 home。

## 9. 测试矩阵

| 场景 | P0 | P1 | P2 |
| --- | --- | --- | --- |
| Pico Web 私聊执行 `pwd` | 允许 | 在 bwrap 内允许 | run_program 允许（若 allowlist） |
| Telegram/QQ 私聊执行脚本 | 允许 | 隔离后允许 | 同左 |
| QQ/Telegram 群执行脚本 | 拒绝 | 拒绝 | 拒绝 |
| 公开频道/缺失 chat kind | 拒绝 | 拒绝 | 拒绝 |
| 私聊直接 sqlite 默认库 | 允许 | workspace rw | sqlite3 allowlist |
| workspace 外 sqlite | 拒绝 | 拒绝或显式维护路径 | 同左 |
| 引号绕过 deny（`t'o'uch`） | 不能作为安全证明 | 隔离限制影响面 | run_program 无 shell |
| allow-path 兄弟目录 | 不宣称安全 | 修复/测试 | 同左 |
| symlink 新文件 | 不宣称安全 | bwrap 修复 | 同左 |
| MCP 读写 workspace 外 | 文档披露 | 默认限制/隔离 | 同左 |
| 审批 hook 重载失败 | 不适用 | fail closed | 同左 |

## 10. 兼容、回滚与发布

### 10.1 兼容

- 配置仍为 schema v3；只增加可选字段，不删除旧字段。
- 旧 `config.json` 没有 `allowed_chat_kinds` 时按 private-only 处理；这会让群聊脚本立即失效，属于预期的安全默认变化。
- `allow_remote` 保持 `true`；群聊/public 由硬性 chat kind 策略永久拒绝，不能通过该字段重新开启。
- 自定义 `memory.db_path` 在 workspace 外的用户需要显式维护路径；默认不放开。
- Windows/macOS 隔离能力不同；不能把 Linux 的 bwrap 行为宣传成跨平台能力。

### 10.2 回滚

- P0 回滚：恢复旧版二进制即可；配置新增字段不会被旧版本读取。
- P1 回滚：关闭 `tools.exec.isolation` 或 `isolation.enabled` 会降低安全性，必须在 release note 中明确警告。
- P2 回滚：关闭 `tools.run_program.enabled`，不影响 `exec` 和既有任务。

### 10.3 建议拆分

1. `feat(exec): private-only scripts and direct sqlite maintenance`（P0）
2. `fix(security): workspace and exec path guards`（P1 路径）
3. `feat(isolation): strict exec profile`（P1 bwrap/网络）
4. `fix(security): approval hook fail-closed and cwd binding`（P1 审批）
5. `feat(tools): add run_program allowlist tool`（P2）
6. 文档与站点同步提交

## 11. 已确认决策与后续观察

### 11.1 已确认

1. P1 隔离默认先 `preferred`，有 bwrap 时使用严格 profile；`required` 保留给后续加固。
2. `allow_remote` 保持 `true`，由 `allowed_chat_kinds` 限制；群聊/public 仍永久拒绝。
3. MCP 默认可用，不新增全局关闭开关；通过 server allowlist、隔离和文档披露控制风险。
4. 群聊/public 永久禁止脚本，`allowed_chat_kinds` 不接受 `group`/`public`。
5. 直接 SQLite 维护沿用现有备份方案，不新增强制停写模式。
6. `tools.exec.allow_network` 默认 `true`；网络隔离是可选加固，默认不屏蔽搜索、图片、语音等联网功能。

### 11.2 后续观察

- `preferred` 回退时无法保证隔离，后续版本应评估默认切到 `required`。
- MCP server 是否增加 `host_access` 标记，避免把可读写宿主机的 server 暴露给群聊。
- P1 路径修复与 bwrap 预检的发布顺序，以及 Windows/macOS 的明确能力提示。
- `run_program` allowlist 的默认值需要根据真实使用反馈再调整；首版保持关闭。

## 12. 实施状态（2026-12-04）

已落地：

- P0：`tools.exec.allowed_chat_kinds`、private-only 门禁、group/public 永久拒绝、cron command 继承 `chat_type`、`maintenance_paths` 与默认 SQLite 维护。
- P1：exec 专用严格 bwrap profile（`preferred/required/off`）、root 只读/workspace 可写、默认允许网络（`allow_network=false` 才隔离）、`--unshare-pid`/`--cap-drop ALL`/`--new-session`、路径根精确匹配与 symlink 祖先解析、hook 重载失败 fail-closed、审批后 cwd 身份绑定。
- P2：`run_program` 结构化 argv、程序/子命令 allowlist、工具卡片、配置签名与测试。

仍未作为本批代码强制的边界：

- MCP 参数级文件隔离仍不存在；按用户决策 MCP 默认可用，只能通过 server allowlist、隔离和文档披露降低风险。
- `edit_file`/`append_file` 仍是主进程内工具，`isolation` 不覆盖它们；它们继续依赖 `restrict_to_workspace`/allow paths。
- `preferred` 模式在 bwrap 缺失时会回退为未隔离执行，必须关注启动告警；后续应评估切换 `required`。

### 12.1 2026-12-05 策略调整：workspace 内放开删除

用户要求 workspace 内部具备完整管理权限，同时限制 agent 进入其他目录，并保护 `workspace/memory`：

- 从默认 deny list 移除 `rm -r/-f` 与 `chmod` 规则；`rm -rf` 不再全局拦截。仅保留 `rm -rf /` 和 `rm -rf /*` 的系统级拦截，以及原有的磁盘、提权、进程、包管理、外发类规则。
- 强化 workspace 边界：展开 `~`、`$HOME`、`$PWD` 后再校验；拦截裸 `/`、裸 `..`；校验 `cd`/`pushd`/`popd` 目标；校验 `git/make/tar/env/hg/svn/ninja -C`。
- 新增 `workspace/memory`（以及自定义 `memory.db_path` 所在目录）删除保护：允许 `sqlite3` 修改，拒绝直接 `rm`/`rmdir`/`unlink`/`shred`/`truncate`、`mv`、覆盖写、`find -delete`、`rsync` 覆盖、`sh -c` 内嵌命令和 Python `rmtree` 等；父目录同样受保护。
- 该保护仍是命令级启发式，不是进程沙箱；脚本内部自行调用删除 API 仍可能绕过，不能替代 private-only、workspace 路径校验和 bwrap strict profile。
