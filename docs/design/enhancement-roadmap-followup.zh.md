# PicoClaw 增强路线图与综合实施计划（Phase 1 → Phase 6）

> 文档状态：Wave 1（1.0–1.4）已随 `v1.3.0` 发布；`v1.3.1` 已交付 DeepSeek 图片搜索/以图搜图与 IM 统一引用消息；**Phase 1 → Phase 6 全部 14 个子项已于 `v1.3.5` 完成并经 GitHub Actions CI 全绿验收（PR CI `51950761571` 6/6、`build` `51950761153`、`Deploy Pages` `51948965326`）**；Wave 4.3 长期扩展池仍按需单独立项
> 代码基线：`v1.3.5`（基于 `v1.3.1` `81d9795b` → `957b6645`）
> Schema 约束：主库 `memory.db` 保持 Schema v4、配置保持 Schema v3（无迁移链）；仅允许两处主库外独立存储扩展（Phase 2C 独立遗忘账本 `forget-ledger.db` 多密钥环/撤回表、Phase 5A 独立 `token-usage.db`）
> 关联文档：[code-audit-remediation-followup.zh.md](./code-audit-remediation-followup.zh.md)、[im-reply-reference-followup.zh.md](./im-reply-reference-followup.zh.md)、[memory-system-completeness-remediation-plan.zh.md](./memory-system-completeness-remediation-plan.zh.md)
> 适用对象：开发、评审与发布人员

## 0. 结论、全局硬约束与已拍板架构决策

Wave 1（1.0–1.4）已于 `v1.3.0` 交付；**本文第 3 节的 Phase 1 → Phase 6 已全部于 `v1.3.5`（`957b6645`）交付并通过 CI 验收。仅第 4 节的 Wave 4.3 长期扩展池仍为待立项范围，不代表已实现。**

### 0.1 全局硬约束（所有阶段共同遵守）

1. **主库零 Schema 迁移**：主库 `memory.db` 保持 Schema v4、配置保持 Schema v3，不新增迁移链，不删除或重命名已发布 JSON 配置字段。仅允许两处主库外独立存储扩展：
   - Phase 2C：独立遗忘账本 `forget-ledger.db` 新增 `ledger_keys`（多密钥环）与 `origin_retractions`（来源撤回义务）；
   - Phase 5A：新建独立 `<PICOCLAW_HOME>/state/token-usage.db` 用量账本库。
2. **严禁 SILK 出站**：遵循 `AGENTS.md` 硬约束，禁止重新引入 SILK 出站编码。
3. **严守 S-4 既有取舍**：遵守 [code-audit-remediation-followup.zh.md](./code-audit-remediation-followup.zh.md) 中的 S-4 决策，**不重加更新器 minisign 签名校验**。
4. **零多余权限配置**：不新增 `owner_only` 或细粒度子动作审批规则配置，复用既有 `ChatType`（`bus.IsPrivateChatType`）与 `tools.approval`。
5. **本地禁编译与验收路径**：禁止在本机执行 `go build`、`go test`、`make build`、`make test`；本地仅做只读核查、`gofmt -e`、`git --no-pager diff --check`、`golangci-lint`（`run`/`fmt`）、前端离线 `eslint`/`prettier`/`tsc --noEmit`/`check:i18n` 与 `./scripts/lint-docs.sh`。完整构建、全量单测与 `-race` 统一由 GitHub CI（`build.yml` 与手动触发 `pr.yml`）验收。
6. **高风险操作审批**：涉及 `go.mod` / `package.json` 依赖变更、协议默认路由变更、独立账本表结构与备份证明、公共 API/WS 协议签名变更、跨 5 个以上文件重构或鉴权/外发策略改动前，必须先输出 RISK AUDIT 报告并取得明确授权。

### 0.2 已拍板架构决策（2026-12-26 确认）

1. **决策 1B：`protocol == "anthropic"` 统一切换为原生 `anthropic_messages`**
   - 先在 `pkg/providers/anthropic_messages` 补齐 SSE 流式（`StreamingProvider` / `StreamingEventProvider`）、`SystemParts` / `cache_control` 块（含兼容端点如 `alibaba-coding-anthropic` 的可选关闭开关）、`msg.Media` 多模态图片块、`cfg.ExtraBody` 透传、`thinking` 参数与缓存读写 Token 计数；
   - 再在 `pkg/providers/factory_provider.go` 将 `case "anthropic"` 与 `"anthropic-messages"` 统一路由至原生 `anthropic_messages`（保留 `"anthropic-messages"` 协议名与 base URL 归一化向后兼容）；
   - 原先借 `anthropic/` 前缀访问纯 OpenAI 兼容中转站的用户需改用 `openai/`；动工前须在 RISK AUDIT 与后续发布说明中显式提示。
2. **决策 2A：`allow_tool_forwarding = false` 采用精准防泄露守卫**
   - 保持默认 `false`；
   - 仅当本轮通过 `MemoryUseManifest` 注入了 `audience=private` 记忆且 `allow_tool_forwarding=false` 时，对外发类工具（`web_search`、`web_fetch`、跨会话 `message`、外部 MCP、subagent）执行系统硬约束 + 参数级私密记忆特征/指纹检测拦截，并返回可解释错误；
   - 显式设为 `true` 时放行并记录审计指标，不放宽既有 `allowed_chat_recipients` 发送点门禁。

---

## 1. 源码核实防踩坑基准（9 条）

以下结论均来自 `v1.3.1` 全仓源码逐行核实，各阶段立项与实施必须以此为准：

