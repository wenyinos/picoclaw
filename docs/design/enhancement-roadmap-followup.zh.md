# PicoClaw 增强路线图与后续执行方案

> 文档状态：Wave 1（1.0–1.4）已全部完成并随 v1.3.0 发布（PR CI 51707906606 6/6 与 build CI 51707863244 2/2 全绿）；v1.3.1 已补充交付 DeepSeek 图片搜索/以图搜图与 IM 统一引用消息；Wave 2–4 留待后续单独立项
> 代码基线：`v1.3.1`（含 `v1.3.0` Wave 1 提交与 `v1.3.1` 图片搜索/引用消息提交）
> Schema 约束：主库 Schema v4、配置 Schema v3 不变（无迁移链）
> 关联文档：[code-audit-remediation-followup.zh.md](./code-audit-remediation-followup.zh.md)、[im-reply-reference-followup.zh.md](./im-reply-reference-followup.zh.md)
> 适用对象：开发、评审与发布人员

## 0. 结论与全局硬约束

**Wave 1（1.0–1.4 与后台配置页补齐）已全部完成并随 `v1.3.0` 发布**（PR CI `51707906606` 6/6 与 build CI `51707863244` 2/2 全绿）；**`v1.3.1` 另行交付 DeepSeek 图片搜索/以图搜图与 IM 统一引用消息**。**Wave 2、Wave 3、Wave 4 均为后续执行方案，本文不代表相关功能已实现。**

全局硬约束（所有波次共同遵守）：

1. **零主库 Schema 迁移**：主库保持 Schema v4、配置保持 Schema v3，不新增迁移链，不删除或重命名已发布 JSON 配置字段。
2. **严禁 SILK 出站**：遵循 `AGENTS.md` 硬约束，禁止重新引入 SILK 出站编码。
3. **严守 S-4 既有取舍**：遵守 [code-audit-remediation-followup.zh.md](./code-audit-remediation-followup.zh.md) 中的 S-4 决策，**不重加更新器 minisign 签名校验**。
4. **零多余权限配置**：不新增 `owner_only` 或细粒度子动作审批规则配置，复用既有 `ChatType`（`bus.IsPrivateChatType`）与 `tools.approval`。
5. **本地禁编译与验收路径**：禁止在本机执行 `go build`、`go test`、`make build`、`make test`；本地仅做只读核查、`gofmt -e`、`git --no-pager diff --check`、`golangci-lint`（`run`/`fmt`）、前端离线 `eslint`/`prettier`/`tsc --noEmit` 与 `./scripts/lint-docs.sh`。完整构建、全量单测与 `-race` 统一由 GitHub CI（`build.yml` 与手动触发 `pr.yml`）验收。
6. **高风险操作审批**：涉及 `go.mod` / `package.json` 依赖变更、公共 API 签名变更、跨 5 个以上文件重构或核心调度/认证/数据库改动前，必须先输出 RISK AUDIT 报告并取得明确授权。

---

## 1. 源码核实纠偏基准（6 条防踩坑记录）

以下结论均来自全仓源码逐行核实，后续各波次立项与实施必须以此为准：