1. **更新器 S-4 决策（不重加签名）**：`pkg/updater/updater_apply.go` 已自动保留 `<exe>.old`，但全仓无 `Rollback()`、`GET /api/update/check` 与前端 UI；Phase 5B 仅接入检查、更新与基于 `.old` 的一键回滚，不引入 minisign 签名校验。
2. **沟通偏好提案不走 Evolution**：`pkg/evolution/draft_review.go` 无人工审批门禁且 `pkg/evolution/authorization.go` 显式禁止私聊记录发给外部 LLM。Phase 6B 沟通偏好提案必须复用 `memstore` + 既有 `memory_change_plans` 审批表。
3. **零迁移多域扩展（无需升 Schema v5）**：
   - `relationship_state` 为单列主键 `key TEXT PRIMARY KEY`（`pkg/memstore/store.go:189`），非 `legacy_unassigned` 域编码为 `d:<domain_id>:<raw_key>` 即可零迁移隔离多域伴侣状态；
   - `memory_clusters` 已有 `domain_id` 列（`pkg/memstore/migrate_v4.go:383`），多域 `capsule` 只需在 `Store`/`MemoryService` 增加按域校验并用域前缀 preset ID 解析，即可在 Schema v4 零迁移下解除 fail-closed。
4. **`anthropic` 协议分叉与原生包能力缺口**：`pkg/providers/factory_provider.go:241-293` 中 `case "anthropic"` 走 `openai_compat`（会剥离 `SystemParts`），仅 `anthropic-messages` / `alibaba-coding-anthropic` 走 `pkg/providers/anthropic_messages/provider.go`；后者目前不仅无流式、无 `cache_control`、无缓存 Token 计数，连 `msg.Media` 图片块与 `ExtraBody` 也未序列化。
5. **Evolution `MessageCleaner` 严禁覆盖 JSONL 主回执**：`pkg/memstore/cleanup.go:237-271` 的 `normalizeCleanupReceipts` 按 locator 合并回执，且 `Unavailable` 优先级高于 `Removed`。大多数消息不在 `task-records.jsonl` 内，必须使用独立 `backend="evolution"` 且未命中返回 `ReceiptVerifiedAbsent`；同时 `pkg/evolution/store.go:29` 仅用进程内 `sync.Map` 锁，须补 `resourcelock`。
6. **Gateway 共享 `http.Server` 硬编码 30 秒 `WriteTimeout`**：`pkg/channels/manager_lifecycle.go:244-249` 设了 `ReadTimeout: 30s, WriteTimeout: 30s`。Phase 5A 挂载 SSE 端点必须在 handler 内调用 `http.NewResponseController(w).SetWriteDeadline(time.Time{})` 并加定期心跳保活。
7. **Launcher 与 Gateway 双进程边界**：
   - `web/backend/api/cron.go:48-59` 直接读写磁盘 `jobs.json`（回调为 `nil`）→ `run_now` 须经 Gateway 内部鉴权端点触发；
   - `web/backend/api/gateway_logs.go:115-164` 仅读自启进程 stdout pipe 200 行 → attach 外部 Gateway 时日志为空，需改为代理 Gateway SSE 读取 `<home>/logs/gateway.log`；
   - `web/backend/api/session.go:1005-1050` 直接删盘不通知 Gateway → Phase 5C 编辑重发/删除须与 Gateway 会话缓存和 Seahorse 协调；
   - `validateConfig`（`web/backend/api/config.go:366`）、`channel_probe.go`、`models_fetch.go:587` 目前均为 Launcher 私有，Phase 4B 须先下沉至 `pkg/` 供 CLI 与 Dashboard 共用。
8. **微信 `MediaResultSender` 双重重试风险**：`pkg/channels/weixin/media.go:1085-1101` 遇配额错误已自行 `enqueueOutbound` 排剩余 parts；接入 `MediaResultSender` 时须与 `pkg/channels/manager_media.go` 协同去重，避免双重发送。
9. **记忆时间来源 Bug、来源撤回边界与工程门禁**：
   - `pkg/memstore/store_write.go:53-59` 仅判断 `SourceInferred`，漏判 `SourceLLMInferred` 导致 LLM 抽取时间错落为 `"user_stated"`；
   - 来源撤回须严守 `AGENTS.md` §4.3：不删除主库条目（仅置 `unsupported`/`stale`），通过独立账本防旧备份复活及可选清理任务同步副本；
   - 新增模型工具必须同步 `web/backend/api/tools.go` 工具卡片与配置签名；前端改动必须同步 `en`/`zh`/`pt-BR`/`bn-IN`/`cs` 五套 locale 并通过 `check:i18n`。

---

## 2. Wave 1 已完成范围（v1.3.0 交付）

| 子项 | 状态 | 范围与核心要点 | 关键源码锚点 | 配置 / 依赖 / Schema |
|---|---|---|---|---|
| **1.0 按渠道独立 DM 配对码** | **已完成（PR CI 全绿）** | 提交 `89c15a17`、`2a277998`（run `51697861272` 全绿）。新增 `dm_policy`（默认 `pairing`，豁免 `pico`/`pico_client`/`maixcam`/`mqtt`/`slack_webhook`/`teams_webhook`）、`PICOCLAW_HOME/state/pairing.json`（`0600` + `resourcelock` + `mtime` 热重载）、5 语言 `pairing.dm_prompt` 引导文案、19 个 IM 渠道入口前置拦截、Dashboard 渠道页批准/拒绝/撤销。 | `pkg/config/config_channel.go`、`pkg/bottext/bottext.go`、`pkg/channels/pairing.go`、`pkg/channels/base.go`、`web/backend/api/channel_pairing.go`、`web/frontend/src/components/channels/channel-pairing-panel.tsx` | +1 可选字段 `dm_policy` / **0 依赖** / **0 Schema** |
| **1.1 命令作用域保护** | **已完成（CI 全绿）** | 提交 `8e5183ff`、`5ff21293`（PR CI `51704355217` 全绿）。内建 `DirectOnly bool` 拦截 14 个高危/跨会话命令；封堵 `/use` 绕过与 `batch_input.go` 空 `ChatType` fail-open；补齐飞书卡片回调 `ChatType`；Telegram 分作用域注册，飞书/QQ/钉钉/企微群菜单隐藏。 | `pkg/commands/definition.go`、`pkg/commands/request.go`、`pkg/commands/executor.go`、`pkg/commands/cmd_session.go`、`pkg/agent/agent_command.go`、`pkg/agent/batch_input.go`、`pkg/channels/feishu/menu.go`、`pkg/channels/qq/menu.go`、`pkg/channels/telegram/command_registration.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.2 工具审批去盲批 + 缺陷修复 + IM 原生按钮** | **已完成（CI 全绿）** | 提交 `8e5183ff`（PR CI `51704355217` 全绿）。扩展 `ApprovalPrompter.SendApproval(..., summary string)`；修复文本回退丢 `InboundContext`、Discord 超时泄漏、并发 `byChat` 覆盖；补齐 Telegram、飞书、QQ 原生按钮（统一经 `PublishDirectInbound`）。 | `pkg/agent/approval.go`、`pkg/channels/approval_store.go`、`pkg/channels/capabilities.go`、`pkg/channels/discord/approval.go`、`pkg/channels/telegram/approval.go`、`pkg/channels/feishu/approval.go`、`pkg/channels/qq/approval.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.3 群历史 / 企微多实例 / 审计并发收口** | **已完成（CI 全绿）** | 提交 `8e5183ff`、`5ff21293`（PR CI `51704355217` 全绿）。6 个渠道 + `whatsapp_native` 早退前旁路归档群历史；解除 `grouphistory/store.go` 7 通道硬编码；撤掉 `weixin` 误声明；修复 `wecom`/`wecomapp` 实例隔离；收口审计遗留 C-2、C-4、G-4/G-5/G-10。 | `pkg/grouphistory/store.go`、`pkg/channels/bounded_cache.go`、`pkg/channels/wecom/wecom.go`、`pkg/channels/wecomapp/wecomapp.go`、`pkg/resourcelock/lock.go`、`pkg/cron/service.go`、`pkg/channels/qq/qq.go`、`pkg/channels/weixin/quota.go` | **0 配置** / **0 依赖** / **0 Schema** |
| **1.4 WebP / BMP 解码修复** | **已完成（CI 全绿）** | 提交 `ac14d1d7`（PR CI `51704355217` 全绿）。引入官方 `golang.org/x/image v0.49.0`（`webp`/`bmp` 子包），`PrepareModelImage` 对 `image/bmp` 强制转码 JPEG（动画 WebP 仍返回不支持并自动回退）。 | `go.mod`、`go.sum`、`pkg/media/image_policy.go`、`pkg/media/image_policy_test.go`、`pkg/tools/fs/load_image.go` | **0 配置** / **+1 官方依赖 `golang.org/x/image`** / **0 Schema** |

> 备注：Pico Web 原生审批按钮因涉及前后端约 16 个文件且须处理 `typing.stop` 副作用，拆至 **Phase 5C（Wave 3.4）** 独立落地。

---

## 3. 综合实施蓝图：Phase 1 → Phase 6

按代码依赖拓扑与改造成本重排为 6 个阶段，每个阶段可拆分为 2–5 个独立 PR 并经 GitHub CI 验收。

### 3.1 Phase 1：模型降本提速与零依赖多模态（Wave 2.1 + Wave 2.4）

#### 1A. Anthropic 原生流式、Prompt Cache、路由统一（决策 1B）与流式熔断
- **目标**：降低多轮长上下文成本与首字延迟；按决策 **1B** 消除 `anthropic` 伪走 OpenAI 兼容层的分叉；杜绝流式失败重复撞墙与热重载清空冷却。
- **源码锚点**：
  - `pkg/providers/anthropic_messages/provider.go`
  - `pkg/providers/factory_provider.go:241-293`
  - `pkg/providers/httpapi/gemini_provider.go:482-596, 824-828`
  - `pkg/providers/protocoltypes/types.go:56-83`
  - `pkg/providers/fallback.go`、`pkg/providers/cooldown.go`
  - `pkg/agent/pipeline_streaming.go:17-163`、`pkg/agent/agent.go:514`
- **实施方案**：
  1. **补齐 `anthropic_messages` 完整原生能力**：实现 `StreamingProvider` / `StreamingEventProvider`（SSE `message_start`/`content_block_delta`/`message_delta`）；按 `msg.SystemParts` 序列化 `cache_control` 块（保留兼容端点如 `alibaba-coding-anthropic` 的可选关闭开关）；补齐 `msg.Media` 图片块序列化、`cfg.ExtraBody` 透传与 `thinking` 参数；解析 `cache_creation_input_tokens` / `cache_read_input_tokens` 写入 `UsageInfo`。
  2. **路由统一（决策 1B，需事前 RISK AUDIT）**：上述能力验收后，在 `factory_provider.go` 将 `case "anthropic"` 与 `"anthropic-messages"` 统一路由至原生 `anthropic_messages`（保留 `"anthropic-messages"` 协议名及 base URL 归一化向后兼容）；文档与发布说明明确提示纯 OpenAI 兼容中转改用 `openai/`。
  3. **Gemini 缓存计数**：在 `gemini_provider.go` 补充 `cachedContentTokenCount` 解析（同步与流式双路径）。
  4. **流式熔断与冷却落盘**：`FallbackChain` 暴露冷却状态检查与 `MarkFailure`/`MarkSuccess`；`tryConfiguredStreamingLLM` 入口先判主候选冷却，首包前无可见输出失败立即 `ClassifyError` + `MarkFailure`，流式成功调 `MarkSuccess`；将 Billing 长冷却（5h–24h）落盘至 `<workspace>/state/provider-cooldown.json`（`0600` 原子写），`agent.go:514` 热重载保留既有未过期冷却。