1. **更新器不重加签名（S-4）**：[code-audit-remediation-followup.zh.md](./code-audit-remediation-followup.zh.md) 已记录移除 minisign 以避免发布摩擦；`pkg/updater/updater_apply.go` 已自动保留 `<exe>.old`。Wave 3.2 仅接入 `/api/update` 与基于 `.old` 的一键回滚，不引入签名校验。
2. **沟通偏好提案不走 Evolution**：`pkg/evolution/draft_review.go` 无人工审批门禁（`mode=apply` 直接写文件），且 `pkg/evolution/authorization.go` 显式禁止私聊记录发给外部 LLM。Wave 4.2 沟通偏好提案必须走 `memstore` + 既有 `memory_change_plans` 审批表，禁止塞入 Evolution。
3. **多域伴侣状态无需升 Schema v5**：`pkg/memstore/store.go` 的 `relationship_state` 表已包含 `domain_id` 列且主键为 `TEXT`。非默认域将物理 `key` 编码为 `d:<domain_id>:<logical_key>` 即可在 Schema v4 零迁移下隔离多域状态。
4. **Launcher 与 Gateway 为独立进程**：实时日志流、`RuntimeEventBus` 事件与全链路 Token 用量观测不能在 `web/backend` 直读内存，必须经由 Gateway 鉴权 HTTP/SSE 代理转发至 Dashboard。
5. **Anthropic 协议分叉与流式冷却丢失**：`protocol == "anthropic"` 实际走 `openai_compat`，仅 `anthropic-messages` 走 `pkg/providers/anthropic_messages` 原生包。`pkg/agent/pipeline_streaming.go` 在首包前无可见输出失败时未调用 `MarkFailure`，退回 `FallbackChain` 会重复非流式重打同一主候选；`pkg/agent/agent.go` 热重载会清空内存中的 5h–24h Billing 冷却状态。
6. **依赖与附件能力边界**：
   - `go.mod` 已包含 `golang.org/x/text`，`web_fetch` 非 UTF-8 网页转码**零新依赖**。
   - OOXML（DOCX/XLSX/PPTX）可用标准库 `archive/zip` + `encoding/xml` **零新依赖**提取文本。
   - WebP/BMP 解码已在 `v1.3.0`（Wave 1.4）引入官方扩展库 `golang.org/x/image v0.49.0`；后续 Wave 2–3 均为 0 新依赖。
   - Pico Web 出站非图片附件已在 `pkg/channels/pico/pico.go` 打通，仅缺**入站**非图片附件上传。

---

## 2. Wave 1 已完成范围（v1.3.0 交付）