- **影响**：极低可选兼容开关；**0 新依赖**；**0 Schema 变更**。
- **验收要点**：SSE 正常/中断/限流模拟单测、多模态图片序列化测试、无可见输出失败不重复重打断言、热重载冷却保留断言、`anthropic`/`anthropic-messages` 路由单测。

#### 1B. 零依赖多模态小修（Wave 2.4）
- **目标**：不引入新外部库补齐非 UTF-8 网页抓取、常见 Office 文档提取及已有音视频 Provider 纳管。
- **源码锚点**：
  - `pkg/tools/integration/web_fetch.go:219-245, 327`
  - `pkg/audio/asr/whisper_transcriber.go`、`pkg/audio/asr/mimo.go:286-298`
  - `pkg/audio/tts/openai_tts.go`、`pkg/audio/tts/configured.go`、`pkg/audio/tts/tts.go:124-138`
  - `web/backend/api/tools.go`、`web/backend/api/voice.go`、`web/backend/api/media_tools.go`
- **实施方案**：
  1. `web_fetch` 复用 `go.mod` 已有的 `golang.org/x/net/html/charset` + `x/text` 自动嗅探并转码 GBK/GB18030/Shift_JIS 等非 UTF-8 网页；顺修 L327 `<!doctype` 大小写漏判。
  2. 新增零依赖 OOXML 文本提取工具（标准库 `archive/zip` + `encoding/xml` 支持 DOCX/XLSX/PPTX，强限单条目/总解压字节数防 zip bomb），同步 `tools.go` 工具卡片、签名及 5 语言文案。
  3. 纳管 `WhisperTranscriber`（实现 `FileTranscriber`，新增 `NewWhisperProviderFromConfig` 接入 `tools.transcribe_audio` 的 `NewProviderFromConfig`）与 `OpenAITTSProvider`（接入 `voice.tts` 预设白名单与 `NewProviderFromProfile`），同步后端校验与前端 5 语言表单。
- **影响**：**0 新依赖**；**0 Schema 变更**。
- **验收要点**：非 UTF-8 fixture 解码、超大压缩比 OOXML 拦截、Whisper/OpenAI TTS 配置热加载与请求单测。

---

### 3.2 Phase 2：记忆隐私底座、多域完整化与账本轮换（Wave 2.2 + 多域 Capsule + 账本 HMAC 轮换与来源撤回）

#### 2A. Seahorse 隔离、Evolution 清理与 `/incognito` 无痕闭环
- **源码锚点**：
  - `pkg/agent/context_seahorse.go:42-58`、`pkg/seahorse/short_compaction.go:83-101`
  - `pkg/evolution/store.go:29`、`pkg/agent/memory_cleanup.go:115-147`、`cmd/picoclaw/internal/memory/command.go:586-593`
  - `pkg/agent/agent.go:653-684`、`pkg/agent/turn_coord.go:39-78`、`pkg/agent/evolution_bridge.go:218-274`、`pkg/tools/memory.go:240-442`、`pkg/memstore/retrieve_context.go:442`
- **实施方案**：
  1. `newSeahorseContextManager` 解析并透传 `ContextManagerConfig`（按 Agent 隔离 `seahorse.db`、独立廉价 `summary_model`、伴侣摘要模板、`IgnoreSessionPatterns`/`StatelessSessionPatterns`）；在 `pkg/seahorse` 导出 `WithSessionKey`/`SessionKeyFromContext` 修复 `short_compaction.go:100` 异步 condensed 丢 `sessionKey` 的 Bug。
  2. `evolution.Store` 补充 `resourcelock`；实现独立 `backend="evolution"` 的 `MessageCleaner` 清理 `task-records.jsonl`（按 `SessionKey` + 摘要匹配，未命中返回 `ReceiptVerifiedAbsent`，严禁覆盖 JSONL 主回执），同步挂载至 Gateway 与 CLI `cleanup`。
  3. 新增 `/incognito` 无痕会话模式，拦截全部 5 类写入点：① JSONL 历史、`ensureSessionMetadata`（`agent.go:679`）与 `RecordLastChannel`/`RecordLastChatType`（`agent.go:653`）；② Seahorse `ingest`/assemble/compact；③ 记忆抽取、伴侣状态、`pkg/tools/memory.go` 写入/提案及 `RecordUsage`（`retrieve_context.go:442`）；④ `turn_coord.go:39` → `evolution_bridge.go` 事件；⑤ `mirrorProactiveUser`/`finishProactiveTurn`。
- **影响**：复用已有 `context_manager_config`；**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：无痕轮次结束后 5 类存储零写入；Evolution 清理未命中不阻塞 JSONL receipt；异步 condensed 压缩保留 `sessionKey`。

#### 2B. 零迁移多域 `relationship_state` 与多域 `capsule` 解除 fail-closed
- **源码锚点**：
  - `pkg/memstore/relationship.go:116-118`、`pkg/memstore/companion_state.go:313-398`
  - `pkg/memstore/relation.go:231-351`、`pkg/memstore/service.go`、`pkg/memstore/summary.go:626-639`
  - `pkg/tools/memory.go:470-485`、`web/backend/api/memory_governance.go:361-472`、`web/backend/api/memory_maintenance.go:505`、`cmd/picoclaw/internal/memory/command.go:502`
- **实施方案**：
  1. **多域 `relationship_state`**：非 `legacy_unassigned` 域物理键编码为 `d:<domain_id>:<raw_key>`（`legacy_unassigned` 保留裸 key 兼容老数据），同步更新 `relationship.go`、`companion.go`、`companion_state.go`、`retrieve_context.go` 渲染剥离、`governance.go` 清理及 Dashboard API `domain_id` 透传。
  2. **多域 `capsule`**：利用 `memory_clusters` 已有 `domain_id` 列，新增 `Store.LoadCapsuleForDomain`（非 legacy 严格匹配 `c.DomainID == domainID` 与成员 `e.DomainID == domainID`，不匹配统一返回 not found 防枚举）；保留 `LoadCapsuleFor` 委托 `DomainLegacyUnassigned` 兼容旧调用；新增 `MemoryService.LoadCapsule` 走 `authorizeRead` 并让工具、Dashboard API、CLI 改经 `MemoryService`；非 legacy 域将 preset `t0`/`t0_compact` 解析为 `capsule:<domain_id>:fictional_t0[_compact]`，`ListClusters` 支持按域过滤。
- **影响**：**0 配置增量**；**0 新依赖**；**0 主库 Schema 变更**。
- **验收要点**：双域同时写入伴侣状态与加载同名 preset capsule 互不串扰、跨域访问返回 not found。

#### 2C. 独立账本 HMAC 密钥轮换与来源撤回跨会话/备份同步 *(⚠️ 需事前 RISK AUDIT)*
- **源码锚点**：
  - `pkg/memstore/ledger.go:28-36, 157-351, 670-684, 752`
  - `pkg/memstore/ledger_snapshot.go:75, 174, 340-414, 569`
  - `pkg/memstore/backup_archive.go:196`、`pkg/statebackup/restore.go:425-445`
  - `pkg/memstore/store_write.go:76-83`、`pkg/memstore/extract_jobs.go:75`、`pkg/memstore/replay.go:324`
  - `pkg/memory/cleaner.go:22`、`pkg/seahorse/locator_cleaner.go:15`
  - `pkg/memstore/origin.go:117-194`
- **实施方案**：
  1. **HMAC 密钥轮换**：
     - 在独立 `forget-ledger.db` 新增 `ledger_keys(key_id PK, hmac_key, status, created_at, retired_at)`（向后兼容自动迁入原 `ledger_meta` 密钥，旧账本只读兼容）；
     - `ForgetLedger` 改为多密钥环，新增 `RotateKey()`、`DigestWithKey(keyID, text)`、`HasDigestAcrossKeys(ctx, text)`；
     - 改造 `forgottenTx`、`MatchExtractionSource`、`replay.go` 与 JSONL/Seahorse `LocatorCleaner` 按 `key_id` 路由校验，确保轮换后旧遗忘条目永不复活；
     - 升级 `MemoryPairProof` 与 `CompareLedgerSnapshots`：从单 `KeyID` 判等升级为 `ledger_uuid` 一致 + 密钥环连续/超集校验；新增 `picoclaw memory rotate-ledger-key --yes`。
  2. **来源撤回跨会话/备份同步**：
     - 严守 `AGENTS.md` §4.3：来源撤回不删除主库条目（保持 `unsupported`/`stale`）；
     - 在 `forget-ledger.db` 新增 `origin_retractions` 义务表（只存 `event_id`/`locator_digest`/`key_id`，无正文），恢复旧备份时由 `RecoveryPreflight`/Replay 自动重放来源不可用状态；
     - 级联标记引用该 `source_event_id` 的 `relationship_state`/`memory_commitments`/`memory_recalls` 为待复核/失效；
     - 新增显式 `origin_cleanup` 清理任务（复用分后端 `forget_receipts` 清理 JSONL/Seahorse/Evolution 中原消息副本并如实汇报终态）。
- **影响**：独立 `forget-ledger.db` 增 2 表；**主库 Schema v4 不变**；**0 新依赖**。
- **验收要点**：轮换后旧遗忘正文仍被拦截、轮换前后备份互通校验通过、恢复早于撤回时间的旧备份不会复活已撤回来源、`origin_cleanup` 分后端回执准确。

---

### 3.3 Phase 3：MemoryUseManifest、自动时间抽取与 B 段理解闭环

#### 3A. 完整持久 `MemoryUseManifest`
- **源码锚点**：`pkg/memstore/retrieve_context.go`、`pkg/agent/context_messages.go:200-261`、`pkg/memory/jsonl_history.go`、`pkg/seahorse/short_engine.go`、`pkg/seahorse/short_compaction.go`、`pkg/memstore/governance.go`
- **实施方案**：
  1. `BuildFixedContextForDomain` 与 `BuildRetrievalContextForWithEmbedding` 返回结构化 `MemoryUseManifest`（`UsedEntries[{ID, RowRevision, DomainID, Audience}]`、`Persona`、`RelationshipKeys`、`PolicyRevision`、`Purpose`）。
  2. 复用主库 `memory_dependencies` 记录 `parent_kind='entry'|'persona'|'relationship' -> child_kind='turn'|'seahorse_summary' (dependency_type='used_in')`；JSONL/Seahorse 侧仅记轻量 `turn_id`/`manifest_ref`（不含记忆正文，向前兼容旧 JSONL）。
  3. 遗忘与撤权时按 `memory_dependencies` 精准反查受影响 `turn` / Seahorse 摘要，执行摘要失效或保守整轮隔离。
- **影响**：复用既有 `memory_dependencies` 表；**0 新依赖**；**0 主库 Schema 变更**。