| 子项 | 状态 | 范围与核心要点 | 关键源码锚点 | 配置 / 依赖 / Schema |
|---|---|---|---|---|
| **1.0 按渠道独立 DM 配对码** | **已完成（PR CI 全绿）** | 提交 `89c15a17`、`2a277998`（run `51697861272` 全绿）。新增 `dm_policy`（默认 `pairing`，豁免 `pico`/`pico_client`/`maixcam`/`mqtt`/`slack_webhook`/`teams_webhook`）、`PICOCLAW_HOME/state/pairing.json`（`0600` + `resourcelock` + `mtime` 热重载）、5 语言 `pairing.dm_prompt` 引导文案、19 个 IM 渠道入口前置拦截（不下载附件、不写持久会话表）、Dashboard 渠道页批准/拒绝/撤销。 | `pkg/config/config_channel.go`、`pkg/bottext/bottext.go`、`pkg/channels/pairing.go`、`pkg/channels/base.go`、`web/backend/api/channel_pairing.go`、`web/frontend/src/components/channels/channel-pairing-panel.tsx` | +1 可选字段 `dm_policy` / **0 依赖** / **0 Schema** |
| **1.1 命令作用域保护** | **已完成（CI 全绿）** | 提交 `8e5183ff`、`5ff21293`（PR CI `51704355217` 全绿）。内建 `DirectOnly bool` 拦截 14 个高危/跨会话命令（`reload`/`model`/`switch`/`workspace`/`delivery`/`session`/`subagents`/`list`/`show`/`check`/`use`/`batch`/`send`/`cancel`）；封堵 `applyExplicitSkillCommand` `/use` 绕过与 `batch_input.go` 空 `ChatType` fail-open；补齐飞书卡片回调 `ChatType`；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单隐藏 `DirectOnly` 命令。 | `pkg/commands/definition.go`、`pkg/commands/request.go`、`pkg/commands/executor.go`、`pkg/commands/cmd_session.go`、`pkg/agent/agent_command.go`、`pkg/agent/batch_input.go`、`pkg/channels/feishu/menu.go`、`pkg/channels/qq/menu.go`、`pkg/channels/telegram/command_registration.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.2 工具审批去盲批 + 缺陷修复 + IM 原生按钮** | **已完成（CI 全绿）** | 提交 `8e5183ff`（PR CI `51704355217` 全绿）。扩展 `ApprovalPrompter.SendApproval(..., summary string)`（白名单参数键摘要 + 敏感键掩码 + URL query/userinfo 脱敏 + `FilterSensitiveData` + 截断）；修复文本回退丢 `InboundContext`（防 WeCom 提前终结轮次）、Discord `approvalRequesters` 超时泄漏（共享 `ApprovalRequesterStore`）、并发 `byChat` 覆盖与 `DetectCapabilities` 自动推导；补齐 Telegram（`CallbackQuery` + 分域只读校验）、飞书（无条件注册卡片回调 + `UserID > OpenID` 对齐 + 原地更新卡）、QQ（`dto.TextMsg` + `PermissionTypeSpecifyUserIDs` + `ClickLimit: 1` + 自动降级）原生按钮（统一经 `PublishDirectInbound` 绕过 `HandleInboundContext`）。 | `pkg/agent/approval.go`、`pkg/channels/approval_store.go`、`pkg/channels/capabilities.go`、`pkg/channels/discord/approval.go`、`pkg/channels/telegram/approval.go`、`pkg/channels/feishu/approval.go`、`pkg/channels/qq/approval.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.3 群历史 / 企微多实例 / 审计并发收口** | **已完成（CI 全绿）** | 提交 `8e5183ff`、`5ff21293`（PR CI `51704355217` 全绿）。6 个渠道 + `whatsapp_native` 在 `ShouldRespondInGroup` 早退前旁路落库群历史；解除 `grouphistory/store.go` 7 通道硬编码（修钉钉与多 Bot 别名），撤掉 `weixin` 误声明；修复 `wecom`/`wecomapp` 硬编码 `Name()` 与 `wecom` 跳群触发及实例 `reqid_store` 隔离；收口 5 项审计遗留（C-2 `resourcelock` `ReleaseErr`、C-4 `cron` `runningJobs` 单一所有权、G-4/G-5/G-10 共享 `BoundedCache`）。 | `pkg/grouphistory/store.go`、`pkg/channels/bounded_cache.go`、`pkg/channels/wecom/wecom.go`、`pkg/channels/wecomapp/wecomapp.go`、`pkg/resourcelock/lock.go`、`pkg/cron/service.go`、`pkg/channels/qq/qq.go`、`pkg/channels/weixin/quota.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.4 WebP / BMP 解码修复** | **已完成（CI 全绿）** | 提交 `ac14d1d7`（PR CI `51704355217` 全绿）。引入官方 `golang.org/x/image v0.49.0`（仅使用 `webp` 与 `bmp` 子包）注册解码，打通 `send_image`/`generate_image`/`load_image` 与入站图像素头校验；`PrepareModelImage` 对 `image/bmp` 强制转码 JPEG（同步修复 `maxBytes <= 0` 与编码失败 fail-closed）；更新 `load_image.go` 文案与 `image_policy_test.go`（动画 WebP 仍返回不支持并自动回退 GIF/PNG/JPG）。 | `go.mod`、`go.sum`、`pkg/media/image_policy.go`、`pkg/media/image_policy_test.go`、`pkg/tools/fs/load_image.go` | **0 配置** / **+1 官方依赖 `golang.org/x/image`** / **0 Schema** |

> 备注：Wave 1.2（`ApprovalPrompter` 公共接口签名变化）与 Wave 1.4（引入 `golang.org/x/image v0.49.0`）的 RISK AUDIT 均已获批并随 `v1.3.0` 完成；Pico Web 原生审批按钮因涉及前后端约 16 个文件且须处理 `typing.stop` 副作用，仍拆至 **Wave 3.4** 独立落地。

---

## 3. 后续执行方案：Wave 2（模型降本提速、伴侣隐私闭环与工具提效）

### 3.1 2.1 Anthropic 原生流式 + 跨 Provider Prompt Cache + 流式熔断

- **目标**：降低多轮对话与长上下文调用成本和首字延迟，消除流式失败重打主候选与热重载丢失长冷却的问题。
- **核心源码锚点**：
  - `pkg/providers/anthropic_messages/provider.go`
  - `pkg/providers/httpapi/gemini_provider.go`
  - `pkg/agent/pipeline_streaming.go`
  - `pkg/agent/agent.go`
- **实施方案**：
  1. 为 `anthropic_messages` 补齐 SSE 流式解析、`SystemParts` / `cache_control` 透传以及缓存读写 Token 计数（兼容端点如 `alibaba-coding-anthropic` 需保留开关控制是否启用 `cache_control`）。
  2. 为 `gemini_provider.go` 补充缓存 Token 计数解析，对齐统一用量字段。
  3. 在 `pipeline_streaming.go` 首包前接入 `FallbackChain` 冷却/限流判断；当流式在无可见输出时失败，立即调用 `MarkFailure`，防止回退链路重复非流式请求同一故障主候选。
  4. 将 Billing 级长冷却（5h–24h）落盘至轻量状态文件，修复 `agent.go` 热重载清空冷却的问题。
- **已核实坑点**：`protocol == "anthropic"` 实走 `openai_compat`，改造前须确认目标端点实际走哪条 Provider 路径。
- **配置 / 依赖 / Schema 影响**：仅需极低可选兼容开关（关闭兼容端点缓存标记）；**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：SSE 正常/中断/限流模拟单测、无可见输出失败不重复重打断言、热重载后冷却保留断言、GitHub CI 全量单测与 `-race`。

### 3.2 2.2 伴侣隐私、长程摘要与多域零迁移隔离

- **目标**：补齐无痕会话与 Evolution 遗忘闭环，激活 Seahorse 多 Agent 隔离与独立摘要模型，并在 Schema v4 零迁移下隔离多域伴侣状态。
- **核心源码锚点**：
  - `pkg/agent/context_seahorse.go`
  - `pkg/seahorse/short_compaction.go`
  - `pkg/evolution/`（`task-records.jsonl` 清理接口）
  - `pkg/agent/turn_coord.go`
  - `pkg/memstore/store.go`
  - `pkg/proactive/`（`Registry`）
- **实施方案**：
  1. 新增 `/incognito` 无痕会话模式：不写长期记忆、不记录常规会话历史，并同步屏蔽 `turn_coord.go` 发往 Evolution 的事件。
  2. 为 `evolution` 实现 `MessageCleaner`，将 `state/evolution/task-records.jsonl` 纳入 `runForgetCleanup` 遗忘清理闭环。
  3. Seahorse 启用已定义但此前被丢弃的 `ContextManagerConfig`，实现按 Agent 隔离 SQLite 库、支持独立廉价 `summary_model` 与伴侣对话摘要模板；同步修复 `short_compaction.go` 异步 condensed 压缩丢失 `sessionKey` 的 Bug。
  4. 伴侣状态表 `relationship_state` 在非默认域采用物理 key 编码 `d:<domain_id>:<logical_key>` 实现逻辑隔离（不改表结构）；复用 `proactive.Registry` 扩展多目标主动关怀。
- **配置 / 依赖 / Schema 影响**：**0 顶层新增配置**（复用 `context_manager_config` / `domain_routes`）；**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：无痕轮次结束后验证记忆库/会话/Evolution 均无新增记录；遗忘重放后验证 `task-records.jsonl` 对应条目清除；多域伴侣状态互不串扰；异步 condensed 压缩保留 `sessionKey`。

### 3.3 2.3 Cron + 持久化待办 + Outbox / 身份贯通

- **目标**：补齐定时任务与待办工具的完整可用性，完善出站失败重试与跨平台身份一致性。
- **核心源码锚点**：
  - `pkg/cron/`、`pkg/tools/`（cron 工具）与前端 Cron 弹窗
  - `pkg/tools/integration/todo.go`
  - `pkg/channels/`（outbox 与 `MediaResultSender`）
  - `pkg/identity/` 与 `Session.IdentityLinks`
- **实施方案**：
  1. `cron` 工具与前端弹窗补齐 `tz`、`at_time`、`include_disabled`、`gronx` 入库语法校验、`run_now` 立即触发与执行历史查询。
  2. 将 `todo.go` 内存态改为落盘持久化（原子写 + 跨进程安全），重启后保留待办清单。
  3. Outbox 补齐运行期退避重放与 `/outbox` 管理命令；为 Telegram、飞书、微信、Discord 补齐 `MediaResultSender`（与现有 `unknown/partial` 不自动重放的安全约束保持一致）。
  4. 将 `Session.IdentityLinks` 贯通至白名单判定、审批人校验与记忆主体映射，新增只读 `/whoami` 命令便于排查当前规范化身份。
- **配置 / 依赖 / Schema 影响**：**0 新配置**；**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：非法 cron 表达式入库拒收、跨重启 `todo` 保留、Outbox 退避重放且不重放 `unknown/partial`、`IdentityLinks` 关联身份一致性单测。

### 3.4 2.4 零依赖多模态小修

- **目标**：用现有依赖和标准库补齐网页编码、常见 Office 文档提取及已有音视频 Provider 纳管。
- **核心源码锚点**：
  - `pkg/tools/`（`web_fetch`）
  - OOXML 解析辅助（标准库 `archive/zip` + `encoding/xml`）
  - 现有 `WhisperTranscriber`、`OpenAITTSProvider` 与语音配置页
- **实施方案**：
  1. `web_fetch` 复用 `go.mod` 中已有的 `golang.org/x/text`，自动识别并转码 GBK/Shift-JIS 等非 UTF-8 网页。
  2. 新增零依赖 OOXML 文本提取工具，支持读取 DOCX / XLSX / PPTX 核心正文与表格文本（须设解压字节上限防 zip bomb）。
  3. 将源码中已存在但未进统一配置的 `WhisperTranscriber` 与 `OpenAITTSProvider` 纳管进既有语音配置体系。
- **配置 / 依赖 / Schema 影响**：复用已有 `x/text` 与标准库，**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：非 UTF-8 编码 fixture 正确解码、超大压缩比 OOXML 被安全拦截、常见 DOCX/XLSX/PPTX 正常提取文本。

---

## 4. 后续执行方案：Wave 3（自托管运维、可观测性与 Pico Web 体验）

### 4.1 3.1 CLI 预检与无头运维

- **目标**：补齐无头部署与故障排查所需的一站式 CLI 能力。
- **核心源码锚点**：
  - `pkg/config/diagnostics.go`
  - `cmd/picoclaw/` 各子命令包
- **实施方案**：
  1. 复用 `diagnostics.go` 增加 `config validate`、脱敏 `config show`（严禁回显密钥）与全链路 `doctor`（检测 `ffmpeg`、`bwrap`、`bili`、`xhs` 等依赖矩阵）。
  2. 补齐 `gateway status|reload|stop`、`channel list|test`、`model test|remove`、`memory backfill-embeddings|search`。
- **配置 / 依赖 / Schema 影响**：**0 新配置** / **0 新依赖** / **0 Schema 变更**。
- **验收要点**：`config show` 脱敏回归测试、`doctor` 缺依赖时输出明确状态与提示、非法配置 `config validate` 返回非零退出码。

### 4.2 3.2 Dashboard 运维、更新回滚与 MCP / 审计闭环

- **目标**：将后端已具备的更新、记忆审计导出、MCP 与隔离状态完整接到 Web 控制台。
- **核心源码锚点**：
  - `pkg/updater/updater_apply.go`、`web/backend/api/update.go`
  - `pkg/health/server.go`
  - `/api/memory/ops`、`/api/memory/export` 前端页面
  - MCP 客户端与 `.artifacts/mcp/`
- **实施方案**：
  1. 前端接入既有 `/api/update` 与基于 `<exe>.old` 的一键回滚（**严守 S-4，不增加签名校验**）。
  2. 备份管理增加浏览器端归档上传/下载（保留现有累计解压预算与路径校验）。
  3. 将 `health/server.go` 静态检查改为动态依赖探针（`/ready`）。
  4. 前端接入既有 `/api/memory/ops` 与 `/api/memory/export` 审计导出，增加配置热重载触发按钮与 `bwrap` 隔离状态卡片。
  5. MCP 客户端补齐 `ToolListChangedHandler` 动态刷新、控制台调试面板以及 `.artifacts/mcp/` TTL 自动清理。
- **配置 / 依赖 / Schema 影响**：**0 新配置** / **0 新依赖** / **0 Schema 变更**。
- **验收要点**：回滚失败恢复原二进制断言、动态 `/ready` 探针随依赖故障翻转、审计导出脱敏无泄露、`.artifacts/mcp/` 过期清理单测。

### 4.3 3.3 全链路 Token 账本、预算熔断与 SSE 实时观测

- **目标**：打通主循环及全部后台 LLM 调用的成本统计、预算控制与实时运行观测。
- **核心源码锚点**：
  - `pkg/agent/`（`turnState.tokenBudget`）
  - 全部后台 LLM 调用点（抽取、Seahorse 摘要、Evolution、生图提示词润色）
  - Gateway HTTP/SSE 路由、`web/backend/api/` 代理与前端观测页
- **实施方案**：
  1. 真正落地 `turnState.tokenBudget` 扣减逻辑。
  2. 新建**独立 SQLite 用量账本库**（不改主库 Schema v4），聚合主循环多轮工具及所有后台 LLM 调用 Token 用量，支持按日/月/渠道/模型统计及超限熔断或降级。
  3. 通过 Gateway 鉴权 HTTP/SSE 代理向 Launcher Dashboard 提供实时日志流（筛选、下载、历史回看）与 `RuntimeEventBus` 用量/事件追踪面板（严禁 `web/backend` 试图直读 Gateway 内存）。
- **配置 / 依赖 / Schema 影响**：需少量可选预算/单价配置；**0 新依赖**；**0 主库 Schema 变更**（使用独立账本库）。
- **验收要点**：跨多轮工具与后台调用账本汇总准确、预算触发熔断/降级可验证、未鉴权 SSE 连接返回 401。

### 4.4 3.4 Pico Web 聊天深化 + 原生审批按钮

- **目标**：提升内置 Web 聊天的日常效率，并独立落地与旧客户端兼容的原生审批卡片。
- **核心源码锚点**：
  - `pkg/channels/pico/pico.go`
  - `web/frontend/public/site.webmanifest`
  - Pico 聊天前后端组件（约 16 个文件）
- **实施方案**：
  1. 补齐会话搜索、重命名、Markdown/JSON 导出、消息编辑重发、Fork 分支以及**入站**非图片附件上传（出站已打通）；修复 `site.webmanifest` 占位符文案（`MyWebSite`）。
  2. 独立落地 Pico 原生审批按钮：复用 `message.create` 携带可读文本 + `kind: "approval"`（兼容旧客户端降级显示）；审批回调走独立 `/approval` 端点直投 bus，规避误触发 `typing.stop` 副作用；补齐决断态 `message.update` 广播与断线重连 pending 重放。
- **配置 / 依赖 / Schema 影响**：**0 新配置** / **0 新依赖** / **0 Schema 变更**。
- **验收要点**：旧版消息渲染向后兼容、审批点击不中断主轮次、重连后 pending 卡片仍可正常操作与同步已决态。

---

## 5. 后续执行方案：Wave 4（按需单点立项的产品扩展池）

Wave 4 涉及新增产品配置、独立子系统或可选外部依赖，不建议整包推进，应按实际需求**单点立项**：

### 5.1 4.1 主动关怀勿扰时段（Quiet Hours）+ 承诺/纪念日闭环

- 仅在单一配置位置新增勿扰时段（起止时间 + 时区）。
- 打通 `memory_commitments` 自动提议流程，为 `memory` 工具补齐 `event_at` 入参，实现纪念日/承诺节点主动关怀扫描（须严格遵守勿扰时段与心跳 private/direct 限制）。

### 5.2 4.2 沟通偏好提案 + 情感意图路由

- **沟通偏好提案**：基于 `memstore` + 既有 `memory_change_plans` 审批流生成偏好变更提案（owner 在控制台批准后生效），**绝不走 Evolution**（见第 1 节第 2 条）。
- **情感意图感知模型路由**：增加可选路由配置按复杂度/情感意图切换模型；顺带修复纯图片消息漏判 `HasAttachments` 的问题。

### 5.3 4.3 高频外延工具与重配置项（按需选用）

| 方向 | 依赖 / 配置评估 | 实施备注 |
|---|---|---|
| **本地文档独立 RAG 知识库** | 复用 sqlite + 现有分块/Embedding 管线，独立库不改主库 v4 | 与伴侣长期记忆物理隔离 |
| **RSS 订阅摘要** | 标准库 `encoding/xml` 零新依赖，需增加订阅源配置 | 抓取须沿用既有 SSRF 防护 |
| **OpenAI 兼容生图 / 图生图编辑** | 复用现有 `openai-go/v3`，需增 Provider 配置 | 凭据只写 `.security.yml` |
| **视频抽帧 + 音轨转写** | 复用本机 `ffmpeg`（零 Go 新依赖），需设体积与超时上限 | 输出限制在 workspace 内 |
| **PDF 解析 / 无头浏览器** | 需引入新依赖或外部运行时 | 动工前单独评估镜像体积与安全边界 |
| **CalDAV 日历 / S3 或 WebDAV 异地备份** | 需外部服务凭据与同步策略配置 | 凭据只写 `.security.yml`，备份沿用校验约束 |
| **上下文感知群聊自动回复** | 需新增 5–7 个限频与阈值字段 | 防止群聊刷屏与平台风控 |
| **多 Agent 可视化编辑页** | 0 新依赖，完善 `agents.list` Dashboard UI | 保存沿用配置写锁与校验 |
| **Matrix E2EE 验证 UX** | 补设备验证、密钥备份/SSSS 与交叉签名交互 | 保留现有加密收发基线 |

---

## 6. 跨波次总览表与风险审批清单

| 波次 | 子项 | 状态 | 配置增量 | 依赖增量 | 主库 Schema | 事前审批重点 |
|---|---|---|---|---|---|---|
| **Wave 1** | 1.0 DM 配对码 | **已完成（CI 全绿）**（`89c15a17`、`2a277998`） | +1 `dm_policy` | 0 | v4 不变 | 已获批完成 |
| **Wave 1** | 1.1 命令 `DirectOnly` | **已完成（CI 全绿）**（`8e5183ff`、`5ff21293`） | 0 | 0 | v4 不变 | 已获批完成 |
| **Wave 1** | 1.2 审批去盲批 + IM 按钮 | **已完成（CI 全绿）**（`8e5183ff`） | 0 | 0 | v4 不变 | 已获批完成 |
| **Wave 1** | 1.3 群历史 / 企微 / 审计收口 | **已完成（CI 全绿）**（`8e5183ff`、`5ff21293`） | 0 | 0 | v4 不变 | 已获批完成 |
| **Wave 1** | 1.4 WebP / BMP 解码 | **已完成（CI 全绿）**（`ac14d1d7`） | 0 | +`golang.org/x/image` | v4 不变 | 已获批完成 |
| **Wave 2** | 2.1–2.4 | 后续方案 | 极低（仅 2.1 可选兼容开关） | 0 | v4 不变 | 流式回退与 `IdentityLinks` 鉴权路径确认 |
| **Wave 3** | 3.1–3.4 | 后续方案 | 仅 3.3 预算配置 | 0 | v4 不变（3.3 独立账本库） | 跨进程 SSE 代理鉴权与 Pico 协议变更确认 |
| **Wave 4** | 4.1–4.3 | 后续扩展池 | 按子项立项 | 按子项评估 | v4 不变 | 每项单独立项评估 |

### 统一验收门槛

每个切片完成后均须执行：
1. 本地纯静态检查：`gofmt -e`、`golangci-lint fmt`、`golangci-lint run --build-tags=stdjson,goolm --new-from-rev=v1.3.1`、`golangci-lint run --no-config --build-tags=stdjson,goolm --default=none --enable=rowserrcheck,ineffassign,wastedassign,unused,nosprintfhostport,unconvert,musttag --new-from-rev=v1.3.1`；涉及前端时执行离线 `prettier --check`、`eslint` 与 `tsc --noEmit`；涉及文档时执行 `./scripts/lint-docs.sh`。
2. 远端 GitHub Actions 验收：推送触发 `build.yml`（集成测试 + 全平台核心编译）；并在完成完整波次或涉及核心包/前端改动后手动触发 `pr.yml`（全量 `go test` + 核心包 `-race` + 前端检查构建 + Docker/Launcher 镜像构建 + `govulncheck`）。