#### 3B. 自动事件时间抽取
- **源码锚点**：`pkg/memstore/store_write.go:15-61`、`pkg/memstore/temporal.go:1-99`、`pkg/memstore/extract.go:138-254, 452-465`、`pkg/agent/memory_extraction_llm.go:131-209`、`pkg/tools/memory.go:83-186`
- **实施方案**：
  1. 修复 `store_write.go:53-59` 漏判 `SourceLLMInferred` 导致时间错标 `user_stated` 的 Bug。
  2. 补齐入库校验：`EventTimePrecision` 合法枚举、`EventStart <= EventEnd`、`ValidFrom <= ValidTo`、有效 IANA `EventTimezone`、时间戳合理界限校验，并禁止 `approximate`/`narrative` 填充虚构精确单点时间。
  3. 扩展 `temporal.go` 确定性解析（无年份月日、星期、常见英文相对表达），并作为 LLM 抽取失败时的兜底。
  4. `memory_extraction_llm.go` Prompt 注入消息基准时间与时区，抽取 ISO-8601 `event_at`/`event_start`/`event_end`/`event_time_precision`/`event_timezone` 由 Go 侧确定性解析；同步在 `pkg/tools/memory.go` 补齐 `event_at` 等时间入参。
- **影响**：**0 新依赖**；**0 主库 Schema 变更**。

#### 3C. B 段自动主题建议 / 共同经历时间线 + 两保留字段接线 *(⚠️ 需事前 RISK AUDIT)*
- **源码锚点**：`pkg/memstore/summary.go`、`pkg/config/config.go:113, 127`、`pkg/agent/pipeline_execute.go`、`web/backend/api/memory_governance.go:59-157`、`web/frontend/src/lib/memory-api.ts:388, 400`
- **实施方案**：
  1. **自动主题建议与共同经历时间线**：新增可选后台 `memory_jobs`（`topic_cluster_suggest`）按同域 `entries` 的主题/时间窗/向量聚合生成 `status='proposed'` 候选簇（owner 审批后转 `active`，不覆写手工簇）；基于 `entries` 时间字段与 `memory_clusters.stage_start`/`stage_end` 新增域隔离的 `ListTimeline` API/CLI/Dashboard 时间线视图（支持证据展开与删除竞态处理）。
  2. **`summary_enabled` 接线**：透传至 `memstore.Config`（默认 `false`）；开启后仅在通过 `allowed_chat_recipients` egress 校验且受成本上限约束下，允许 `GenerateSummary` 调外部 LLM 生成带逐条 `memory_summary_evidence` 绑定的 `review_status='pending'` 摘要（未开启仍走 `ruleSummarizer`）；仅 `approved` 且未失效摘要可作为非权威视图参与检索。
  3. **`allow_tool_forwarding` 接线（决策 2A）**：透传至 `memstore.Config`（默认 `false`）；依托 3A 的 `MemoryUseManifest`，仅当本轮注入 `audience=private` 记忆且 `allow_tool_forwarding=false` 时，在 `pipeline_execute.go` 出口对外发工具（`web_search`/`web_fetch`/跨会话 `message`/外部 MCP/subagent）执行系统硬约束 + 参数级私密记忆特征/指纹拦截并返回可解释错误；显式设为 `true` 时放行并记录审计指标，不放宽 `allowed_chat_recipients`。
  4. 前端记忆设置页同步开放两开关（5 语言 `check:i18n`）。
- **影响**：复用已有 `summary_enabled`/`allow_tool_forwarding` 字段；**0 新依赖**；**0 主库 Schema 变更**。

---

### 3.4 Phase 4：任务可靠执行、身份贯通与 CLI 无头运维（Wave 2.3 + Wave 3.1）

#### 4A. Cron / Todo / Outbox / `IdentityLinks` & `/whoami`
- **源码锚点**：
  - `pkg/cron/service.go`、`pkg/tools/cron.go`、`web/backend/api/cron.go`、`web/frontend/src/components/cron/cron-page.tsx`
  - `pkg/tools/integration/todo.go`、`pkg/agent/agent_init.go:278`
  - `pkg/agent/outbound_outbox.go`、`pkg/channels/manager_media.go`、`pkg/channels/{discord,telegram,feishu,weixin}`
  - `pkg/identity/identity.go`、`pkg/routing/route.go`、`pkg/session/key.go`、`pkg/channels/base.go`、`pkg/agent/approval.go`、`pkg/tools/memory.go`
- **实施方案**：
  1. **Cron**：`AddJobWithPayload`/`UpdateJob`/`validateCronSchedule` 强制 `gronx.IsValid` + `time.LoadLocation(tz)`；新增 `RunJobNow`（Web API 经 Gateway 内部鉴权端点触发）与有界环形执行历史；模型工具补 `tz`/`at_time`/`include_disabled`/`run_now`/`history`；前端补 `tz` 输入框、历史弹窗与立即运行按钮（5 语言）。
  2. **Todo**：落盘至 `<workspace>/state/todos.json`（`0600` 原子写 + `resourcelock` + 会话/条目上限，保留 `NewTodoTool()` 测试兼容）。
  3. **Outbox & `MediaResultSender`**：运行期增加后台定期退避重放（严守绝不自动重放 `unknown`/`partial`）、补 `resourcelock`、增 `/outbox` 管理命令；按复杂度依次为 Discord、Telegram、飞书、微信实现 `MediaResultSender`（修复前 3 者静默跳过错误，微信与内部 `enqueueOutbound` 去重协同）。
  4. **`IdentityLinks` & `/whoami` *(⚠️ 鉴权相关，需事前 RISK AUDIT)***：将 `routing`/`session` 中重复的 `IdentityLinks` 解析统一收口到 `pkg/identity`，贯通白名单/DM 配对、工具审批人比对、记忆 `MemoryContext.ActorID` 与域路由；新增只读 `/whoami` 命令。
- **影响**：**0 新依赖**；**0 Schema 变更**。

#### 4B. 下沉共享校验与补齐 CLI 无头运维（Wave 3.1）
- **源码锚点**：`pkg/config/diagnostics.go`、`web/backend/api/config.go:366-536`、`web/backend/api/channel_probe.go`、`web/backend/api/models_fetch.go:587`、`cmd/picoclaw/internal/*`、`pkg/agent/memory_embedding.go:262`
- **实施方案**：
  1. 下沉 `validateConfig` → `pkg/config`、`channel_probe` → `pkg/channels/probe`、`models_fetch` 探测 → `pkg/providers`，供 CLI 与 Dashboard 共用。
  2. 补齐 CLI 命令：`config validate`、`config show`（强脱敏）、`doctor`（依赖矩阵 + 配置 + Gateway + memstore 恢复/账本诊断）、`gateway status|reload|stop`（保留裸 `picoclaw gateway` 默认前台启动兼容）、`channel list|test`、`model test|remove`、`memory backfill-embeddings`（直接复用 `agent.BackfillEmbeddingVectors`）、`memory search`（直接复用 `Store.Search`）。
- **影响**：**0 新配置**；**0 新依赖**；**0 Schema 变更**。

---

### 3.5 Phase 5：Token 账本、SSE 观测、Dashboard 运维与 Pico Web（Wave 3.3 → 3.2 → 3.4）

#### 5A. 全链路 Token 账本、预算熔断与 Gateway SSE 实时观测 *(⚠️ 需事前 RISK AUDIT)*
- **源码锚点**：`pkg/agent/turn_state.go:257`、`pkg/agent/subturn.go:426-435`、全部 15 处非测试 LLM 调用点、`pkg/channels/manager_lifecycle.go:244-249`、`pkg/gateway/gateway.go:661-678`、`web/backend/api/gateway_logs.go`
- **实施方案**：
  1. 落地 `turnState.tokenBudget` 初始化（Root turn + SubTurn）、每次迭代原子扣减与归零熔断。
  2. 新建独立 SQLite 账本 `<PICOCLAW_HOME>/state/token-usage.db`（`0600`），通过统一 recorder 覆盖全部 15 处非测试 LLM 调用点（主循环多候选/单 Provider/流式、`/btw`、Subagent 主路径与 legacy `toolloop.go`、记忆抽取、Seahorse/Legacy 摘要、Evolution `AuthorizedProvider`、生图提示词润色/语音设计、多模态 ASR），支持按日/月/渠道/模型统计及超限熔断/降级。
  3. Gateway 新增鉴权（Bearer `pidData.Token`）SSE 端点 `/api/internal/events/stream`（订阅 `RuntimeEventBus`）与 `/api/internal/logs/stream`（实时 tail `<home>/logs/gateway.log` + 历史回看），**在 SSE handler 内调用 `http.NewResponseController(w).SetWriteDeadline(time.Time{})` 并加定期心跳保活**；Launcher 提供鉴权 SSE 代理与前端观测/Token 用量页（5 语言）。
- **影响**：少量可选预算/单价配置；独立 `token-usage.db`；**主库 Schema v4 不变**；**0 新依赖**。

#### 5B. Dashboard 运维、更新回滚、备份上传下载与 MCP 闭环（Wave 3.2）
- **源码锚点**：`pkg/updater/updater_apply.go`、`web/backend/api/update.go`、`web/backend/api/memory_maintenance.go`、`pkg/health/server.go`、`pkg/mcp/manager.go:438`、`pkg/tools/integration/mcp_tool.go:455`、`web/backend/api/gateway.go`
- **实施方案**：
  1. `updater` 新增 `Rollback()` 与 `.old` 状态查询；API 新增 `GET /api/update/check`、`POST /api/update/rollback` 及前端更新/回滚 UI（**严守 S-4，不加签名校验**）。
  2. `memory_maintenance.go` 新增备份归档下载（白名单文件名防穿越）与上传（强走 `VerifyBackup`/`VerifyArchive` + 大小上限）；前端接入既有 `/api/memory/ops` 与 `/api/memory/export`（补 `Content-Disposition` 附件头与筛选参数）。
  3. `health.Server` 的 `RegisterCheck` 改为动态回调并注册 config/memstore/channels 探针；Launcher 新增 `POST /api/gateway/reload` 代理与 `bwrap` 隔离状态卡片。
  4. MCP 客户端接入 `ToolListChangedHandler` 动态同步各 agent `ToolRegistry`/`ContextBuilder`、控制台调试面板及 `.artifacts/mcp/` TTL 自动清理（5 语言）。
- **影响**：**0 新依赖**；**0 Schema 变更**。

#### 5C. Pico Web 聊天深化与原生审批按钮 *(⚠️ 跨 16+ 文件协议改造，需事前 RISK AUDIT)*
- **源码锚点**：`pkg/channels/pico/pico.go`、`pkg/channels/pico/protocol.go`、`web/backend/api/session.go`、`web/frontend/public/site.webmanifest`、`web/frontend/src/components/chat/*`、`web/frontend/src/features/chat/*`
- **实施方案**：
  1. 修正 `site.webmanifest` 占位符文案；前端 `protocol.ts` 解析并展示后端已下发的 `usage` 统计。
  2. `pico.go` 扩展**入站**非图片附件（文档/音频/视频，带 MIME/体积安全边界）并放开前端上传；会话管理补 `SessionMeta.Title`、重命名 `PATCH`、搜索 `?q=`、Markdown/JSON 导出、Fork 分支，以及经 Gateway 协调的编辑重发/删除（避免内存/Seahorse 脱节）。
  3. `PicoChannel` 实现 `ApprovalPrompter` + `ApprovalCleaner`：复用 `message.create` 携带可读文本 + `kind: "approval"` 兼容旧客户端；审批操作走独立鉴权端点直投 bus 规避 `typing.stop` 副作用；补决断态 `message.update` 广播与断线重连 pending 重放（5 语言）。
- **影响**：**0 新依赖**；**0 Schema 变更**。

---

### 3.6 Phase 6：伴侣主动关怀闭环、沟通偏好提案与情感意图路由（Wave 4.1 + Wave 4.2）

#### 6A. 勿扰时段（Quiet Hours）+ 承诺/纪念日闭环（Wave 4.1）
- **源码锚点**：`pkg/config/config.go`、`pkg/heartbeat/service.go:220-347`、`pkg/agent/proactive_recall.go:30-336`、`pkg/tools/memory.go`、`pkg/proactive/registry.go`
- **实施方案**：
  1. 单一配置位新增勿扰时段（起止时间 + IANA 时区），接入 `heartbeat/service.go` 与 `proactive_recall.go`（仍严格限制 private/direct）。
  2. `memory` 工具增加承诺提议/查询动作（模型仅可创建 `proposed`，owner 确认后参与到期扫描）；`proactive_recall.go` 新增生日/纪念日年度循环扫描与提前提醒窗口，并复用 `proactive.Registry` 扩展多目标私聊主动关怀。

#### 6B. 沟通偏好提案 + 纯图 `HasAttachments` 修复 + 情感意图路由（Wave 4.2）
- **源码锚点**：`pkg/memstore/service.go:446-970`、`pkg/routing/features.go`、`pkg/routing/classifier.go`、`pkg/agent/pipeline_setup.go:146`、`pkg/agent/llm_media.go:110-175`、`pkg/agent/turn_coord.go:474`
- **实施方案**：
  1. **沟通偏好提案**：复用 `memory_change_plans` 审批框架，新增 `preference_add`/`preference_correct` action（owner 在控制台批准后生效，**绝不走 Evolution**）。
  2. **修复纯图漏判 `HasAttachments`**：改造 `ExtractFeatures`/`SelectModel` 显式感知结构化 `Media`/`Attachments`、`media://` 与引用图片，并分离真实 `history` 与当前消息（修复 `ConversationDepth` 偏差）；同步补全 `llm_media.go` 对 `msg.Attachments` 与 `/btw` 的覆盖。
  3. **情感意图感知模型路由**：增加可选的情感/深共情/复杂分析意图权重（默认兼容原有结构评分），避免高情感短句错派轻模型。

---

## 4. Wave 4.3 长期扩展池（不在本轮 6 阶段内，按需单点立项）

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

## 5. 跨阶段总览、高风险 RISK AUDIT 清单与统一验收门禁

| 阶段 | 涵盖范围 | 状态 | 配置增量 | 存储 / 依赖增量 | 主库 Schema | 事前审批重点 |
|---|---|---|---|---|---|---|
| **Wave 1** | 1.0–1.4 | **已完成（v1.3.0，CI 全绿）** | +1 `dm_policy` | +`golang.org/x/image` | v4 不变 | 已获批完成 |
| **Phase 1** | Wave 2.1 + 2.4 | **已完成（v1.3.5，CI 全绿）** | 极低（可选兼容开关） | 0 新依赖 | v4 不变 | **1A**：`anthropic` 切换原生协议（`5056a4a6`/`66eb40e6`） |
| **Phase 2** | Wave 2.2 + 多域 Capsule + HMAC 轮换与撤回 | **已完成（v1.3.5，CI 全绿）** | 0 | `forget-ledger.db` 增 2 表 / 0 新依赖 | v4 不变 | **2C**：账本表结构与备份证明（`17cff587`/`f8b818aa`/`8d0ba031`） |
| **Phase 3** | MemoryUseManifest + 时间抽取 + B 段 + 两保留字段 | **已完成（v1.3.5，CI 全绿）** | 复用既有字段 | 0 新依赖 | v4 不变 | **3C**：工具转发守卫与外部摘要（`391aaed6`/`d63916cc`/`f7c6a8e7`） |
| **Phase 4** | Wave 2.3 + Wave 3.1 | **已完成（v1.3.5，CI 全绿）** | 0 | 0 新依赖 | v4 不变 | **4A**：`IdentityLinks` 鉴权路径（`890adb41`/`4a233c7a`/`e560c416`） |
| **Phase 5** | Wave 3.3 → 3.2 → 3.4 | **已完成（v1.3.5，CI 全绿）** | 仅 5A 预算配置 | 独立 `token-usage.db` / 0 新依赖 | v4 不变 | **5A**：Gateway SSE 鉴权；**5C**：Pico 协议改造（`77f028f4`/`23c64fc7`/`212ed6cd`） |
| **Phase 6** | Wave 4.1 + Wave 4.2 | **已完成（v1.3.5，CI 全绿）** | 少量勿扰/路由字段 | 0 新依赖 | v4 不变 | 普通评估（`39b3fdd9`/`28f27636`） |
| **Wave 4.3** | 长期扩展池 | 按需单独立项 | 按子项立项 | 按子项评估 | v4 不变 | 每项单独立项评估 |

### 统一验收门槛

每个切片完成后均须执行：
1. **本地纯静态检查**：`gofmt -e`、`golangci-lint fmt`、`golangci-lint run --build-tags=stdjson,goolm --new-from-rev=v1.3.1`、`golangci-lint run --no-config --build-tags=stdjson,goolm --default=none --enable=rowserrcheck,ineffassign,wastedassign,unused,nosprintfhostport,unconvert,musttag --new-from-rev=v1.3.1`；涉及前端时执行离线 `prettier --check`、`eslint`、`tsc --noEmit` 与 `pnpm run check:i18n`；涉及文档时执行 `./scripts/lint-docs.sh`。
2. **远端 GitHub Actions 验收**：推送触发 `build.yml`（集成测试 + 全平台核心编译）；每个 Phase 结束或涉及核心包/前端改动后手动触发 `pr.yml`（全量 `go test` + 核心包 `-race` + 前端单测构建 + Docker/Launcher 镜像构建 + `govulncheck`）。
3. **双端文档同步**：每个可发布里程碑同步仓库文档、`site/` 中英镜像页与 `CHANGELOG.md`（不自动打 tag/发 Release）。
