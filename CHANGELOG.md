# 变更日志

## v1.3.5

1.3.5 基于 `v1.3.1`（`81d9795b`）完整交付 **Phase 1 → Phase 6** 全部 14 个子项（提交 `957b6645`），涵盖 Anthropic 原生流式与路由统一（决策 1B）、零依赖多模态、Seahorse/Evolution 隔离与 `/incognito` 无痕模式、零迁移多域伴侣状态与 `capsule`、遗忘账本多密钥轮换与来源撤回、完整持久 `MemoryUseManifest`、自动事件时间抽取、B 段主题建议/时间线与 `summary_enabled`/`allow_tool_forwarding` 接线（决策 2A）、Cron/Todo/Outbox/`IdentityLinks` 与无头运维 CLI、独立 Token 用量账本与 Gateway SSE 观测、Dashboard 更新回滚/备份上传下载/MCP 动态刷新、Pico Web 深化与原生审批按钮、勿扰时段与承诺/纪念日闭环，以及沟通偏好提案审批与情感意图路由。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；0 新增依赖；严禁 SILK 出站，严守 S-4 不重加更新器签名校验。完整说明见 [1.3.5 发布说明](docs/releases/v1.3.5.md)。

### 模型、流式与零依赖多模态（Phase 1）

- **Phase 1A (`5056a4a6`)**：按决策 1B 将 `protocol == "anthropic"` 统一切换至原生 `pkg/providers/anthropic_messages`，补齐 SSE 流式、`SystemParts`/`cache_control`、多模态图片、`ExtraBody`、`thinking` 与缓存 Token 计数（`alibaba-coding-anthropic` 默认 `DisablePromptCache: true`）；Gemini 补 `CachedContentTokenCount`；流式冷却状态持久化至 `<workspace>/state/provider-cooldown.json`。
- **Phase 1B (`66eb40e6`)**：`web_fetch` 支持非 UTF-8 网页解码（`golang.org/x/net/html/charset`）；新增零依赖 OOXML 工具 `read_office`；接入 Whisper ASR（`whisper`）与 OpenAI TTS（`openai`，默认 MP3）并同步 5 语言 UI。

### 记忆隐私底座、多域完整化与账本轮换（Phase 2）

- **Phase 2A (`17cff587`)**：透传 Seahorse `ContextManagerConfig` 并修复 `short_compaction` 异步 `sessionKey` 丢失；Evolution 补充 `resourcelock` 与独立清理回执去重；新增 `/incognito` 无痕会话模式（阻断 5 处记忆写入面）。
- **Phase 2B (`f8b818aa`)**：零迁移多域 `relationship_state`（`d:<domain_id>:<raw_key>`）并解除多域 `capsule` fail-closed（含抗枚举）。
- **Phase 2C (`8d0ba031`)**：独立账本 `forget-ledger.db` 新增 `ledger_keys` 多密钥轮换与 `origin_retractions` 来源撤回表、`rotate-ledger-key` CLI、跨备份同步与对账（主库 Schema v4 不变）。

### MemoryUseManifest、时间抽取与 B 段闭环（Phase 3）

- **Phase 3A (`391aaed6`)**：完整持久 `MemoryUseManifest` 写入 `memory_dependencies`（`used_in`）。
- **Phase 3B (`d63916cc`)**：LLM/确定性事件时间抽取、修复 `SourceLLMInferred` 来源标注、严格 `validateTemporalInput` 与 `memory` 工具时间参数。
- **Phase 3C (`f7c6a8e7`)**：自动主题聚类建议（`/api/memory/clusters/suggest`、`/approve`）、共同经历时间线（`/api/memory/timeline`）、`summary_enabled` 外部摘要接线，以及基于清单的 `allow_tool_forwarding` 防泄露守卫（决策 2A）。

### 任务可靠执行、身份贯通与无头运维（Phase 4）

- **Phase 4A (`890adb41`, `4a233c7a`)**：Cron `gronx`/IANA 时区校验、`RunJobNow` 与环形执行历史（上限 20）；`TodoTool` 持久化至 `<workspace>/state/todos.json`；Outbox `resourcelock` + 指数退避后台重放 + `/outbox`；Discord/Telegram/飞书/微信实现 `MediaResultSender`；统一 `IdentityLinks` 与 `/whoami`。
- **Phase 4B (`e560c416`)**：下沉共享校验/探测（`pkg/config/validate.go`、`pkg/channels/probe`、`pkg/providers/probe.go`），补齐 `config validate|show`、`doctor`、`gateway status|reload|stop`、`channel list|test`、`model test|remove`、`memory backfill-embeddings|search`。

### Token 账本、SSE 观测、Dashboard 运维与 Pico Web（Phase 5）

- **Phase 5A (`77f028f4`)**：新建独立 `<PICOCLAW_HOME>/state/token-usage.db`（`0600`），15 处 LLM 调用点接线与 `UsageBudgetConfig` 预算熔断；Gateway 认证 SSE（`/api/internal/events/stream`、`/api/internal/logs/stream`、`/api/internal/usage/summary`，解除写超时 + 15s 心跳），Launcher 代理与 5 语言观测页。
- **Phase 5B (`23c64fc7`)**：Updater 回滚（`CheckRollbackAvailable`/`RollbackBinary`、`GET /api/update/check`、`POST /api/update/rollback`，严守 S-4 无签名校验，并修复审计项 **X-7**）；备份归档下载/上传与 `/api/memory/export` 附件头及筛选；动态 `/ready` 探测、`POST /api/gateway/reload`、`GET /api/system/isolation`（`bwrap`）；MCP `ToolListChangedHandler` 动态刷新与 `.artifacts/mcp/` TTL 清理。
- **Phase 5C (`212ed6cd`)**：修复 `site.webmanifest`、展示 token `usage`、入站非图片附件上传；会话搜索/重命名（`SessionMeta.Title`）/导出/分叉/截断（`POST /api/internal/session/reset`）；`PicoChannel` 实现 `ApprovalPrompter`/`ApprovalCleaner`（`kind: "approval"`、`POST /pico/approval`、WS `approval.resolve`、规避 `typing.stop`、重连重放）。

### 伴侣主动关怀、偏好提案与意图路由（Phase 6）

- **Phase 6A (`39b3fdd9`)**：勿扰时段（`HeartbeatConfig.QuietHours`）、`memory` 工具 `propose_commitment`/`list_commitments`、生日/纪念日年度循环扫描（`proactive_anniversary_advance_days` 默认 3 天）、多目标私聊主动关怀。
- **Phase 6B (`28f27636`)**：复用 `memory_change_plans` 新增 `preference_add`/`preference_correct` 审批（绝不走 Evolution）；修复纯图 `HasAttachments`/`ConversationDepth`/`llm_media.go` 与 `/btw` 媒体路由；可选情感/复杂意图路由权重（`intent_routing_enabled` 默认关闭）。

### CI 回归修复与验证

- `e7277c26`、`957b6645`：修复 `memory-api.ts` 漏导入 `launcherFetch`、多实例通道凭证校验、账本 `key_id` 篡改拦截、10 位秒级时间戳误过毫秒范围校验、`splitProbeModel` 前缀剥离及单测同步。
- GitHub Actions（提交 `957b6645`）：PR 全量 CI `51950761571`（6/6 success，含 8 核心包 `-race`）、`build` `51950761153`（success：`Integration Tests` + `make build-all`）、`Deploy Pages` `51948965326`（success）。

## v1.3.1

1.3.1 新增 `send_image` 的 DeepSeek 图片搜索与以图搜图模式，并把 QQ、企业微信、微信个人号、WhatsApp Native、Telegram、Discord、飞书的入站引用消息统一接入 Agent Prompt。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；未删除或重命名任何已发布 JSON 配置字段，未新增依赖。完整说明见 [1.3.1 发布说明](docs/releases/v1.3.1.md)。

### 图片搜索与以图搜图

- `send_image` 新增 DeepSeek Search 的 `text_to_image` 和 `image_to_image`，复用 `tools.web.deepseek_search` 配置；新增 `image` 参数，支持公网 URL、`media://` 引用和 workspace 本地图片路径，本地图片以 Base64 提交。
- 以图搜图仅使用 DeepSeek；Tavily 不支持，SerpAPI 以图搜图未接入；引用图片按现有 MediaStore 和图片输入限制处理。

### IM 引用消息

- 新增统一 `ReplyReference` 和 `<im_reply_to>` Prompt 块；引用内容不进入 `msg.Content`，不影响命令、审批、问题回答和批量输入。
- 已接入 QQ 原生、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书；引用图片下载，文件/语音/视频只保留类型和名称摘要。
- Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持引用消息，后续计划见 `docs/design/im-reply-reference-followup.zh.md`。

## v1.3.0

1.3.0 完成 Wave 1（1.0–1.4）全部安全入口、命令作用域、工具审批原生按钮、群历史与企微多实例修复、5 项并发审计遗留收口，以及 WebP/BMP 解码修复和生图润色提示词回发原渠道。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段；新增 1 个可选字段 `dm_policy`（默认 `pairing`）与 1 个官方 Go 依赖 `golang.org/x/image v0.49.0`，无新增前端依赖。完整说明见 [1.3.0 发布说明](docs/releases/v1.3.0.md)。

### 安全入口与命令作用域

- **按渠道独立 DM 配对码**：新增可选渠道字段 `dm_policy`（默认 `"pairing"`，可选 `"pairing"` / `"allowlist"` / `"open"`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`），状态存 `PICOCLAW_HOME/state/pairing.json`（`0600` + `resourcelock` + `mtime` 热重载），19 个 IM 渠道入口前置拦截陌生私聊并返回 5 语言引导文案，仅在 Dashboard 渠道页批准/拒绝/撤销。后台配置签名纳入 `dm_policy` 与 `tools.approval`（保存变更自动提示重启 Gateway），修复多 Bot 实例后台保存保留真实 `type`，并同步五语言工具审批与群历史提示文案。
- **命令作用域保护**：14 个高危/跨会话命令标为 `DirectOnly: true`（保留 `/status`、`/reasoning` 群聊可用），`Executor` 前置 fail-closed + 5 语言 `"command.direct_only"` 提示；封堵 `/use` 与空 `ChatType` 旁路并补齐飞书卡片回调 `ChatType`；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单自动隐藏 `DirectOnly` 命令。

### 工具审批与原生按钮

- 扩展 `ApprovalPrompter.SendApproval(..., summary string)` + `ApprovalCleaner`，附带白名单参数键脱敏摘要，并发审批改为 `byChat` FIFO 队列拒绝盲批；修复文本回退丢 `InboundContext`、误吞 placeholder、企微提前终结流轮次、Discord 超时泄漏（共享 `ApprovalRequesterStore`）及能力自动推导。
- 新增 **Telegram**、**飞书**、**QQ** 原生审批按钮（统一经 `BaseChannel.PublishDirectInbound` 投递）；Pico Web 原生审批按钮留待后续 Wave 3.4。

### 群历史、企微多实例与并发可靠性

- Telegram/Discord/Slack/飞书/QQ/钉钉 + `whatsapp_native` 在 `ShouldRespondInGroup` 早退前旁路归档群历史；解除 `pkg/grouphistory/store.go` 7 通道硬编码（支持钉钉与多 Bot 实例），撤掉 `weixin` 群历史误声明。
- 修复 `wecom` / `wecomapp` 硬编码 `Name()`、`manager_lifecycle.go` 统一 `SetName`，补齐 `wecom` 群触发过滤与 `reqid_store` 按实例隔离。
- 收口审计遗留 **C-2**（`resourcelock` `ReleaseErr`）、**C-4**（`cron` `runningJobs` + `commitStoreLocked` 单一所有权）及 **G-4 / G-5 / G-10**（共享 `BoundedCache`）。

### 图片解码与生成体验

- 引入 `golang.org/x/image v0.49.0`（`webp`/`bmp` 子包）打通静态 WebP / BMP 解码与入站校验；`PrepareModelImage` 对 BMP 强制转码 JPEG（修复 `maxBytes <= 0` 与编码失败 fail-closed）；动画 WebP 仍返回不支持并自动回退 GIF/PNG/JPG。
- `generate_image` 调用图片生成 Provider 前先将润色后的最终提示词回发至原渠道（10 秒超时，失败仅记警告不阻断生图）。

### 升级

- 主库 Schema v4、配置 Schema v3 不变，无需数据库迁移；既有 `config.json` 可直接加载。
- 升级后，未显式配置 `dm_policy` 的受控 IM 渠道会对陌生私聊默认返回配对码提示（已在 `allow_from` 白名单内的用户不受影响）；可在 Dashboard 渠道页批准配对，或按需设为 `allowlist` / `open`。

### 验证

- GitHub Actions（提交 `8d49f527`）：PR 完整 CI run `51707906606`（6/6 Job 全绿：全量 `go test` + 核心包 `-race`、`golangci-lint`、`govulncheck`、集成测试、Web & docs、Docker 核心与 Launcher 镜像构建）与 `build` CI run `51707863244`（2/2 Job 全绿）全部通过。
- 本地静态检查：`gofmt -e`、`golangci-lint run --build-tags=stdjson,goolm --new-from-rev=v1.2.7` 及严格规则集合均为 `0 issues.`；前端离线 `prettier`、`eslint`（0 error）、`check:i18n`（5 语言 1,545 keys）、`tsc --noEmit` 与原生单测 `36/36` 通过；`./scripts/lint-docs.sh` 与 `cd site && npm run build` 通过（未在本机执行 Go 编译/单测）。

## v1.2.7

1.2.7 新增 Agnes Image 2.5 Flash 图片渠道与 LLM 提示词润色、图片缓存独立清理，语音识别切换为 TeleAI 短语音 2202011 并新增 MiMo ASR，同时合入代码审计整改与聊天列表虚拟化。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段；前端新增 `@tanstack/react-virtual`。完整说明见 [1.2.7 发布说明](docs/releases/v1.2.7.md)。

### 图片生成与缓存

- **Agnes 渠道**：新增 `agnes` Provider（`POST https://apihub.agnes-ai.cn/v1/images/generations`，模型 `agnes-image-2.5-flash`，`size` 支持 `1K`/`2K`/`3K`/`4K` 默认 `2K`，映射 8 种宽高比，`extra_body.response_format` 返回 URL/Base64），与 TeleAI 并列并通过 `active_provider` 切换；后台「工具 → 图片生成」增加 Provider 下拉与尺寸档位。
- **提示词润色**：`generate_image` 在生成前用当前 Agent 文本模型执行一次无工具快速调用，把简短需求中的对象/人物/概念展开为具体视觉特征、构图、光线、风格；20 秒超时、最多 600 tokens、结果归一化并截断到 2000 字符；失败或空响应自动回退原始提示词并记录警告。
- **图片缓存清理**：生成图片使用独立 `generate-image-*` 前缀；新增 `POST /api/tools/image-cache/clean` 与「工具 → 图片生成 → 图片缓存 → 清理图片缓存」卡片，只删除超过 1 分钟的普通 `generate-image-*` 图片，不影响 `send-image-*`、`tts-*.mp3`、目录和符号链接；后台孤儿清理覆盖两类图片前缀。

### 语音识别

- TeleAI 识别切换到同步短语音接口 2202011（`POST /aipaas/voice/v1/asr/short`），本地音频经 `ffmpeg` 解码为 16 kHz/16 bit/单声道 PCM 并按 60 秒切片以 Base64 提交；移除 `/api/asr-media/{token}` 公网媒体桥与 `public_base_url` 依赖。
- 新增 `mimo` Provider（`mimo-v2.5-asr`，OpenAI 兼容 `input_audio` data URL，wav/mp3 直传，其他格式转 wav，`language` 支持 `auto`/`zh`/`en`），并在「语音 → 语音识别」卡片与 TeleAI 切换；工具页「媒体与语音」收窄为「图片生成」。

### 代码审计整改与前端

- 记忆与安全：`pinned_core` 的 `realm`/`layer` 变更需可信 Force；supersede 目标不可读时 fail-closed，并拒绝指向 boundary 的普通 Add/自动标量替换；`/reload` 未配置 token 返回 503；`/health` 仅向有效 Bearer 请求返回 PID；配置更新复用未知字段校验，`.security.yml` 拒绝未知顶层键；`sanitizeSessionKey` 拒绝 `.`/`..`；日志目录 0700/文件 0600；解压权限归一 0644/0755。
- 可靠性与可观测性：检索通道/账本 MarkApplied/媒体发送/ROLLBACK 失败改为记录日志；重试 sleep 支持 context 取消；HTTP 重试请求安全重放并关闭被拒绝响应体；Cron 保存失败恢复 schedule；PID 临时文件唯一化并 fsync；`error_classifier`、上下文错误识别与 Seahorse FTS 触发器重建收紧。
- CI/Docker：PR/Release 移除 `pnpm audit` 的 `continue-on-error`，补显式权限与 secrets；TOS 回滚失败不再忽略；compose 默认非 root（`PICOCLAW_UID`/`PICOCLAW_GID` 1000:1000），数据目录迁移到 `/home/picoclaw/.picoclaw`。
- 前端：聊天消息列表接入 `@tanstack/react-virtual`（先过滤可见消息、动态测高、按索引锚定加载更早消息）；五语言文案补齐；升级 shadcn、Vite、TanStack Router、i18next、ESLint/Prettier 等依赖并添加 `pnpm.overrides`，使 `pnpm audit --audit-level=high` 为 0 漏洞、CI 前端安全审计恢复阻断。剩余未处理审计项见 `docs/design/code-audit-remediation-followup.zh.md`。

### 升级

- 主库 Schema v4、配置 Schema v3 不变，无需数据库迁移；既有 `config.json` 直接加载。
- 在「工具 → 图片生成」填写 TeleAI 或 Agnes API Key 后启用 `generate_image`；在「语音 → 语音识别」选择 TeleAI 或 MiMo 并填写 API Key 后启用 `transcribe_audio`；本地/入站转写需安装 `ffmpeg`。
- 图片提示词润色复用当前 Agent 文本模型，不额外配置 Key；失败自动回退原词。

### 验证

- Go 构建、`go vet`、受影响包测试与 `golangci-lint --new-from-rev=v1.2.6` 通过。
- 前端 `pnpm run test`（36 用例）、`pnpm run lint`（0 error，1 条 React Compiler 已知 warning）、`pnpm run format`、`pnpm run check:i18n`、`pnpm run build`、`pnpm audit --audit-level=high`（0 漏洞）与 `pnpm install --frozen-lockfile` 通过。
- `make lint-docs`、文档检查与站点构建通过；Agnes `apihub.agnes-ai.cn` URL/Base64 返回、TeleAI 短语音与 MiMo ASR 真实接口冒烟通过。

## v1.2.6

1.2.6 新增可选的图片生成与语音识别工具，默认接入 TeleAI（天翼 AI）Xing-Image2.0 与 Xing-Audio4.0；后台新增「媒体与语音」配置页，渠道、模型、超时等均可修改。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段，未新增 Go/前端依赖或 SILK 出站。完整说明见 [1.2.6 发布说明](docs/releases/v1.2.6.md)。

### 新增工具

- **`generate_image`**：文本生成图片，支持 1–4 张、7 种宽高比与 4 档质量；结果经 SSRF、大小、真实图片类型与尺寸校验后写入 `<workspace>/media/send-image-*` 并通过 MediaStore 发送。默认关闭、默认仅私聊。
- **`transcribe_audio`**：转写公网音频 URL 或 workspace 内音频文件，支持热词、场景提示、智能润色级别、说话人分离与方言翻译；返回文本给模型，默认不发送聊天消息。默认关闭、默认仅私聊。
- 两个工具默认 Provider 预填 TeleAI 参数（`base_url`、接口路径、`model`、`task_id`、超时等），可通过后台修改，不写死。

### 渠道与配置

- 新增 `tools.generate_image` 与 `tools.transcribe_audio`；密钥与 App ID 仅写入 `.security.yml`，后台 API 只返回 `api_key_set` / `app_id_set` 并支持清除。
- 图片生成与语音转写默认总超时 600 秒（60–1800），从提交时刻起算；轮询间隔分别默认 3 秒 / 2 秒（1–10）。
- 语音 ASR 实测使用 `output.task_id` 查询、兼容平台实际返回与文档版结构；启用 `transcribe_audio` 后入站自动转写优先使用该显式 Provider，旧 `voice.model_name` 路径在未启用时保持不变。
- 本地音频通过网关签名路由 `GET/HEAD /api/asr-media/{token}`（随机 token、30 分钟过期、不记日志）暴露，需配置 `public_base_url`；未配置时仅支持公网 `url`。

### 后台与前端

- 新增「工具 → 媒体与语音」设置页与 `GET/PUT /api/tools/media-config`；工具页新增两张卡片、阻塞原因 `requires_image_provider` / `requires_asr_provider` 与设置齿轮入口；配置签名纳入工具开关、Provider 配置与聊天范围。
- 5 语言（en/zh/pt-BR/bn-IN/cs）补齐文案；`tools_configuration`、`voice` 指南与站点中英文文档、`config/config.example.json` 同步更新。
- 修复 `pkg/config/security.go` 两处 `reflect.Ptr` 旧别名告警并完成前端 Prettier 格式化。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3；无需数据库迁移；既有 `config.json` 直接加载。
- 在后台「工具 → 媒体与语音」填写 TeleAI API Key（可选 App ID），再启用对应工具卡片；本地音频转写需额外配置 `public_base_url`。
- 流式 ASR（`stream_path`）暂未接线；`tools.transcribe_audio.providers.<id>.public_base_url` 需为 TeleAI 可访问的网关地址。

### 验证

- `go build -tags 'stdjson,goolm' ./...`、`go vet -tags 'stdjson,goolm' ./...` 通过。
- `go test -tags 'stdjson,goolm' ./pkg/imagegen ./pkg/audio/asr ./pkg/tools/integration ./pkg/config ./pkg/gateway ./web/backend/api ./pkg/agent -count=1` 通过。
- 前端 `pnpm run lint`、`pnpm run test`（34 用例）、`pnpm run build`、`pnpm run format` 通过；`make lint-docs`、`cd site && npm run build` 通过。
- `golangci-lint run --build-tags=stdjson,goolm --new-from-rev=v1.2.5` 与严格规则集合均为 0 issues。
- 真实接口冒烟：TeleAI 图片生成 1 张 normal / 4 张 highres / 1 张 lowres 与 16:9 映射通过；非流式 ASR 示例 WAV 返回文本。

## v1.2.5

1.2.5 新增可选的 `bilibili` 与 `xiaohongshu` 本机命令行集成工具，并明确服务端需安装的外部组件。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段，未新增 Go/前端依赖或 SILK 出站。完整说明见 [1.2.5 发布说明](docs/releases/v1.2.5.md)。

### 新增工具

- **`bilibili`**（封装 `bili`，`uv tool install bilibili-cli`）与 **`xiaohongshu`**（封装 `xhs`，`uv tool install xiaohongshu-cli`）默认禁用；后台工具页各有一张卡片，对应命令不在 `PATH` 或用户级 uv 目录（`$XDG_BIN_HOME`、`~/.local/bin`、`~/.local/share/uv/tools/bin`）时显示阻塞原因 `requires_bili_cli` / `requires_xhs_cli`，描述写明需先安装命令行工具。
- 工具内部用 `os/exec` 直接调用 CLI，不经过 `exec` 工具、不拼接 shell；参数按白名单构造。只读动作在私聊和群聊均可用；登录/退出及所有写动作仅私聊，删除类动作需 `confirm=true`。
- 本地文件参数限制在 workspace 内，拒绝绝对路径、`~`、`..` 与符号链接逃逸；`bilibili audio` 输出固定到 `<workspace>/media/bilibili-audio-*`。`bilibili audio` 默认切分模式需选装 PyAV（`uv tool install 'bilibili-cli[audio]'`），`no_split` 不需要。
- `login` 支持 `method=qrcode`（二维码 PNG 发到当前聊天，后台轮询最长约 4 分钟，结束后发固定通知、不唤醒模型；全局同一时间仅一个登录进程）与 `method=cookies`（模型转发用户粘贴的 Cookie，原子写入 `~/.bilibili-cli/credential.json` 或 `~/.xiaohongshu-cli/cookies.json`，再用 `status` 校验，失败恢复旧文件）。凭证由 CLI 管理，工具结果与日志不回显凭证。
- 后台配置签名纳入两个工具开关；5 语言（en/zh/pt-BR/bn-IN/cs）补齐状态文案；支持 `PICOCLAW_TOOLS_BILIBILI_*` / `PICOCLAW_TOOLS_XIAOHONGSHU_*` 环境变量前缀。
- 新增 6 笔提交（配置、公共 CLI 执行/解析与登录锁、两个工具动作、宿主固定通知接线、后台卡片/状态/签名、文档与站点），并补充配置/工具/API/五语言相关单测。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3；无需数据库迁移。
- 服务端安装 `bili` / `xhs` 命令（工具会自动查找用户级 uv 目录；仍找不到时可在 `/usr/local/bin` 创建链接：`sudo ln -s ~/.local/bin/bili /usr/local/bin/bili`、`sudo ln -s ~/.local/bin/xhs /usr/local/bin/xhs`），再到「工具」页开启对应卡片；默认禁用状态下不会触发任何 CLI。
- 已有的 `config.json` 直接加载；新字段缺失时保持禁用默认值。
- 需要 `bilibili audio` 默认切分时安装 `uv tool install 'bilibili-cli[audio]'`；不需要浏览器、Camoufox、Xvfb、ffmpeg 或其他 Python 包。

### 验证

- `go test -tags 'stdjson,goolm' ./pkg/config ./pkg/tools/integration ./pkg/tools ./pkg/agent ./web/backend/api -count=1` 通过。
- 前端 `pnpm run lint`、`pnpm run build` 通过；`make lint-docs`、`cd site && npm run build` 通过。
- 真实只读冒烟：通过工具代码调用 `bili hot` / `bili search` 成功返回结构化 JSON；`xhs status` / `xhs search` 在未登录环境返回 `not_authenticated` 明确错误；小红书无头扫码流程能输出二维码 URL 标记并按预期轮询。

## v1.2.0

1.2.0 是全仓代码审查全面整改与工程质量升级版本（17 笔整改提交，Phase 1 → Phase 5）。主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移，旧 `config.json` 可直接加载；未删除或重命名任何已发布的 JSON 配置字段，未引入 SILK 出站编码。完整说明见 [1.2.0 发布说明](docs/releases/v1.2.0.md)。

### 安全与治理加固

- 多 Bot 实例密钥脱敏重构（基于 `bc.GetDecoded()`）。将 `IPAllowlist` 外移。Dashboard 认证库 `0600`、setup 限流与 `generateSecureToken` fail-closed。
- 全仓日志脱敏与会话目录/文件 `0700`/`0600`。`ExecTool` 多行/目标路径/会话归属校验与超时杀进程组。`ToolRegistry.Clone` 保留 `chatPolicy`。`SkillInstaller`、`RunProgramTool` 与 `bwrap` 挂载收紧。
- 代理模式 DNS SSRF 校验。Seahorse 遗忘摘要 DAG 方向修复。Memory API 统一走 `MemoryService`。Egress 绕过闭环与 `openai_compat`/`azure` 重定向校验。
- 前端 `<a href>` 与 `SafeMarkdown` XSS 防护加固，`memory-api.ts` 接入 `launcherFetch`。

### 并发、可靠性与 1.1.6 合规闭环

- 解除 `handleResetConfig`、`SubTurn` `modelMu`、`JSONLStore` 分片锁死锁；修复 `channels/manager`、`grouphistory`、`whatsapp` 竞态与闭通道 panic。
- 修正 Gateway 启停序与热重载防双跑、`CronService` 唤醒缓冲与异步执行、`outbound_outbox` 保留最新与 `unknown`/`partial` 不重放。
- `pkg/resourcelock` 非 Unix/Windows 平台兜底实现改为 fail-closed 返回错误。完成 1.1.6 合规审计余项闭环。消除 7 处 `go vet copylocks`（`Config.sensitiveCache` 改为 `sync.Map` + `weak.Make` + `runtime.AddCleanup`）。

### 性能与前端优化

- 零分配向量余弦扫描、`applyMMR` 降阶、`RecoveryStatus` 版本缓存、`seahorse` 索引与单连接、`LoadConfig` 单次解析与反射缓存、`ContextBuilder` 热路径去 YAML 解析与二分预算裁剪、`evolution` 批写草稿与 Judge 状态记忆。
- 前端 5 语言 locale 动态 `import()` 懒加载、精简代码高亮、字体子集裁剪、日志稳态 ID 与后台降频轮询、流式 Markdown/代码拆行优化与请求竞态守卫，生产入口主包从 `956.26 kB` 降至 `561.73 kB`（gzip `173.26 kB`，降幅约 41%）。

### 架构重构与工程质量

- 19 个超千行 Go 源码文件同包拆分为 61 个高内聚子模块；前端 `memory-page`/`config-sections`/`models-page` 模块化拆分、`window.confirm` 清零、共享 `<LanguageSwitcher />` 五语言一致与 `check-i18n.mjs` 静态引用校验（5 语言 1,442 keys / 1,612 静态引用）。
- 修复 `go vet` 全仓 0 告警、清理高价值 `golangci-lint` 存量（`rowserrcheck`/`ineffassign`/`wastedassign`/`unused`/`unconvert`/`errname`/`mirror`/`musttag`/`nolintlint` 全清零），迁移 `gomodguard` 至 `gomodguard_v2` 并正式启用 `ineffassign`。
- CI（`pr.yml`/`release.yml`/`pages.yml`/`nightly.yml`）、`web/Makefile` 与 `docker/Dockerfile.launcher` 补齐 `stdjson,goolm`、`-race`、`pnpm run format`/`test`/`audit` 与发布区间 + 全仓高价值门禁；新增 `pkg/tokenizer` 单测与零新依赖 Node 原生前端纯逻辑单测（`web/frontend/tests/`，34 用例）。

### 升级

- 主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载。

### 已知边界

- 嵌套无 user namespace 沙箱环境（如部分容器）无法运行需要 `bwrap` 创建 user namespace 的测试。
- 离线环境未调整 `web/frontend/package.json` 的 `dependencies`/`devDependencies` 分组（代码侧 `ui/popover.tsx` 已切至 `radix-ui`，可在联网环境同步更新锁文件）。
- 真实租户/平台端到端验收仍需在部署环境完成。

## v1.1.7

1.1.7 是长期记忆 boundary 变更审批版本。主库 Schema 保持 v4、配置 Schema 保持 v3，旧 `config.json` 保持兼容；不需要数据库迁移。完整说明见 [1.1.7 发布说明](docs/releases/v1.1.7.md)。

### 新增

- 新增 Web 渠道 boundary 提案审批：模型只能从 `memory.boundary_proposal_channels` 中配置的 Pico 类型 Web 聊天实例发起 `boundary_add` / `boundary_correct` 提案，提案先写入 `memory_change_plans`（pending，24 小时后过期），不改变实际记忆、不进入提示词；Owner 在记忆页手动批准后才执行，也可拒绝。IM 渠道、模型、IM/CLI 均不能批准；`supersedes_id` 指向 boundary 也改走提案，堵住间接删除 boundary 的旁路。无数据库 Schema 变更。
- 记忆设置页新增「边界提案渠道」复选框；新增 `/api/memory/plans/{id}/reject`，前端五语言补齐。

### 修复

- `supersedes_id` 指向 boundary 时不再允许普通 chat 写入，改为 pending 提案；直接 boundary add/correct 仍保持 chat 拒绝。
- 修复 `CronService` 在 `Start` 后立即 `Stop` 时可能永久阻塞的竞态：启动 goroutine 在创建时捕获 `stopChan`，避免读取被 `Stop` 置空的字段；新增 `TestCronServiceStopImmediatelyAfterStart` 回归测试。

### 工程维护

- 全量 Prettier 格式化 `web/frontend`。
- 清理 `memory-page.tsx` 的 8 个 `react-hooks/exhaustive-deps` warning；加载函数改为 `useCallback` 并补齐依赖，保持原有挂载加载与手动刷新行为。
- 修复 `send_image` 集成测试的临时目录清理竞态：测试等待后台候选下载/清理完成后再释放 workspace，不改运行时行为。

### 升级

- 主库 Schema 保持 v4、配置 Schema 保持 v3，无需数据库迁移；旧 `config.json` 可直接加载。
- `memory.boundary_proposal_channels` 缺省时等价于 `["pico"]`；显式 `[]` 可禁用 boundary 提案。只有 Pico 类型 Web 聊天实例符合条件。

### 已知边界

- 本次只开放 boundary 的 `add` / `correct` 提案；`archive`、`restore`、永久 `forget` 等仍无模型提案入口。
- 审批只通过 Dashboard 完成，没有 CLI 审批命令；审批 UI 只支持批准/拒绝，不支持审批时改正文。
- Boundary 提案在批准前不参与提示词或检索；批准后的规则仍是不可信内容，不会授予工具、网络或权限能力。

## v1.1.6

1.1.6 是配置保存与定时任务的跨进程并发修复版本。主库 Schema 保持 v4、配置 Schema 保持 v3，旧 `config.json` 保持兼容；不需要数据库迁移。完整说明见 [1.1.6 发布说明](docs/releases/v1.1.6.md)。

### 修复

- 配置写锁改用独立命名空间 `config-write:<canonical path>`，不再与运行中 Gateway 持有的 `config.json` 共享数据锁冲突；修复 Dashboard/CLI 在 Gateway 运行时保存任意配置等待 15 秒后返回 `config: acquire write lock: resourcelock: resource busy` 的问题。
- 配置写锁目录改为配置文件同目录的 `.locks`（默认仍在 `PICOCLAW_HOME/.locks`），避免 `PICOCLAW_HOME`/`-home` 不一致导致跨进程锁目录不统一；整机还原与配置写入协调同一写锁，全量备份快照配置对期间持有配置共享读锁。
- `config.json` 与 `.security.yml` 发布改为先复制 `.bak-*` 备份再原子 rename 覆盖，第二次 rename 失败回滚第一份，消除旧文件先移走造成的文件缺失窗口；`LoadConfig` 获取共享配置读锁，避免读取到混合代次的配置对。
- `CronService` 为 `<workspace>/cron/jobs.json` 的创建、更新、删除、启停、到点重置与执行结果写回增加跨进程文件锁（`<workspace>/cron/.locks`），持锁后重新从磁盘加载最新任务再合并修改；修复 Gateway、Dashboard 与 CLI 并发操作时互相覆盖任务或运行状态的问题。
- 整机归档排除 `workspace/cron/.locks/`。

## v1.1.5

1.1.5 是基于 `d165d3e1` 代码审查的 66 项（P1/P2/P3）安全与可靠性整改版本。主库 Schema 保持 v4、配置 Schema 保持 v3，未新增已发布配置字段的删除项，旧 `config.json` 保持兼容；不需要数据库迁移。完整说明见 [1.1.5 发布说明](docs/releases/v1.1.5.md)。

### 记忆与备份

- 清理任务增加租约 fencing：`lease_owner` 含唯一领取令牌，清理期间续租，租约丢失后旧回执/终态写入被拒绝；删除前中断的 `running` 任务不再因 `root_no_match` 自动提升为 `verified_absent`，未获独立缺失证明时保持阻塞。
- 记忆备份主库与账本在双方 `BEGIN IMMEDIATE` 写事务下取同一逻辑时点快照；manifest 新增 `pairing_version`、主库 revision、账本最高 seq/pending/blocked/applied 数量与义务摘要，写入后按配对证明回读校验。
- 还原账本比较改为严格模式：核对 UUID、key ID、水位和逐项义务（request/selector/manifest 身份与状态）；活动账本缺失、损坏或不可读 fail closed，不再静默放行；仅真正未初始化的工作区允许异身份迁入。
- 新增 owner-only 灾备还原路径，要求精确确认短语 `REPLACE-UNVERIFIED-MEMORY-LEDGER`（记忆归档）或 `REPLACE-UNVERIFIED-FULL-INSTALL`（整机归档）；常规 CLI/仪表盘命令不暴露该开关，标准还原命令参数保持不变。
- 恢复健康新增 `applied_unverified`（`applied_forget_unverified`）：`applied` 账本义务在主库中找不到对应删除/重放操作时长期记忆保持未就绪。
- 整机归档解压增加累计预算（最多 50,000 条目、展开 16 GiB、单路径 4,096 字节/64 级、config 32 MiB、manifest 2 MiB、gzip 尾部 1 MiB），并做 manifest 双向校验；回滚按记录的清单逆序恢复原路径，拒绝路径重叠与跨文件系统移动。资源锁统一迁移到 `PICOCLAW_HOME/.locks` 的 OS 建议锁。
- 记忆批量修复 apply 需要提交预览的 `filter_fingerprint`、`expected_count`、`expected_revision`，过期返回 HTTP 409。

### 渠道与消息终态

- 出站发送统一返回 `confirmed/partial/failed/unknown` 终态；outbox 只在 `confirmed` 时删除记录，`unknown`/`partial` 不自动重放；媒体按稳定 `PartID` 只重试未确认分片。
- 排队入站消息改为原子落盘（fsync + rename）、逐条 claim/ack，恢复过程不清空新消息；停机先停止接单再限时排空 worker，未发出项走失败回调。
- 主动投递回执区分 `sent/partial/unknown/failed`，HTTP 仅 `sent` 返回 200，非 `sent` 返回 502。
- 企业微信应用强制加密回调，拒绝明文消息，校验签名、5 分钟时间窗与 nonce/MsgId 重放，并核对 `corp_id`/`AgentID`。
- MaixCam 增加逐设备 HMAC-SHA256 挑战认证；未配置设备或认证失败直接断开，回复按 `device_id` 定向发送，不再广播；同一设备重复连接被拒绝。
- MQTT TLS 默认校验证书链与主机名，支持 `tls_ca_file` 与客户端证书；Email 要求配置可信 `authserv_id` 并校验 DMARC/DKIM/SPF 对齐（SPF 按 `smtp.mailfrom`）；LINE 不再声明出站媒体能力，工具在下载/合成前返回明确错误；渠道别名热更新按声明的 `type` 与凭据值生成指纹。
- USB 设备通知默认脱敏序列号，必须显式配置私有 `devices.notify_channel`/`notify_chat_id`；`devices.reveal_serial` 控制是否显示完整序列号。

### 主动投递、心跳与 Evolution

- 主动目标注册表带持久单调 generation 与跨进程锁，每次读取刷新，撤销/删除即时生效。
- 心跳仅允许明确的 private/direct 目标，未知与群聊 fail closed，不再写回最近入站；失败/未知主动候选最多重试 3 次（10 分钟退避）；仅精确 `HEARTBEAT_OK` 视为静默；主动投递 Service/HTTP 与 SessionSync 支持原子启停。
- Evolution 外部 LLM 调用新增 `evolution.llm_enabled`（默认 false）与 `evolution.llm_allowed_receivers`（默认空）；逐次校验目标 provider/model 与记录来源 provider/model，私有或缺失来源标记的记录本地降级。

### Dashboard、认证与更新器

- Launcher 默认只监听回环；首次设置密码需要一次性 setup token（`$PICOCLAW_HOME/launcher-setup-token` 0600 或 `PICOCLAW_LAUNCHER_SETUP_TOKEN`，请求头 `X-PicoClaw-Setup-Token` 或 JSON `bootstrap_token`），密码存储原子仅空初始化，并发 setup 返回 409。
- Dashboard 会话改为服务端独立随机令牌哈希 + TTL；登出只吊销当前会话，改密吊销全部会话，重启失效；登录限流与访问控制共用可信代理 `ClientIPResolver`，桶上限 4096。
- 更新器只接受官方仓库 `wenyinos/picoclaw` 的 `stable`/`nightly` 渠道与固定目标二进制；Dashboard 拒绝自定义 `url`/`binary`；增加 HTTPS 主机白名单、跨源重定向限制、严格摘要、平台/架构与二进制名校验；仍强制 SHA-256 摘要，CLI 自定义源需 `--allow-custom-source`。
- 配置保存统一写锁与 `config.json`/`.security.yml` 两文件原子配对（失败回滚、0600）；保存无关设置不覆盖自定义 `session.dimensions`；停用 MCP 保留 headers/env 草稿；清空温度提交 `null` 恢复默认。配置热重载使用主配置+`.security.yml` 复合内容哈希，latest-wins，候选服务/渠道先启动再切换，失败保留旧代；Cron 创建/更新单次原子持久化。
- 前端修复记忆修复预览竞态 guard；Instructions GET 返回 revision/ETag、PUT 要求 If-Match（缺失 428/过期 412），读取失败禁编辑并可重试；聊天切换用代次防止晚到历史覆盖；Cron 仅改名不提交 schedule；会话历史 API 支持 `limit`/`before` 分页，前端默认最近 80 条并上滑加载。
- 五语言补齐缺失键并新增 `pnpm run check:i18n` 脚本校验键集合、占位符与复数形状。

### 模型、媒体、配置与工具

- 模型流缺失协议完成信号时返回类型化截断错误，不补 `stop`、不执行截断流中的工具调用；跨源重定向拒绝携带敏感自定义头；父 ctx 超时不写入模型冷却；MCP Close 有界等待与超时错误；Codex CLI 提升行缓冲并区分完整成功、带部分文本失败与截断。
- 图片在完整解码前执行单图 40MP、每轮累计 80MP 预算并拒绝未知格式；ASR 分段限 2 MiB/60 秒、固定 worker/有界队列/超时，日志不记录转录正文。
- TTS 输出校验真实 MP3 帧结构（含 CBR/VBR 与 Xing/Info/VBRI 头）；Qwen/Voice Studio 二次下载复用 `http_guard`，新增 `voice.tts.providers.<id>.private_host_whitelist`/`allow_private_hosts`；Provider 错误脱敏并映射 API 状态码；语音清理只匹配 `tts-*.mp3` 普通文件。
- ClawHub 解压增加全包累计预算与 staging 原子发布；文件写入 `overwrite=false` 使用原子 no-replace；`onboard` 默认只补缺不覆盖用户模板/skills，旧 `AGENTS.md` 继续生效，`--reset-workspace` 显式重置并备份。

### 安全与发布

- 发布工作流参数与环境变量分离并校验版本/提交来源；GoReleaser/Release 默认先创建草稿、校验制品后再按输入发布，避免预发行提前公开；TOS `latest` 只允许前进到更高稳定版，串行加锁并暂存/回滚切换。
- Docker workflow 与 Compose 使用本仓库 Dockerfile 构建本地镜像并注入版本/提交/构建时间构建参数，Launcher 宿主端口默认回环，首次 setup token 可配置。
- MaixCam 安装器固定默认版本 `v1.1.5` 与仓库，下载 `checksums.txt` 校验 SHA-256，暂存验证必需二进制（`picoclaw`、`picoclaw-launcher`；TUI 可选）后原子切换，失败恢复旧安装与链接；不再要求 TUI。
- Docusaurus 断链改为 `throw`，站点 `engines.node` 提升到 `>=22.0`。
- DOC-01 Echo 示例说明改为只接受 `Authorization: Bearer` 且配置使用嵌套 `type/settings`；DOC-02 修正 Cron 中文工具参考默认值。

### 更正

- v1.1.2 曾记录“历史 `tts-*.silk` 缓存仍会被清理”。当前合同已更正：手动清理与后台孤儿清理只匹配 `tts-*.mp3` 普通文件，`.silk` 文件保留不动。
- 更新器曾要求发布者签名与构建注入公钥；当前已彻底移除签名校验代码、相关依赖与公钥变量，只保留官方来源、严格 SHA-256、平台/架构与固定目标校验。

### 验证入口

```text
go test -tags 'stdjson,goolm' ./pkg/memstore ./pkg/statebackup ./pkg/channels ./pkg/agent ./pkg/heartbeat ./pkg/proactive ./pkg/evolution ./pkg/media ./pkg/audio/... ./pkg/providers/... ./pkg/updater ./pkg/config ./pkg/tools/... ./pkg/gateway ./web/backend/api ./cmd/picoclaw/internal/memory -count=1
pnpm --dir web/frontend run lint
pnpm --dir web/frontend run build
pnpm --dir web/frontend run check:i18n
make lint-docs
cd site && npm run build
```

真实租户/平台、Docker 集成、真实发布与线上部署未包含在本地文档任务中，仍需在对应环境验收。

## v1.1.3

1.1.3 增加数据库备份/还原与整机迁移，主库 Schema 保持 v4、配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 新增

- 记忆设置页增加「备份与还原」，支持「记忆备份」与「整机迁移」两种范围。
- 记忆备份：合并 WAL 后用 `VACUUM INTO` 生成主库与 `forget-ledger.db` 快照，打包为 `memory/backups/memory-backup-<时间>.tar.gz`，写入后回读校验，按 `memory.backup_retention` 轮转（默认 2）。
- 整机迁移：生成 `PICOCLAW_HOME/backups/full-backup-<时间>.tar.gz`，包含配置、`.security.yml`、launcher 登录库、模型目录、home state/skills 与 workspace 会话/SQLite 快照；排除 logs/cache/media/runtime-user-env/嵌套备份。归档为 0600 明文，不加密。
- 还原采用排队 + 启动前应用：校验 SHA-256、SQLite 完整性、Schema、账本身份后暂存；记忆还原在打开 Store 前应用，整机还原在读取配置前应用。现有文件移动到 `pre-*-restore-*`，失败自动回滚；旧账本归档会被拒绝。
- 新增取消待还原、最近还原报告与恢复后健康状态（Schema、账本、intent、cleanup）。
- 新增跨进程锁与创建后回读校验；WAL checkpoint 持续 busy 时返回警告。
- 新增 `memory.backup_retention`、`memory.backup_auto_enabled`、`memory.backup_interval_hours`；gateway 可定时创建记忆库备份（默认关闭）。
- `memory` 工具新增 `backup`、`list_backups`、`restore_backup`；还原仅预览，必须由 owner 在仪表盘确认。
- CLI 新增 `memory backup`、`list-backups`、`restore`、`cancel-restore`；整机还原支持停止进程后 `--apply`。
- 新增 API：`GET/POST /api/memory/backups`、`POST/DELETE /api/memory/backups/restore`。

### 验证

```text
go test -tags 'stdjson,goolm' ./pkg/memstore ./pkg/statebackup ./pkg/tools ./pkg/gateway ./web/backend/api -count=1
pnpm --dir web/frontend run lint
pnpm --dir web/frontend run build
make lint-docs
cd site && npm run build
```

本地未执行最终构建/测试，发布验证以 GitHub Actions 结果为准。

## v1.1.2

1.1.2 删除 SILK 出站功能并恢复 MP3 发送。主库 Schema 保持 v4，配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 删除

- 删除 `pkg/audio/silk`、QQ/微信 SILK 转换、`media.StoreGenerated`、前端 SILK 开关与示例配置字段。
- 删除 `go-silk`、`go-mp3` 依赖。
- `voice_silk_enabled`、`voice_max_seconds` 保留为 Deprecated 并忽略，保证旧配置仍可加载。

### 恢复

- QQ：`send_tts` MP3 直接以 `file_type=3` 语音上传，不再转 SILK。
- 微信：`send_tts` MP3 作为完整文件附件发送，不再发送 `voice_item`。
- 历史 `tts-*.silk` 缓存仍会被清理，但不再生成新的 SILK 文件。

### 原因

- QQ 参考实现使用 silk-wasm；go-silk 输出码率约 18 kbps、电平低约 4.6 dB，QQ 客户端无法播放。SILK 可解码不等于平台可播放。
- 微信 iLink 会静默丢弃 bot 方向的 `voice_item`（API 返回 0，客户端无气泡），官方插件也从不发送 VOICE。

### 已知边界

- 微信不支持原生语音气泡，这是平台限制。
- QQ 语音条依赖平台对 MP3 的原生支持；拒绝时按文件发送。
- 不提供 SILK 编码、44.1kHz 重采样、音色克隆或长音频拆分。

## v1.1.1
## v1.1.1

1.1.1 是 SILK 语音条修复补丁。主库 Schema 保持 v4，配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 修复

- QQ/微信的 SILK 转换条件接受 `voice` 类型：`send_tts` 产出的媒体部件类型是 `voice`，此前只判断 `audio`，导致启用 `voice_silk_enabled` 后仍发送 MP3 文件。
- QQ 将 `voice` 类型纳入时长检测和语音条分类；转换成功后以 `.silk`、`FileType=3` 上传，不再降级为普通文件。
- 微信 `outboundMediaKind` 支持 `voice + audio/silk`，上传类型为 voice、`encode_type=6`。
- SILK 跳过原因不再静默：超限、非 24kHz 单声道或编码失败写入明确 warn 日志；不支持的架构保持静默回退。
- 新增微信端到端模拟测试、QQ `voice` 类型上传测试，并用服务端真实 22.968 秒 24kHz 单声道 MP3 验证编码成功。

### 升级

- 直接替换二进制并重启 gateway/launcher；主库与配置 Schema 均不变。
- 微信/QQ 保持 `voice_enabled=true` 与 `settings.voice_silk_enabled=true`。
- 部署后发送一条语音请求验收；若仍回退文件，`gateway.log` 会记录具体跳过原因。

### 已知边界

- 真实微信/QQ 客户端的语音条展示仍需部署后验收。
- SILK 仍只接受 24kHz 单声道输入，不提供 44.1kHz 重采样、音色克隆或长音频拆分。

## v1.1.0
## v1.1.0

1.1.0 是 IM 补全版本：把 P0 出站可靠性、SILK 语音条、五语言机器人菜单和 P1 渠道能力一次完成。主库 Schema 保持 v4，配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 新增

- 机器人固定文案五语言：`agents.defaults.bot_language` 默认 `zh`，可选 `en`、`pt-BR`、`bn-IN`、`cs`；覆盖 `/menu`、`/help`、`/session`、`/status`、`/model`、`/workspace`、`/history`、`/context`、`/delivery`、usage 与错误等固定文本。模型自由回复不强制语言。
- QQ / 微信 SILK 语音条（可选）：`voice_silk_enabled` 与 `voice_max_seconds`（5/15/30/60），内置纯 Go 编码器，24kHz 单声道 TTS 转 SILK；超时或编码失败完整文件发送。riscv64/loong64 与 `-race` 构建明确返回 unsupported。
- 工具调用原文防护：最终回复、流式 Update/Finalize 和 `message` 工具统一拦截 `<run_code>`、`<function_calls>`、`antml:` 等协议原文。
- 出站失败 outbox：最终发送失败写入 `<workspace>/state/outbound-failed.json`（0600、原子写），每聊天最多 4 条、最多重试 3 次，`delivery_unknown` 不自动重试。
- Telegram 访问控制：`dm_allow_from`、`group_allow_from`、`command_allow_from` 分别限制私聊、群聊和命令执行；留空回退渠道 `allow_from`，命令白名单为空保持原行为。
- 飞书 P1：群聊提及时自动开启话题（`auto_topic_on_mention`）、同话题后续免 @、`/menu` 卡片按钮回调（`native_command_panel`）、`/new` 后助手中心卡片（`assistant_center_card`）、语音输入且渠道开启语音回复时自动调用 `send_tts`。
- 钉钉 P1：`reply_format=card|text`、`card_menu` 将 `/menu` 渲染为 AI 卡片，失败回退文字菜单。
- WhatsApp LID 自聊：识别 `@lid` 自聊并禁用消息编辑，改为发送新的完整回答。
- 每 bot 管理：渠道实例支持 `agent_id` 与控制台 `alias`；`/workspace` 的聊天级覆盖优先。控制台新增身份卡片、Agent 下拉、连接测试与诊断复制。
- 连接测试：`POST /api/channels/{name}/test` 对 Telegram、Discord、Slack、飞书、钉钉、QQ 执行凭证/连通性探测，返回阶段、原因码、HTTP 状态与耗时，不返回 token 或原始响应；不创建会话、不调用模型。

### 修复

- 飞书卡片菜单按钮此前只展示不回调；启用 `native_command_panel` 后回调只接受菜单白名单命令，不接受任意文本。
- 出站最终发送失败不再静默丢失，失败阶段与重试次数有持久记录。

### 升级

- 旧配置无需修改；新增字段全部可选。`FeishuSettings.voice_enabled` 保留为兼容字段，控制台与运行时以渠道级 `voice_enabled` 为准。
- 如需机器人菜单显示中文以外的语言，在后台「设置 → 菜单语言」或 `agents.defaults.bot_language` 中选择。
- QQ/微信语音条默认关闭；开启前先确认 TTS Provider 已配置，且音频为 24kHz 单声道 MP3。

### 已知边界

- 飞书、钉钉、WhatsApp 的 P1 能力通过单元测试与协议级测试验证，未在真实企业租户/账号上完成人工验收。
- 连接测试是凭证与连通性探测，不是向真实聊天发送测试消息。
- SILK 不支持 44.1kHz 输入，不提供音色克隆或平台原生表情。

## v1.0.1

1.0.1 是 Matrix E2EE 媒体补丁：加密房间支持图片、文件、音频、视频收发。主库 Schema 保持 v4，配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 新增

- Matrix E2EE 加密媒体：发送前使用 AES-256-CTR 加密并上传密文，事件携带 `file` 对象而不是明文 `url`。
- 入站加密媒体：下载后校验 SHA-256 与 Matrix 文件元数据，解密后再写入 MediaStore；`info.mimetype` 缺失时按文件名扩展名回退。
- 加密房间内的明文媒体事件会在加密前被拒绝，避免附件以明文发出。

### 边界

- 设备验证、密钥备份/SSSS、交叉签名 UI 与加密缩略图生成仍未提供。
- 加密媒体通过 httptest/mock 传输验证；Matrix 真实账号验收仍需在部署环境完成。

## v1.0.0

1.0.0 是 IM 能力版本：补齐 dsh-im 5.13.0 覆盖的渠道与共享能力。`dsh-im` 指 DeepSeek Harness（DSH）的 IM 接入插件，是外部项目；本版本以其渠道能力面作为对齐目标，不引入运行时依赖。主库 Schema 保持 v4，配置 Schema 保持 v3，旧 `config.json` 可直接加载，不需要数据库迁移。

### 新增

- 新增企业微信自建应用渠道（`wecom_app`）：HTTP 回调、AES 验签解密、媒体收发、Markdown 回退与访问令牌缓存。
- 新增邮件渠道（`email`）：IMAP 轮询未读邮件、SMTP 回复、附件入媒体库与邮件线程头。
- 恢复 Matrix 渠道：CS API 长轮询、线程、HTML、媒体、编辑式流式、typing 与 reaction；`e2ee_mode=optional/required` 通过 goolm 启用 Olm/Megolm 文本加密，加密存储独立持久化。
- 新增 iMessage 渠道：所有平台编译并保留配置入口；macOS 使用 Messages.app，其他平台可使用 `bridge_command`，支持文本与图片/文件附件，不可用时明确报错且不影响 gateway。
- 新增群历史归档（可选）：独立 SQLite + 文件归档、14 天滚动保留、`group_history` / `group_file` 工具；默认关闭，仅 Telegram、Discord、Slack、飞书、QQ、WhatsApp 群聊采集。
- 新增可选的群历史上下文注入：`tools.group_history.inject_into_context` 默认关闭，按条数与字符预算注入不可信引用块。
- 新增每渠道「排队 / 插话」模式：`message_mode=steer|queue`，默认保持现有插话行为；排队消息持久化到 `<workspace>/state/pending-inbound.json`，重启后 24 小时内恢复；在途任务写入日志，重启后向原聊天发送一次中断提示，不重放任务。
- 新增上下文增强：按群聊/私聊分别配置来源字段与提示词。
- 新增工具审批：`tools.approval` 可为指定工具启用聊天内审批；Discord 使用批准/拒绝按钮（仅发起人可操作，失败回退文字），其他渠道使用文字回退；控制台「工具 → 工具审批」可配置开关、工具列表与超时。
- 新增主动投递：稳定 `bot_id` + `target_id` 目标管理、带鉴权的 `/api/proactive/send`、控制台目标管理与测试发送；可用 `/delivery bind` 开启可选的会话双向同步。
- 新增入站图片策略：原图大小、单条数量、模型副本大小与总量限制，并支持缩放/JPEG 重编码。
- 新增机器人命令：`/new`、`/status`、`/version`、`/model`、`/reasoning`、`/compact`、`/session`、`/workspace`、`/history`、`/steer`、`/batch`、`/send`、`/cancel`、`/menu`。
- 飞书：交互卡片流式、`step_push_mode=live` 原生思考过程（COT）、线程回复、合并转发展开与命令菜单；钉钉：AI Card 流式、媒体上传、Markdown 回退；Slack：原生流式 + `chat.update` 回退、bot/app 白名单；Discord：自动 Thread 与编辑式流式；企业微信：流卡轮换与工具进度；QQ：Markdown 回退、进度与原生按钮菜单（`menu_keyboard`）；微信：发送额度队列与 1800 字符分段；WhatsApp native：访问模式、已读/typing、媒体、编辑与 2,000 条引用缓存。

### 工程

- 新增渠道能力登记 `pkg/channels/capabilities.go`；群历史独立库不改变主库 Schema v4。
- 控制台新增「群聊记录」「主动投递」页签、渠道排队/上下文增强配置与新增渠道配置页；五种 UI 语言同步；渠道配置页支持新增/删除机器人实例（多实例独立配置）。
- 新增 `group_history` / `group_file` 工具卡与配置签名；新增渠道接入 gateway、catalog 与密钥字段映射。
- 旧 `config.json` 保持严格字段兼容；所有新能力默认关闭或保持原行为。

### 验证

- `go build -tags 'stdjson' ./...`
- `go build -tags 'stdjson,goolm' ./...`
- `go test -tags 'stdjson,goolm' ./pkg/config ./pkg/commands ./pkg/agent ./pkg/grouphistory ./pkg/proactive ./pkg/channels/... ./pkg/gateway ./pkg/tools/... ./web/backend/api -count=1`
- `go test -tags 'stdjson,goolm,whatsapp_native' ./pkg/channels/whatsapp_native -count=1`
- 前端 `pnpm run lint` + `pnpm run build`
- `make lint-docs`
- `cd site && npm run build`

## v0.9.35

### 新增

- 记忆页将「数据库迁移」与「数据库修复」合并为「数据库维护」单一入口，迁移、修复与 0.7.26 一次性升级向导集中展示。
- 记忆页各标签增加用途说明；数据库维护页说明操作范围、确认与备份行为。
- 记忆设置保存后刷新 Gateway 状态，需要重启时在右上角显示「重启 Gateway」按钮，并增加保存中与保存提示。

### 修复

- 增加检索证据门槛：无词面、锚点、时间或有效语义证据的条目不再仅凭 importance/recency 进入结果，无证据查询可返回空。
- `memory.semantic_min_similarity` 默认值由 `0.40` 调整为 `0.50`；`retrieval_min_score` 保持 `0.12`，短关键词内部下限调整为 `0.15`。
- 新增 temporal 查询画像：`几天`、`多少天`、`多久`、`多长时间`、`7天` 等数量/时长查询优先匹配明确写出时长的条目。
- 语义命中分块时，`memory` 工具返回最佳块片段并保留 entry ID；提示词注入标记 `layer/realm/chunk`，不再返回整条长文。
- 未分块条目的整条向量只作为召回兜底并降低权重，不再与块向量等权排序。
- 修正 profile/realm 排序：短英文 profile 不再压过主题记忆；`inject_fictional=true` 时仍交替合并 real/work 与 fictional，但首个位置跟随实际最高分 realm。

### 工程

- 新增时间查询、块片段、整条向量降权、profile 排序、realm 交错、无证据查询等回归测试。
- 主库 Schema 保持 v4，配置 Schema 保持 v3，无数据库迁移；两个语义检索阈值仍为可选字段，旧 `config.json` 直接加载。

### 验证

- `go build -tags 'stdjson' ./...`
- `go test -tags 'stdjson' ./pkg/memstore ./pkg/agent ./pkg/tools ./pkg/config ./web/backend/api -count=1 -timeout=600s`
- 前端 `pnpm run lint` + `pnpm run build`
- `make lint-docs`
- `cd site && npm run build`

## v0.9.33

### 新增

- 长条目分块向量：新增可选表 `entry_embedding_chunks`，按标题/段落/空行切块（建议 400–800 字符、最多 32 块），检索时取同一 entry 的最佳块余弦，解决长文被整条向量平均的问题。
- 查询类型分流：短关键词以 FTS/BM25 与锚点为主，长句/疑问句以语义为主；短查询无词面命中时只允许高阈值语义兜底。
- 检索阈值：`memory.semantic_min_similarity`（默认 0.40）与 `memory.retrieval_min_score`（默认 0.12），弱候选被丢弃，无证据查询可返回空结果。
- 后台记忆设置页新增「语义最低相似度」「最终分数下限」输入，五语言同步；手动「创建索引」同时回填整条与分块向量，并报告 `chunks_processed`/`chunks_remaining`。

### 修复

- 关键词评分不再把正文一次出现直接算作 1.0；facet/predicate/subject/标题保留高分，正文按词频、首次位置和长度计分。
- FTS `bm25` 分值进入最终评分，LIKE 只作为短词/兜底通道；两字中文仍按设计走 LIKE。
- 新增 MMR（λ=0.75）抑制 aftercare/设定稿等多版本条目占满结果；近重复去重阈值保持 0.85，pinned 不再完全绕过比较。
- `memory` 工具（AllLayers）最多保留 2 条 profile；`inject_fictional=true` 时 real/work 与 fictional 交替合并。
- 分块索引渐进回填：尚无分块的条目继续使用旧 `entry_embeddings` 向量，迁移期间不出现语义检索空窗。

### 工程

- 迁移新增 `entry_embedding_chunks` 可选对象（`CREATE TABLE/INDEX/TRIGGER IF NOT EXISTS`）；`OptionalMigrations` 与设置页迁移提示同步。
- `pkg/memstore` 新增查询分类、关键词评分、MMR、realm/profile 配额、分块切分与 chunk 检索；`pkg/agent` 新增分块回填与报告字段。
- 配置新增两个可选 float 字段，范围 0–1，缺省使用内置默认；旧 `config.json` 直接加载。
- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无 v5。

### 边界

- 查询理解目前是规则版，不在热路径调用模型改写；未引入 cross-encoder rerank。
- 完整分块检索需要显式执行一次 `picoclaw memory migrate`；不迁移仍可启动并使用旧整条向量。
- 分块回填会增加一次性 Embedding API 成本；手动按钮每批最多 4 条分块处理，worker 每 5 分钟推进。
- 语义检索仍会把记忆正文发送到所选 Embedding Provider，未开启时不生成或读取向量。

### 验证

- `go build -tags 'stdjson' ./...`
- `go test -tags 'stdjson' ./pkg/memstore ./pkg/agent ./web/backend/api ./pkg/tools ./pkg/config -count=1 -timeout=600s`
- 前端 `pnpm run lint` + `pnpm run build`
- `make lint-docs`
- `cd site && npm run build`

## v0.9.32

### 新增

- 后台「配置 → 智能体」新增「最大并行会话数」下拉框（1–8，默认 1）：1 = 串行，2–8 = 不同会话并行；同一会话始终串行，会话内新消息进入 steering 队列。保存到 `agents.defaults.max_parallel_turns`，修改后需重启 Gateway。
- 记忆「设置 → 语义检索」新增「创建索引」按钮，调用 `POST /api/memory/embeddings/backfill` 手动为全部待回填记忆生成向量（每批 16 条），返回 `model`/`processed`/`remaining`；后台 worker 的 5 分钟渐进回填保持不变。
- 手动回填单飞：重复点击返回 409；迁移未完成时前端按钮禁用。

### 修复

- `memory.embedding_model` 支持 `model_list` 的 `model_name` 别名：解析出真实模型 ID 后用于 `/embeddings` 请求、查询向量与 `entry_embeddings.model` 键，修复别名被直接发送给 Provider 导致请求失败的问题；旧别名向量按 model 隔离并由回填重建。

### 工程

- `pkg/agent` 新增导出 `BackfillEmbeddingVectors` 与回填报告；`pkg/memstore` 新增待回填计数；后台配置校验新增 `max_parallel_turns` 0–8 范围检查。
- 手动回填在调用 Embedding API 前检查 `entry_embeddings` 表：表不存在时返回明确 400 错误且不执行。
- `config/config.example.json`、配置指南、记忆指南、站点配置参考与记忆页中英文文档同步；五种后台语言（en / zh / pt-BR / bn-IN / cs）文案同步更新。
- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。

### 边界

- 手动回填会把记忆正文发送到所配置的 Embedding Provider，属于显式 opt-in；向量只存本地主库。
- 最大并行会话数修改后需重启 Gateway 生效；单进程仍受 LLM Provider、渠道限流与 CPU 等资源约束。

### 验证

- `go build -tags 'stdjson' ./...`、`go test -tags 'stdjson' ./pkg/agent ./pkg/memstore ./web/backend/api -count=1 -timeout=600s`、前端 `pnpm run lint` + `pnpm run build`、`make lint-docs`、`cd site && npm run build` 均通过。
- 新增测试覆盖：`max_parallel_turns` 范围校验、别名解析为真实模型 ID、全量回填计数、`entry_embeddings` 缺表时不调用 Embedding API。

## v0.9.31

### 新增

- Voice Studio（阿里云伶鹊）语音合成渠道：后台「语音」页新增第三个 Provider；Base URL 只接受平台原点并确定性映射到唯一原生 Endpoint `/v1/tts/synthesize`，Bearer API Key 认证，带路径的 Base URL 拒绝。
- 默认模型 `cosyvoice-v3-flash`；请求固定 `format=mp3`、`sample_rate=24000`、`volume=50`、`rate=1.0`、`pitch=1.0`；返回音频 URL 后立即下载、校验真实 MP3 并写入 MediaStore。
- 支持 `preset` 与 `style` 模式；style 指令来源支持 `custom` 预设与 `auto` 生成（按 `voice_request` 请求文本模型生成一句话），custom 为空时保存与检测失败。
- 音色只使用平台音色 ID（UUID）：系统音色或控制台克隆音色均可；不内置固定 UUID 列表，避免账号下无效音色导致平台 500。后台「检测配置」支持 Voice Studio。

### 工程

- 新增 `pkg/audio/tts/voice_studio.go`；`voice-studio` 注册到 Provider preset、`NewProviderFromProfile`、Base URL 校验与 API 保存/检测。
- Qwen 与 Voice Studio 共用音频 URL 下载函数（`downloadTTSAudio`），统一 SSRF 基础校验、重定向限制、60 秒超时与 20 MB 上限。
- `config/config.example.json`、语音指南、TTS 包 README、频道/工具文档与站点中英文页面同步补充 Voice Studio。
- 五种后台语言（en / zh / pt-BR / bn-IN / cs）新增 Voice Studio 渠道与音色克隆说明；主库 Schema 仍为 v4，配置 Schema 仍为 v3。

### 边界

- PicoClaw 不上传参考音频、不调用平台克隆 API；克隆音色需先在 Voice Studio 控制台创建，再把音色 ID（UUID）填入「默认音色」。
- 固定采样率、音量、语速与音高不在后台暴露；不支持 Qwen3-TTS、Qwen 内联音色设计、每条回复自动语音与长音频自动拆分。
- 仍不新增语音专用密钥字段，API Key 继续写入 `.security.yml`。

### 验证

- `go build -tags 'stdjson' ./...`、`go test -tags 'stdjson' ./pkg/audio/tts ./web/backend/api ./pkg/config -count=1 -timeout=180s`、前端 `pnpm run lint` + `pnpm run build`、`make lint-docs`、`cd site && npm run build` 均通过。
- 新增 httptest 覆盖：origin → `/v1/tts/synthesize` 映射、Bearer 认证、固定请求参数、克隆音色 ID、音频 URL 下载与 MP3 校验、自定义指令校验、API 保存与带路径 Base URL 拒绝。

## v0.9.30

### 新增

- 助手情绪状态机（`companion_mood_enabled`，默认关闭）：由好消息、语气变冷、失联回归、感谢、主动联系回应与阶段确认驱动；`ai_mood` 单 key JSON，读取时按半衰期衰减，不保存消息正文；仅私聊固定块注入状态与语气，明确禁止提及状态或索取回应。
- 关系阶段（`relationship_stage_enabled`，默认关闭）：初识/熟悉/亲密/保护模式；系统只写候选，owner 确认后生效；门控只收紧主动联系上限、静默阈值与 topic 冷却；保护态降低主动联系并禁用独占话术。
- 关系里程碑（`narrative_enabled`，默认关闭）：复用 `episodic` + `facet=关系里程碑` + `attributes.milestone_kind`；模型/规则候选强制 pending，owner 复核后 active；固定块最多注入 3 条。
- 后台：设置页 4 个控件；关系页阶段/候选/证据/情绪卡片与确认、拒绝、退出保护模式、重新评估、清除状态；新增 `POST /api/memory/relationship/stage` 与 `DELETE /api/memory/relationship`；五语言文案。
- 知乎知识库工具 `zhihu_knowledge`（默认开启，需密钥）：知识库列表、内容分页、RAG 检索、单文件上传；仅私聊可用。
- 知乎小工具 `zhihu_tools`（默认开启，需密钥）：PDF 解析、知乎回答/文章生成 PPTX、任务状态恢复；PDF/PPT 异步任务共享知乎每日额度。
- 知乎站内搜索 `zhihu_site_search`（默认开启，需密钥）：搜索知乎问题、回答与文章，支持 `count` 与 `SortBy`；返回公共内容，可用于私聊、群聊与公开渠道。
- 知乎热榜 `zhihu_hotlist`（默认开启，需密钥）：获取当前热榜标题、摘要与链接；返回公共内容，可用于私聊、群聊与公开渠道。
- 知乎直答 `zhihu_zhida`（默认开启，需密钥）：调用 `zhida-fast-1p5`/`zhida-thinking-1p5`/`zhida-agent` 非流式回答；可用于私聊、群聊与公开渠道，消耗 owner 账号额度。
- 工具页每个工具卡片改为**私聊/群聊两个独立开关**；`enabled` 由两者推导。默认除硬件工具（`i2c`/`spi`/`serial`）外全部启用。
- `exec`、`run_program`、`find_skills`、`install_skill`、MCP 及其 discovery 工具、`zhihu_knowledge`、`zhihu_tools` 强制仅私聊，群聊开关锁定不可开。

### 工程

- `ToolConfig` 新增 `chat_scope`（`private`/`group`）；工具注册表在统一执行入口按 scope 拒绝，群聊/公开会话不会绕过单工具开关。
- 知乎搜索、直答、热榜、知识库与小工具全部复用 `tools.web.zhihu_search.access_secret`，无新增密钥字段；`tools.zhihu_api.base_url` 是 API origin（默认 `https://developer.zhihu.com`），不是全网搜索的完整 endpoint；即使填完整 URL 也只取 origin 再追加各 API 路径。
- 知识库上传只接受工作区相对路径（拒绝绝对路径、`..` 与符号链接逃逸），单文件 ≤100 MB；PDF/PPT 任务创建使用 `Idempotency-Key`，超时不自动重试，`task_status` 可恢复。
- 主库 Schema 仍为 v4，不新增表或列；全部能力默认关闭，关闭时无派生写入、无额外固定块注入、主动联系行为与 0.9.21 一致。
- LLM 抽取新增可选 `user_valence`/`user_arousal`/`milestone_kind`/`milestone_at`；可选数值使用容错解析，单字段异常不导致整包降级。
- `mood_check` 等级编码在 topic（`mood_check:low|high`），旧 `mood_check` 按 low 兼容；`memory_recall_feedback` 查询接线并改为幂等写入。

### 边界

- `relationship_state` 的 v4 主键仍是全局 `key`，关系状态/情绪/阶段只支持单 `legacy_unassigned` 域；真正多域需重建主键，单独立项。
- 不自动触发语音、不新增 TTS 语速参数、不动态改全局温度；情绪只在用户明确要求语音时影响 `style` 描述。
- 自伤/危机表达不进入关系状态机；危机干预独立立项。
- 阶段阈值为初始值，需灰度期校准；第一版不在设置页暴露阈值。
- 知乎知识库不提供创建/删除；上传必须由用户明确指定单个工作区文件；小工具不自动重试创建任务，PDF/PPT 共享每日额度（普通 10 次/天、低额度 2 次/天，成功才计费）。
- 知乎站内搜索、热榜与直答可用于群聊/公开渠道，但会消耗同一账号的开放平台额度；直答固定非流式，只返回正文，不返回推理内容。知识库与小工具仍仅私聊。

### 验证

- `go build -tags 'stdjson' ./...`、`go test -tags 'stdjson' ./pkg/memstore ./pkg/config ./web/backend/api ./pkg/agent ./pkg/tools ./pkg/tools/integration`、前端 `pnpm run lint` + `pnpm run build`、`make lint-docs`、`cd site && npm run build` 均通过。
- 知乎工具新增 httptest 覆盖：认证头、知识库列表/检索/上传、PDF 任务轮询与文本提取、PPTX 下载与媒体登记、pending 任务恢复、错误码、私聊门禁与路径逃逸拒绝。

## v0.9.21

### 界面

- 后台配置页「Agent」区块新增「温度」设置（`agents.defaults.temperature`，范围 0–2，留空使用 Provider 默认值），五语言文案；此前只能手改 `config.json` 或 `PICOCLAW_AGENTS_DEFAULTS_TEMPERATURE`。

### 修复

- `memory` 工具的 `search` 支持 `limit` 参数（1–50，默认 20，越界钳制）；此前模型传入 `limit` 会被参数校验拒绝（`unexpected property "limit"`）。

### 工程

- QQ 传输层部署验证（2026-12-07，只读）：0.9.20 上线后 10 小时窗口内 `4004`/`9005`/`9000` 与 botgo 错误日志均为 0（部署前 12-06 全天 4004×19、9005×42），QQ API 连接保持 ESTABLISHED。
- `gofmt` 全仓格式化（22 文件，无逻辑变更）：修复 0.9.15/0.9.16/0.9.20 改动引入的 struct tag 对齐与空白问题，并顺带格式化两个既有 providers 测试文件；`gofmt -l` 归零。

## v0.9.20

### QQ 渠道连接稳定性

- 传输层由 botgo v0.2.1 替换为 GoQQBot v0.3.0（MIT）：内置 access-token 获取/刷新与 WebSocket 重连，修复平台约 30 分钟会话超时后重连鉴权失败（4004）导致的频繁掉线。
- 保留现有业务层：消息构造、回复序号、去重、语音（≤60 秒 MP3）、平台 ASR、按钮/键盘、撤回、webhook 模式与 cron 主动发送不变。
- 事件入口统一为原始 JSON 分发（`OnAnyMessage` + 显式互动/生命周期订阅）；媒体上传改用相对 path，由 GoQQBot 拼接 BaseURL；webhook 模式与 gateway 模式共用同一 API 客户端。
- 说明：botgo 仅保留 `dto`/`options` 纯数据类型（无 token、网络或重连代码），后续可替换为本地类型。

### 升级

- 主库 Schema 仍为 v4、配置 Schema 仍为 v3；旧 `config.json` 直接加载，无新增配置字段。
- 旧 v4 库仍按 0.9.16 的说明执行一次显式迁移（`personas.domain_id` required 列与可选 `entry_embeddings`）。
- 部署后建议观察 gateway 日志：不应再出现连续的 `9005 invalid session` / `4004 Authentication fail`。

## v0.9.16

### 记忆工具语义检索

- `memory` 工具的 `search` 装配查询向量：复用 `queryEmbeddingVector` 与共享 LRU 缓存（128 条、TTL 10 分钟），提示词检索与工具检索对同一 query 只嵌入一次。
- 无模型、provider 不支持、超时（5 秒）与维度错误自动退回四通道词面/时间检索；域/渠道/受众权限仍由 `MemoryService` 覆盖。

### persona 按域隔离

- `personas` 新增 `domain_id`（v4 required 修复列）与 `ix_personas_domain`：旧 v4 库缺列时故障关闭，显式 `picoclaw memory migrate` 建列（自动备份、幂等），旧行回填 `legacy_unassigned`。
- 固定块优先取当前域 active persona，域无 active 时回退 legacy 全局默认；激活只取消同 `scope+domain` 的 persona，不影响其他域。
- `PUT /api/memory/persona` 接受 `domain_id`；后台 persona 编辑新增「记忆域」下拉，五语言文案。

### 文档与升级

- guides/site 补充：工具检索语义、persona 按域、语义检索规模说明（默认关闭；开启后万级无感、十万级需评估内存）。
- 升级：主库 Schema 仍 v4、配置 Schema 仍 v3；旧库需一次显式 `picoclaw memory migrate` 添加 `personas.domain_id`（可选表 `entry_embeddings` 同一次迁移创建）。

## v0.9.15

### 记忆多域路由（可选，默认关闭）

- 新增 `memory.domain_routes`：按渠道（可指定单个 `channel+chat_id`）把会话映射到记忆域；精确匹配优先于渠道级，未匹配留在隔离的 `legacy_unassigned`，模型不能选择域。
- 路由贯通自动抽取、`memory` 工具写入、固定块与查询相关检索、关系状态读取与主动联系；修复抽取写入未继承来源域的问题。
- 新增 owner 操作 `POST /api/memory/domains`（创建/更新域），Dashboard /memory 设置页新增「记忆域」区块（创建域 + 路由增删），五语言文案。
- 边界：persona 仍按聊天绑定（`personas` 无域列）；域不存在时记忆保持该域隔离，不回退全库视图。
- 兼容：配置 Schema 仍为 v3、主库 Schema 仍为 v4；缺少 `domain_routes` 时行为与 0.9.6 一致。

### 记忆语义检索（可选，默认关闭）

- 新增第六检索通道：`memory.semantic_retrieval_enabled`（默认关闭）+ `memory.embedding_model`（`model_list` 中支持 `/embeddings` 的 OpenAI 兼容模型）。查询向量走 LRU 缓存（128 条、TTL 10 分钟），失败自动退回四通道词面/时间检索。
- 新增可选表 `entry_embeddings`（`entry_id+model` 复合主键、向量 BLOB、内容哈希）：新库自动创建；旧 v4 库需显式 `picoclaw memory migrate` 建表（幂等、先备份），缺失时 Open 正常、语义通道自动禁用。
- 迁移状态新增 `optional_migrations`：仪表盘迁移页会提示待创建的可选对象（当前为 `entry_embeddings`），可选迁移不阻塞启动、不计入 `needs_schema_migration`；/memory 设置页「语义检索」区块在缺表时直接提供「执行迁移」按钮。
- 向量由后台 worker 每 5 分钟批量回填（每批 16 条）；只有与条目当前 `content_hash` 匹配的向量参与检索，换模型后旧向量按 `model` 列隔离保留。
- 权限过滤在 SQL 中与向量查询联动（status/realm/audience/domain/layer 先过滤后打分）；`Forget` 通过删除触发器与条目同事务清除向量。
- `pkg/providers/openai_compat` 新增 `/embeddings` 实现与 `HTTPProvider` 委托；`providers.EmbeddingProvider` 为可选接口。
- 后台 /memory 设置页新增「语义检索」配置区（开关 + Embedding 模型下拉），五语言文案。
- 兼容：配置 Schema 仍为 v3、主库 Schema 仍为 v4；`entry_embeddings` 为可选增量，旧 `config.json` 可直接加载。

### 记忆抽取（LLM 抽取，默认关闭）

- 新增模型抽取：`memory.llm_extraction_enabled`（默认关闭）+ `memory.extract_model`（`model_list` 模型名，留空回退轻量模型/主模型）；调用或解析失败自动降级规则抽取，治理回执区分 `extraction_completed_llm` / `llm_fallback_rules`。
- 治理一致：LLM 候选与规则抽取共用同一写入路径（去重、证据原文、来源事件、audience=private）；`layer` 白名单 `profile`/`episodic`，数值裁剪 `[0,1]`；`review_required` 时全部候选进待审核；`sources` 记录 `extraction_model` 与 `prompt_version=extraction_prompt_v1`。
- 规则闸保留：纯情绪短句仍只更新关系状态，疑似台词/设定稿不会调用模型。
- 抽取响应同时返回 `mood_concern`（none/low/high），为后续语气主动联系预留，当前仅记录调试日志。
- 后台 /memory 设置页新增「记忆抽取」配置区（开关 + 抽取模型下拉），五语言文案。
- 兼容：配置 Schema 仍为 v3、主库 Schema 仍为 v4；新字段全部可选，旧 `config.json` 可直接加载。

### 记忆主动联系（默认关闭）

- 主动联系扩展为四类触发器（每轮最多注入一条）：**承诺到期**（`memory_commitments` confirmed 且 `due_at` 已过）、**计划候选**（`memory_recalls.scheduled_at` 到期）、**语气问候**（LLM 抽取 `mood_concern=low/high` 时创建候选）、**静默问候**（默认 72 小时阈值）。
- 四类触发器共享每日上限 `proactive_daily_limit`（默认 3，本地自然日）与同 topic 冷却 `proactive_topic_cooldown_days`（默认 3 天）；承诺按承诺 ID 去重、语气按来源事件去重、静默按渠道+自然日去重。
- 渠道防护：最近会话为群聊/公开渠道（`group`/`channel`/`room`/`public` 等）时全部跳过，私密主动内容不会投递到共享会话；`state.json` 新增 `last_chat_type` 供判定。
- 状态机 fail-closed：candidate → prepared → sent / cancelled / delivery_unknown / failed，超时或异步投递不算成功；承诺到期只生成提醒候选，不判违约。
- 后台 /memory 设置页新增「主动联系」配置区（开关、静默阈值、每日上限、话题冷却），五语言文案。
- 兼容：配置 Schema 仍为 v3、主库 Schema 仍为 v4；新字段全部可选，旧 `config.json` 可直接加载。

## v0.9.6

### 搜索

- 新增知乎全网搜索 Provider `tools.web.zhihu_search`：`GET https://developer.zhihu.com/api/v1/content/global_search`，使用 Access Secret + `X-Request-Timestamp`；`range` 映射 `publish_time` 过滤；只参与 `web_search`，不参与 `send_image`，默认关闭。
- 后台「网页搜索」新增 Zhihu Search 卡片与五语言文案；`auto` 顺序为 DeepSeek → Tavily → SerpAPI → 知乎。

### 执行安全与 workspace

- workspace 内恢复完整文件管理：移除 `rm -r/-f`、链式 `rm -rf` 与 `chmod NNN` 的默认 deny 规则；root wipe、磁盘操作、提权、进程控制、包管理、容器、外发与命令替换仍被拦截。
- 加强 workspace 边界：展开 `~`/`$HOME`/`$PWD`，拒绝裸 `/` 与裸 `..`，校验 `cd`/`pushd`/`popd` 与 `-C` 目录参数，符号链接解析后再判断。
- 保护 `workspace/memory` 与自定义 `memory.db_path` 目录：允许 `sqlite3` 修改，拒绝 rm/mv/truncate/覆盖写/`find -delete`/`rsync`/内嵌 `sh -c`/Python `rmtree` 等直接删除；父目录与 workspace 根同样受保护。

### Web 对话

- 修复停止生成按钮在思考、工具调用和工具反馈阶段消失：typing 只在普通/最终出站消息上结束，前端不再因中途普通消息清除 `isTyping`。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 旧 `config.json` 继续加载；新增知乎 Provider 字段为可选且默认关闭。
- 0.9.5 的 private-only 脚本、严格隔离、`allow_network=true`、直接 SQLite 维护与 `run_program` 保持不变。

## v0.9.5

### 执行安全

- 私聊（Pico Web、Telegram DM、QQ C2C 等）默认允许脚本；`group`/`public` 永久拒绝，`tools.exec.allowed_chat_kinds` 不接受这两个值。
- cron command 继承 `payload.chat_type`；群聊/公开及缺少 `chat_type` 的旧任务失败关闭。
- `tools.exec.allow_network` 默认 `true`，不会屏蔽搜索、图片、语音等联网能力；设为 `false` 才启用 `--unshare-net`。
- 新增 `tools.exec.isolation=preferred|required|off`；Linux 严格 profile 使用 bwrap，`PICOCLAW_HOME` 只读、workspace 可写、`sessions/` 只读，并增加 `--unshare-pid`、`--cap-drop ALL`、`--new-session`。
- 路径允许项默认按目录根匹配，`re:` 才启用正则；修复 symlink 新文件与 `file://` 路径检查。
- 审批 hook 重载失败 fail-closed；审批后的 cwd 绑定实际执行目录。

### 脚本与 SQLite 维护

- 新增 `run_program` 结构化 argv 工具，程序/首个子命令 allowlist；默认关闭。
- 默认 `memory/memory.db` 位于 workspace，可由 private exec 直接维护；workspace 外路径需显式 `tools.exec.maintenance_paths`。
- 沿用现有 `.backup` / `VACUUM INTO` 备份与 `memory audit` / `recovery-status` 流程，不新增强制停写模式。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 旧 `config.json` 继续加载；新增字段均为可选。
- 群聊脚本立即失效属于预期的安全默认变化；`allow_network` 默认 `true`，不影响联网工具。

## v0.9.0

### 运行时与依赖

- 最低工具链升级到 Go 1.27.4，`go.mod`、容器构建与 GoReleaser 保持一致。
- 直接依赖更新到当前可用版本；保留 `stdjson` 与 `goolm` 构建标签，SQLite 仍为纯 Go 驱动。
- 核心、Launcher、前端与文档站均用 Go 1.27.4 重新验证。

### 认证与渠道精简

- 移除 OAuth/Token 登录、凭据管理页、设备码流程与本地凭据存储；模型、语音、搜索只使用 API Key。
- 移除 Copilot、Antigravity、Codex OAuth、Claude OAuth 与 Matrix/mautrix 运行时。
- 旧 `matrix` 配置字段仅为严格字段校验兼容保留；旧 `config.json` 可加载，但不会启动 Matrix 通道。

### QQ 群路由与定时任务

- QQ 发送、媒体、输入状态、撤回和结构化发送统一使用裸 `group_openid`，发送前剥离会话作用域的 `group:` / `direct:` 前缀。
- 入站日志新增 `group_openid`；只有旧 `group_id` 时记录告警。
- 定时任务保存裸 Chat ID 与 `payload.chat_type`，执行智能体回合时保留群聊/私聊/频道语义。
- 远程渠道的 `message` 工具只能发送到当前会话，禁止模型跨群或跨渠道改投。
- QQ 新增 `settings.allowed_groups` 群白名单；入站消息、互动回调和群内 cron 创建都会校验。
- 后台新增 `/cron` 定时任务管理页与 `/api/cron/jobs` API：列表、创建、编辑、启停、删除、查看上次/下次运行。
- `/cron` 读写与 gateway、CLI 相同的 `<workspace>/cron/jobs.json`，运行中的 gateway 自动重载。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- `allowed_groups` 为可选字段；空列表保持允许所有群。旧配置文件继续加载。
- OAuth 凭据不会迁移为 API Key；Matrix 用户需要迁移到其他受支持渠道。
- 旧定时任务继续读取；缺少 `chat_type` 时按原行为执行。已被转成小写的旧 OpenID 无法恢复大小写，需要重新创建任务。

## v0.8.21

### 语音投递

- Telegram 将 `send_tts` 的 MP3 通过 `SendVoice` 发送为原生语音气泡，不新增音频转码。
- Agent 出站媒体按 MediaStore `Source=tool:send_tts` 标记为 `voice`；普通音乐和转发音频仍走 `SendAudio`。
- 企业微信保持平台限制：语音消息只接受 AMR（≤2 MB、≤60 秒），MP3 作为文件附件发送。

### Telegram 富消息

- 新增 `use_rich_messages` 渠道配置和后台「富文本消息」开关，默认关闭。
- 最终回复使用 Bot API `sendRichMessage`，流式使用 `sendRichMessageDraft`；失败自动回退普通消息。
- 已核对 Telegram Bot API 10.5；当前 telego 支持到 10.1，本次接入 Rich Messages，10.2–10.5 的 Ephemeral Messages、Widgets、TON 和 `setMySettings` 未启用。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 新增配置字段可选，旧 `config.json` 继续加载；修改后重启 gateway 或 launcher。

## v0.8.20

### Agent 工具

- 新增 `send_image`：识别“发个图片”“来张猫图”“发个表情包”等明确请求，搜索并下载图片作为回复；支持 `image` / `sticker`，不追加重复文字。
- 图片下载最多 5 张并发，单张 10 秒、整体 60 秒；首个成功候选获胜，其余文件立即删除；缓存写入 `<workspace>/media/send-image-*`，复用媒体清理任务。
- 新增 `search_files`：`glob` 路径匹配与 `grep` 内容搜索，遵守 workspace 限制，跳过二进制、符号链接和常见依赖/构建目录。
- 新增 `download_file`：安全下载公开 http(s) URL 到 workspace，支持目标路径、文件名和覆盖开关。
- 新增 `question`：全渠道编号文本多选，等待同 session/channel/chat 的下一条回复并映射选项；15 分钟过期，不阻塞 worker。
- 新增 `todo`：会话级任务清单，支持四种状态，最多一个 `in_progress`；不持久化、不进入长期记忆。

### 搜索 Provider

- 运行时移除 Sogou：`web_search` 与 `send_image` 都不再注册搜狗；`tools.web.sogou` 仅为旧配置严格字段校验保留，加载后忽略并告警。
- 新增 SerpAPI：`web_search` 使用 Google 引擎，`send_image` 使用 Google Images；共用 `tools.web.serpapi` 的同一个 API Key、Base URL 和结果上限。
- Tavily 同样由网页搜索与图片搜索共用，不再配置图片专用 Key。
- 自动选择：`web_search` 为 DeepSeek Search → Tavily → SerpAPI；`send_image` 在 Tavily / SerpAPI 间随机选择并失败回退。
- 不接入 Bing Image Search。

### 工具库

- `search_files`、`download_file`、`question`、`todo`、`send_image` 全部加入后台工具库卡片，可独立启停。
- 无搜索 Provider 时 `web_search` 不注册，卡片显示 `requires_search_provider`。
- AGENTS.md 增加强制规则：新增或删除模型工具必须同步工具目录、配置开关、状态 API 与配置签名。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 新增配置字段均可选；旧 `config.json` 与旧 `.security.yml` 继续加载。
- `tools.web.sogou` 废弃并忽略；历史配置不会因严格字段校验启动失败。
- 修改配置后需重启 gateway 或 launcher。

## v0.8.11

### Web 控制台稳定性

- **日志页限长**：前端只保留最近 2000 行，Gateway run 切换时同样限长，避免长时间停留后数组与 DOM 无限增长。
- **日志渲染优化**：日志行增加 memo，未变化行不重复做 ANSI 解析；页面隐藏时轮询从 1 秒降到 2 秒。
- **思考块纯文本**：流式思考内容不再每帧执行 Markdown、rehypeRaw、sanitize 和语法高亮；正文 Markdown 使用 `useDeferredValue` 降低长回复对主线程的阻塞。
- **排查结论**：0.8.10 服务端无 panic/OOM；日志中的 WebSocket proxy 错误对应 Gateway 停止/重启时段，QQ botgo session timeout 为上游自动重连噪声。

### 微信语音修正

- 实测 iLink `voice_item` 只接受 SILK；MP3 `VoiceItem` 接口成功但微信客户端不显示。短语音与 83 秒长语音均复现。
- 微信出站 TTS MP3 改为文件附件发送，确保用户可收到并播放；不再把 MP3 伪装成原生语音条。
- SILK 语音条需要编码器与 60 秒分段，当前未实现；0.8.10 的“微信原生语音发送”表述按此修正。

### 音频缓存

- TTS 音频改存 `<workspace>/media`，不再写系统临时目录。
- 语音页新增手动清理按钮与 `POST /api/voice/cache/clean`；只删除超过 1 分钟的 `tts-*.mp3`，不碰其他媒体、目录或符号链接。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 功能面与 0.8.10 一致；回滚到 0.8.10 不需要删除配置字段。
- 日志页仍非虚拟滚动，极长日志行仍可能有渲染压力；服务端 `no active connections` 后的流式重试未在本次修改。

## v0.8.10

### 语音交互

- **语音回复判定**：识别“用语音回复”“说给我听”“讲个笑话”“唱个歌”等明确请求，引导模型调用 `send_tts`；语音回复只发媒体，不再追加同内容文字，Pico 中间文本与工具提示同步抑制。否定表达优先，不等于每条回复自动语音。
- **MiMo 来源切换**：新增 `voice_design_mode`。`custom` 固定使用后台音色设计描述，`auto` 由文本模型根据 `voice_request` 生成一句话描述；自定义预设为空时阻止保存/检测。
- **Qwen 风格来源**：新增 `instruction_mode`。`custom` 固定使用默认风格指令，`auto` 生成一句话风格指令；Qwen 仍不支持 MiMo 内联音色设计。
- **快速生成**：自动描述使用 5 秒超时、96 输出 token、低温度并在支持时关闭思考；工具外层 6 秒超时，失败回退原始请求。
- **官方音色**：MiMo 与 Qwen 默认音色改为官方预置列表，后台使用可搜索组合框并保留自定义值。

### 对话与渠道

- **停止生成**：后台对话页新增停止按钮，发送 `message.stop`，Pico 转换为静默 `/stop` 中止当前回合，不产生 `/stop` 用户消息或停止确认文字。
- **QQ 入站语音**：群聊与 C2C 只使用平台 `asr_refer_text`；缺失或为空时回复“没听清，再说一遍”，不下载 SILK/WAV，也不运行本地 ASR。
- **微信出站语音**：使用 iLink 原生 `VoiceItem` 发送 MP3，`encode_type=7`，不再作为普通文件发送。

### 后台与本地化

- 工具页新增 `send_tts` 状态；语音页新增配置检测和重启 Gateway 按钮。
- Voice 与 Memory 页面补齐 5 种 UI 语言：English、简体中文、Português (Brasil)、বাংলা、Čeština；默认模式选项、导航与全部交互文案完成本地化。
- AGENTS.md 增加本地化硬性要求：所有用户可见文案必须走 i18n，新增键必须覆盖 5 个 locale，占位符保持一致。

### 兼容与升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 新字段均可选；旧配置缺少 `voice_design_mode` / `instruction_mode` 时按 `custom` 兼容。
- 回滚到 0.8.0 前需移除新增字段，否则旧二进制会因严格未知字段校验拒绝加载。

## v0.8.0

### 语音合成

- **全局语音页**：新增 `/voice` 后台页面与 `/api/voice/config`，可选 MiMo 或 Qwen-Audio-TTS，Base URL、模型、音色可编辑，API Key 只写并保存到 `.security.yml`。
- **MiMo 三种模式**：支持预置音色、风格指令、音色设计；设计模式使用独立模型并可选文本自动优化。
- **Qwen-Audio-TTS**：独立原生非流式 `SpeechSynthesizer` 协议，公共 `/compatible-mode/v1` Base 固定映射，不使用 chat completions、Workspace 专属主机或备用 Endpoint；返回音频 URL 后立即下载并校验 MP3。
- **渠道语音授权**：所有渠道新增公共 `voice_enabled`，默认关闭；后台渠道页显示共享开关，不支持音频的渠道置灰，运行时再次检查渠道能力。
- **QQ MP3**：新增纯 Go MP3 CBR/VBR 时长解析；不超过 60 秒发送语音条，超长或无法解析时降级文件；群聊与 C2C 均支持。
- **缓存清理**：TTS 文件显式进入 MediaStore 清理策略，并补充过期未注册 `tts-*.mp3` 孤儿清理。

### 工具与搜索

- 新增 DeepSeek 搜索渠道。
- 网页搜索只保留 Tavily、搜狗与 DeepSeek；废弃配置字段继续保留以兼容旧 `config.json`，但不再作为现行搜索渠道。

### 修复与兼容

- 保留旧 `voice.tts_model_name + model_list` TTS 路径；未保存 `voice.tts.active_provider` 时不自动迁移。
- `.security.yml` 只保存语音 Provider API Key，加载时仅合并密钥，不覆盖非敏感语音配置。
- 新增配置字段全部可选；旧配置和旧 QQ 设置继续加载，语音全局与渠道默认关闭。

### 升级与边界

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 0.8.0 不包含音色克隆、Qwen3-TTS、Qwen 内联音色设计、每条回复自动转语音和长音频自动拆分。
- 真实 QQ 群/C2C 语音条仍需使用已授权机器人做人工验收；自动化测试覆盖请求、时长解析、上传类型和缓存清理。

## v0.7.30

### QQ 渠道

- **群全量消息**：新增 `GROUP_MESSAGE_CREATE` 支持，`receive_all_group_messages` 默认关闭；开启后遵循 `group_trigger`，与 @ 消息共用去重。
- **群 OpenID 路由**：群消息与 @ 消息改用官方 `group_openid` / `member_openid`，修复群聊回复目标。
- **消息操作与互动**：新增群/C2C 撤回、键盘按钮、引用消息、Markdown 模板、Ark/Embed；处理 `INTERACTION_CREATE`，按钮与快捷菜单回应 `PUT /interactions/{id}`，消息反馈只写审计。
- **生命周期事件**：可选通知机器人入群/退群、群成员增删、入群申请、好友增删、C2C/群消息接收开关；通知不进入长期记忆抽取。
- **Webhook 模式**：新增 `transport=webhook`、`webhook_path`，实现 `op=13` 回调验证、`X-Bot-Appid` 与 Ed25519 签名校验；WebSocket 仍为默认。
- **Launcher 设置页**：QQ 渠道页新增全量消息、事件通知、传输方式、Webhook 路径、Markdown 与消息长度选项。

### 文档

- 新增 Docusaurus 中英双语文档站 <https://wenyinos.github.io/picoclaw/>，移除葡萄牙语。
- 首页重写，突出 0.7 记忆治理与 0.7.30 QQ 能力。
- 全站逐页核对配置 Schema v3、`channel_list`、Provider/渠道数量、记忆 Schema v4、CLI、迁移与 Dashboard 认证。
- Launcher 托盘、顶栏文档按钮、渠道配置页“配置文档”链接指向新站。

### 升级与边界

- 主库仍为 Schema v4，配置 Schema 仍为 v3；无需迁移，新增 QQ 字段全部可选。
- QQ 频道/Guild、群管理写接口、群/C2C 表情回应与历史消息未接入。
- Webhook 签名头、互动回应体与主动通知额度需真实 QQ 环境验证。

## v0.7.26

### 一次性升级向导

- **数据库修复页新增向导**：一次性处理 0.7.20→0.7.25 常见的 `default_domain_missing`、`entries_without_domain` 和历史 `cancelled_cleanup_jobs`。
- **预览/确认**：先展示 Schema、默认域、orphan entries、历史清理任务和剩余阻塞，再要求 owner `confirm=true`。
- **强制备份**：执行前备份主库与独立账本；失败不继续修改。
- **安全修复**：需要时执行 v3→v4，只补已知 `legacy_unassigned` 默认域，不猜 owner。
- **历史结案**：无法验证的 `cancelled/blocked/failed` cleanup 任务改为 `legacy_closed`，记录 `legacy_cleanup_unverified` 审计，不再阻塞记忆；报告保留残余风险和备份路径，不宣称副本已验证删除。
- **门禁复核**：完成后重新计算恢复状态；pending/running cleanup、pending/blocked ledger intent 和不支持的 Schema 仍拒绝一次性结案。

### 前端与接口

- `/memory` →「数据库修复」新增一次性向导卡片，展示步骤、阻塞原因、备份、legacy 结案数和残余风险。
- **强制重启提示**：向导结果增加 `restart_required=true`，页面明确提示完成后重启 gateway/launcher；数据库 ready 不再被表述为运行进程已恢复。
- **共享 Store 生命周期修复**：`runRecoveryPreflight` 不再关闭 `OpenForWorkspace` 返回的进程级缓存 Store，修复预检后 `sql: database is closed` 及重启仍无效的问题。
- 新增 `GET /api/memory/upgrade/preview` 与 `POST /api/memory/upgrade/apply`；OpenAPI 同步。
- 任务状态新增 `legacy_closed`，恢复状态显示历史结案数但不把它当作 blocker。
- **修复设置页保存失败**：`available_channels` 是 GET 时计算出的只读字段，前端不再回传，后端在合并设置时忽略它，不再报 `json: unknown field "available_channels"`；补充 GET→PUT 整包往返测试。
- **设置生效提示**：保存后提示 gateway 需 `/reload` 或重启才应用（`gateway.hot_reload` 默认关闭）。

### 测试

- 修复 `pkg/tools` 的 URL 守卫测试：改为只调用 `guardCommand`，不再真实执行 `agent-browser open`、`curl`、`wget`、`git clone` 等外部命令。
- 新增一次性升级预览、应用、默认域恢复、历史 cleanup 结案和未决 intent 拒绝结案的测试。
- 新增恢复预检保持共享 Store 打开的回归测试，覆盖“CLI ready 但网关 database is closed”的场景。

## v0.7.25

### 安全与治理

- **Replay 不再执行 blocked**：manifest v2 保存逐目标 domain/expected revision；旧 manifest 必须通过 keyed content digest 证明。API/CLI 默认预览，多目标冲突整批零修改。
- **群聊 realm 隔离**：显式 fictional/work 不能覆盖群聊 `IncludeFic=false`；Service 与 Store SQL 双层交集，低层调用同样受限。
- **导入收口**：HTTP 导入返回 410，不再接受任意本机路径；CLI 导入经 `MemoryService`，默认 private、pending、legacy。
- **审计补齐**：review、persona、状态、Replay、日志重排和来源撤回写入 actor/request/reason；persona 秘密内容拒绝写入。
- **来源撤回**：新增 owner API；无剩余可用来源的条目变为 unsupported/stale，摘要失效，不自动删事实。

### 恢复与清理

- **启动恢复门禁**：pending/blocked intent、pending/running/blocked/cancelled cleanup、缺默认域或孤儿 domain 会让长期记忆 fail closed；普通聊天可无记忆运行。
- **分后端回执**：`forget-ledger.db` 新增 `forget_receipts`（不改主库 Schema v4），记录每个 backend/locator 状态；缺回执、partial、unknown 不会报 done。
- **cancelled/blocked 恢复**：新增 `requeue-job --yes` 与 API successor；旧 job 保留为 superseded，不回写历史。
- **清理退出码**：blocked/cancelled/pending backlog 和恢复未就绪时返回非零。
- **默认域修复**：显式 repair 先备份，再只补 `legacy_unassigned`。

### 来源、并发与运行时

- **origin event 生产接线**：自动抽取和 memory 工具由宿主生成稳定来源；同事实多消息保留多个 sources。
- **持久抽取引用**：自动抽取改为 memory_jobs 引用，仅保存 keyed digest/session/origin，不保存聊天正文；worker 从持久会话重新校验。
- **Seahorse race 修复**：assembler/compaction 构造期初始化，恢复可重复 race 门禁。
- **Channel 停止死锁**：`StopAll` 先取消并等待 outbound dispatcher，再持锁关闭 worker，避免并发发送时挂起。
- **egress 补测**：legacy 摘要每次 retry 检查；Seahorse 摘要缺可信 session fail closed；子代理/排除渠道不自动抽取。

### 检索、预算与接口

- LIKE 转义 `%`/`_`；`FixedUsage` overflow/core overflow 实际赋值；context usage 使用实际记忆 token。
- 新增恢复、来源撤回、任务重排 API 与 OpenAPI 3.1 契约；HTTP 导入禁用。
- dashboard 显示恢复门禁、清理积压和任务后继操作。

### 升级与边界

- 主库仍为 v4；账本内部表自动创建，旧账本只读兼容。覆盖二进制后先运行 `memory recovery-status` 和 `memory cleanup`。
- 完整 MemoryUseManifest、临时无记忆会话、外部 LLM/向量/主动投递、多域 relationship、历史 HMAC 轮换和来源实时撤回仍未交付。
- 历史无账本 forget、无 root 来源、cancelled job 不自动修复，需 owner 审计和显式后继动作。

## v0.7.20

### 安全与权限

- **禁止遗忘复活**：`Correct` 重新执行墓碑检查，公开 API 不再接受 `BypassForgetTombstone`；`Update` 不能改正文、生命周期状态或直接提升 pinned。
- **模型治理**：模型只保留 `add/search/inspect/非核心 correct/legacy capsule/forget preview`；确认、归档/恢复、关系状态、force/pinned/boundary 全部 owner-only，模型不能创建执行计划。
- **写入 DTO 与审计**：条目 API 使用白名单并拒绝未知字段；每个新操作记录宿主 actor、完整 request ID、reason code 和 policy revision。
- **秘密与关系状态**：扩展英文凭据与常见 token 格式；关系状态增加长度、秘密分类、审计日志。
- **审批计划**：owner-only 创建、内部字段剥离、digest/domain/revision 复核、claim 时保存批准人、blocked 显式 requeue、过期清 payload。

### 读取与外发

- **Seahorse 隔离**：grep/expand 强制可信 Agent+session+conversation；模型 `all_conversations` 被拒绝；未知 ChatKind fail-closed，异步 follow-up 不自动抽取。
- **完整 egress**：主调用、fallback、重试、流式、`/btw`、legacy/Seahorse 摘要和 subagent loop 全部检查 recipients；拒绝不 retry/fallback。
- **清理与学习解耦**：`memory.enabled=false` 不停止已接受 forget cleanup；摘要仍按接收方检查。
- **日志脱敏**：agent DEBUG 不再输出完整消息、reasoning 或工具参数正文。

### 遗忘与恢复

- 来源根证据版本化并绑定唯一 origin；长消息、重复消息和工具调用文本都按完整来源验证。
- JSONL 清理改为活跃 store 单 session 锁内原子改写；Seahorse 新增逐条消息/part 清理，并删除依赖摘要与父摘要。
- Replay 改为按 manifest entry ID + domain 重放；默认 dry-run；新增 `memory forget-audit` 只读审计。
- 遗忘清除摘要正文/claims/evidence/dependencies；cleanup 增加 `already_absent/outcome_unknown`，partial 返回非零。
- 新库初始化原子化；v4 修复先备份；缺业务/义务/审计表返回 `non_repairable`；账本身份并发创建和 request ID 幂等；`ledger-verify` 输出 seq/pending 水位。
- 后台 worker 对账 pending intent：主库已有操作时补 MarkApplied；有 actor/expected revision/manifest 时按域重放并入队 cleanup；修订冲突 blocked；无批准旧 intent 只报告。

### 检索、配置与界面

- TTL、audience、domain、layer 在 Search/FTS/LIKE/1-hop/fixed/capsule 的 LIMIT 前生效。
- 新增 FTS trigram 与 LIKE 同查询集测量，记录命中、禁止命中、延迟和索引占用；报告与可复现测试入库。
- 固定上下文与检索共享总目标预算；固定块耗尽时 retrieval=0；核心 boundary 溢出可观测。
- 设置更新按字段存在性合并；`memory:null` 和部分配置保持安全默认。
- 记忆页区分账本意图与 cleanup job，展示任务错误；迁移页不再把空 predicate 当成永久迁移。
- CLI 新增 forget-audit；replay 默认 dry-run；cleanup 覆盖双后端并在 partial/unknown 返回非零；forget --yes 需要 expected revision。

### 升级

- 无 Schema 变更（仍为 v4），无新增必需配置字段；覆盖二进制并重启。
- 模型敏感动作改由 owner 在 dashboard/CLI 执行。
- 脚本需为 `replay-forget` 加 `--yes`，为 `forget --yes` 传入预览中的 `--expected-revision`。
- 旧 cleanup 任务缺少根证据时可能保持 `unavailable/blocked`，不会猜测删除。

## v0.7.10

### 安全与治理

- **群聊/公开会话读取收紧贯穿提示词与模型工具**：固定画像、边界、关系状态、persona、检索块和 `memory` 工具统一按可信 chat kind 过滤；群聊在未排除渠道上也不再读取 `audience=private`。
- **模型记忆工具统一走 `MemoryService`**：`add` / `search` / `inspect` / `confirm` / `correct` / `archive` / `restore` / `forget` 预览 / `update_state` 都携带可信 domain、channel 与 chat kind；群聊写入个人记忆或关系状态会被拒绝。
- **秘密禁入下沉为存储层不变量**：`Store.Add` 直接拒绝密码、验证码、API Key、私钥等内容；工具、API、自动抽取、导入和 `Correct` 都不能绕过。
- **补齐单 Provider 非流式主调用的发送点门禁**：主调用、fallback、重试与流式调用都会检查 `memory.allowed_chat_recipients`，未获授权返回不可重试的 `memory egress denied`。
- **账本灾备与故障关闭**：迁移/修复备份同时保存 `VACUUM INTO` 主库与 `forget-ledger.db`，新增 `picoclaw memory ledger-verify --backup <path>`；已有 v4 库账本缺失或身份损坏时读取仍可用，但永久遗忘故障关闭，不再静默新建空身份。
- **FTS/LIKE 权限先于 LIMIT**：status/domain/realm/audience 过滤进入 SQL 后再限制候选数，不可见记录不会挤掉合法命中。

### 数据一致性

- `Correct` 改为单事务：旧版本置为 superseded、新版本、supersede 边、操作日志与依赖摘要失效一起提交；新版本继承原条目的 domain、sensitivity 与 `pinned_core`。
- 审批计划改为原子 claim，重复批准不会重复执行；失败落 `failed`；补齐 `set_relationship` 的创建与执行分支。
- 摘要发布校验预期 `generation` 与 cluster 成员，证据写入真实 `source_id`；Correct、SetStatus 与权限/内容 Update 在同一事务内失效依赖摘要。
- cleanup 对无 locator 或存在 `unavailable` 的任务标记 `blocked`，不再标记 `done`；gateway 启动时及每 5 分钟自动消费 `forget_cleanup`。
- 导出改为分页遍历，不再被 `Store.List` 的 100 条上限截断。
- 承诺创建拒绝直接进入 `fulfilled` / `cancelled` 终态。

### 隐私

- 数据目录 0700、主库 0600、备份目录 0700；debug 日志不再输出 system prompt、消息正文或工具参数原文，只记录长度与 SHA-256 前缀。

### 前端与文档

- 迁移页修正 legacy 隔离域、账本备份与重复迁移文案。
- 文档同步账本备份/校验、群聊读取、cleanup partial 语义与 0.7.10 行为变化。

### 升级

- 无 Schema 变更（仍为 v4），无配置字段变更；覆盖二进制并重启即可。
- 升级后首次启动会自动消费遗留 `forget_cleanup` 任务；无法核验的任务显示 `blocked`，需要人工处理。
- 如果已有 v4 库缺少 `forget-ledger.db`，永久遗忘会故障关闭；请恢复与该库匹配的账本备份，并用 `picoclaw memory ledger-verify --backup <path>` 校验。不要用其他实例的账本替代。

## v0.7.4

### 修复

- **修复 0.7.3 的启动阻断**：配置加载是严格未知字段校验，0.7.3 删除 `private_channels` 字段后，旧 `config.json` 里残留的该字段直接导致 `Failed to load config: unknown field(s): memory.private_channels`，gateway 无法启动、systemd 反复重启。0.7.4 恢复该字段定义（标记 Deprecated），旧配置可正常加载；值被忽略并记录一条告警，默认全渠道私密语义不变。
- 新增回归测试：含 `private_channels` 的旧配置必须能加载、加载后字段清空、`private_channel_exclusions` 不受影响。

### 升级

- 无 Schema 变更。从 0.7.2/0.7.3 升级只需覆盖二进制并重启。
- 如果已经手动删除过 config.json 里的 `private_channels` 行，无需改回。

## v0.7.3

### 修复

- **私密渠道改为排除制（默认全选）**：`audience=private` 的记忆对所有渠道可见，改为用 `private_channel_exclusions` 手动排除个别渠道。修复升级 0.7.x 后非 pico 渠道（如 QQ）`memory search` 零命中、旧 private 记忆不可见的故障；旧字段 `private_channels` 不再读取。
- **设置页新增「渠道记忆可见性」复选框**：默认全选，取消勾选即排除；设置 API 返回 `available_channels`（内置 pico + 已配置渠道适配器）。
- **群聊/公开会话不再进入自动抽取**：共享对话不会写入个人画像；读取侧群聊仍只允许 `audience=all`，与渠道配置无关。
- **删除 `allow_from` 为空时的重复安全警告日志**：接入行为不变，日志不再周期性刷屏。
- 迁移页与文档中的渠道可见性描述同步为 0.7.3 语义。

### 升级

- 无 Schema 变更（仍为 v4）；直接覆盖二进制即可。
- 旧配置里的 `private_channels` 会被忽略，默认全渠道私密立即生效；如个别渠道不应读取私密记忆，请在 `/memory` → 设置中取消勾选。
- 群聊行为收紧：0.6.x/0.7.2 之前群聊消息可能被抽入个人画像，0.7.3 起不再发生。

## v0.7.2

### 修复

- **启动不再自动迁移**：已有 v3 数据库（或缺对象的 v4 库）以故障关闭模式打开，普通记忆读写返回 `schema migration required`，只有 `picoclaw memory migrate` 或仪表盘迁移页可以执行 DDL；全新空库仍直接初始化为 v4。0.7.0/0.7.1 中“安装重启后库直接变成 v4、看不到迁移步骤”的问题不再存在。
- **启动不再对已有库执行 v4 DDL**：此前的 `Open` 会先创建 v4 空表，迁移未确认就已改变结构；现在只有空库才建 schema。
- **迁移页文案与建议更新为 v3 → v4**：确认框、说明、迁移结果和迁移后建议不再出现 v1/v2 → v3 的旧描述；结果区显示来源行数、已认领域/隔离域与域数量，迁移状态新增域与任务统计。
- `SourcesRebuilt` 语义修正为迁移后 `sources` 总行数，不再误用隔离域条目数。

### 测试

- 新增迁移行为断言：v3 库打开后必须 pending，读取与写入都返回 `ErrMigrationRequired`；显式迁移后才可用；缺对象的 v4 库同样需要再次显式迁移自愈。

### 升级

- 已由 0.7.0/0.7.1 自动迁移到 v4 的库无需处理，数据与备份保持不变。
- 仍是 v3 的库升级到 0.7.2 后，记忆功能会保持关闭，直到执行一次显式迁移；这是预期行为。
- 0.6.x 二进制禁止写 v4 数据库；回滚必须离线恢复备份并重放最新账本。

## v0.7.1

### 新增

- **发送点门禁**：`memory.allowed_chat_recipients` 白名单在每次实际模型调用前检查（主调用、fallback 候选、流式调用），未列入的 provider 返回不可重试的 `memory egress denied`，不会被静默改投。空列表保持兼容模式，不阻断现有部署。
- **跨存储清理执行器**：`forget` 在删除事务内写入 `memory_jobs`（`forget_cleanup`），manifest 保留来源消息定位与证据 HMAC（不存正文）。`picoclaw memory cleanup` 消费任务，对 JSONL 会话做精确内容匹配删除；匹配不到时报告 `unavailable/partial`，不伪造成功。
- **前端治理工作台**：`/memory` 新增“治理与运行”页，展示遗忘账本健康与待清理义务、待审批计划、后台任务统计、记忆域、承诺和阶段摘要，并支持批准计划、重放账本、生成摘要。

### 修复

- 清理任务与遗忘义务在同一主库事务提交，崩溃后不会丢失跨存储清理目标。
- 清理只处理 `forget_cleanup` 类型任务，抽取/摘要任务不会被清理 worker 误消费。

### 升级

- 无 Schema 变更（仍为 v4），无配置迁移。
- 如需启用接收方白名单，在 `config.json` 的 `memory.allowed_chat_recipients` 中列出 `provider` 或 `provider/model`；不配置时行为与 0.7.0 一致。
- 运行 `picoclaw memory cleanup` 可处理升级前遗留的清理义务。

## v0.7.0

### 新增

- **记忆 schema v4**：一次 `v3 → v4` 单段迁移（`memstore.CurrentSchemaVersion = 4`）。新增 owner/域（`memory_domains`）、渠道绑定（`memory_actor_bindings`）、处理用途许可（`memory_processing_grants`）、来源事件（`memory_origin_events`）、依赖表（`memory_dependencies`）、持久任务（`memory_jobs`）、审批计划（`memory_change_plans`）、承诺（`memory_commitments`）、主动回忆（`memory_recalls` / `memory_recall_feedback`）、摘要证据（`memory_summary_evidence`）。
- **旧迁移链移除**：不再包含 v1 → v2 → v3 的迁移代码。v1/v2 数据库会明确拒绝打开，需先用 0.6.x 升级到 v3，再由 0.7.0 迁移到 v4。
- **独立遗忘账本** `memory/forget-ledger.db`：`forget` 先写 journal（HMAC 选择器、目标清单、request_id），再改主库；主库或 outbox 回滚后仍可由账本重放。`replay-forget` 改为按账本 HMAC 匹配，跨备份阻止复活。
- **遗忘联动关系状态**：删除称呼/生日/情绪条目时同步清理 `relationship_state` 与历史，不再出现“忘了记忆但提示词仍叫这个名字”。
- **域内去重**：精确指纹唯一索引改为 `(domain_id, content_hash) WHERE status='active'`；模板折叠、近重合并、自动标量替换全部限定在同一 `domain_id`，不同权限域的同文记忆独立保留。
- **检索正确性**：权限（状态/域/受众）在 `LIMIT` 之前进入 SQL；长查询也保留 LIKE 回退；纯时间命中不再因缺少词面重合被丢弃；1-Hop 与主检索共享去重集合和层配额；预算计入分隔符与实际渲染文本。
- **统一服务层**：`MemoryService`（`pkg/memstore/service.go`）提供授权读写、一次性变更计划（`CreateChangePlan` / `ApproveChangePlan`，带目标 revision 的 CAS 冲突检测）；模型工具只能创建预览，不能自批永久遗忘。
- **阶段摘要与证据**：手工主题/阶段簇、逐 claim 绑定 entry/source、`generation` 递增失效；遗忘或纠错会使依赖摘要立即不可见。默认使用本地规则摘要器，不调用外部模型。
- **承诺与主动回忆**：承诺生命周期 `proposed → confirmed → fulfilled/cancelled`，到期不会自动判违约；主动回忆默认关闭，需要私密目标、每日上限与主题冷却；投递状态区分 `sent` / `delivery_unknown`。
- **持久任务队列**：租约、重试退避、attempts 上限后进入 `blocked`，已接受的遗忘/清理任务不会被容量淘汰。
- **Web API**：`GET /entries/{id}/inspect`、`POST /entries/{id}/correct`、`POST /entries/{id}/forget`（支持 `dry_run`）、`GET /domains`、`GET /ledger/health`、`POST /ledger/replay`、`GET/POST /clusters`、`/clusters/{id}/summaries`、`/summaries/{id}/evidence`、`GET/POST /commitments`、`/commitments/{id}/status`、`GET /recalls`、`/recalls/{id}/feedback`、`GET /jobs`、`GET /plans`、`POST /plans/{id}/approve`。
- **前端 API 客户端**：`web/frontend/src/lib/memory-api.ts` 补齐 inspect / correct / forget / 域 / 账本 / 摘要 / 承诺 / 任务 / 计划方法。
- **配置开关（默认关闭）**：`memory.sensitivity_capture`、`summary_enabled`、`llm_extraction_enabled`、`semantic_retrieval_enabled`、`proactive_recall_enabled`、`proactive_daily_limit`、`proactive_topic_cooldown_days`、`allowed_chat_recipients`、`allow_tool_forwarding`、`ledger_path`。缺失字段保持安全默认。

### 修复

- `memory` 工具改用真实请求渠道上下文（`ToolChannel`）读取，胶囊不再选择“配置里的第一个私密渠道”；无渠道上下文时拒绝敏感操作。
- `PUT /api/memory/entries/{id}` 的正文变化转为版本化 `Correct`，不再原地覆盖；`pinned_core` 条目在无 `force` 时拒绝正文/受众/作用域变更。
- 自愈式来源重建逐字段保留 `evidence_text`、`model`、`prompt_version`、`confidence`、`user_confirmed`、`message_id`；缺失列才补默认值。
- `SetRelationshipFull` 支持 TTL 三态（省略=保留、清除、设置），修复编辑时静默清除原到期时间。
- `TestExtractMoodGoesToRelationshipStateOnly` 改用可控时钟，不再依赖运行日期。
- 迁移报告继续兼容仪表盘输出；`migrate` 命令始终保留一份 `VACUUM INTO` 备份。

### 升级

- **迁移前置**：确认数据库已经是 schema v3（0.6.x 打开过一次）。v1/v2 数据库会被拒绝并提示先用 0.6.x。
- **迁移方式**：启动即自动执行（`Open` 时先备份再迁移），或 `picoclaw memory migrate`；仪表盘“迁移”页签名不变。
- **回滚限制**：v4 数据不可由 0.6.x 二进制直接写入；如需回到 v3，必须离线恢复备份并重放最新 `forget-ledger.db`。备份位置 `memory/backups/`，保留最新 2 份。
- **账本持久化**：`forget-ledger.db` 与 `memory.db` 同目录，权限 0600，必须与数据库一起备份；账本丢失时记忆服务按故障关闭处理，不会静默创建空账本。
- **新增默认关闭能力**：外部摘要/抽取/embedding、语义召回、主动回忆均不随升级启用。

## v0.6.0

### 新增

- 全局系统提示词：Launcher 新增「系统提示词」页面，可维护多套预设并随时切换当前生效项。
- 一处切换、全渠道生效：微信 / QQ / WebSocket / pico 等所有渠道从下一个对话轮次起统一使用新指令，无需重启 gateway。
- 配置独立存于 `~/.picoclaw/instructions.json`（权限 0600），与 `config.json` 解耦。改动通过既有 mtime 缓存失效机制传播，未引入新的热重载通道。
- 自定义指令合并进 `instruction.workspace` 同一个 PromptPart，既有提示词分层与缓存序列保持不变。
- API：`GET /api/instructions`、`PUT /api/instructions`，沿用 dashboard 会话鉴权。

### 修复

- `web/backend/api` 的 `TestMemoryAPI_MigrationStatusAndApply` 原先硬编码 schema 版本 2，改为引用 `memstore.CurrentSchemaVersion`，不再随 schema 升级失效。

### 升级

- 不新增、不修改 `config.json` 字段，无配置迁移；未配置该功能时系统提示词与 0.5.x 逐字节一致。
- `instructions.json` 不会自动创建，首次在页面保存时才写入。文件缺失或损坏时静默降级为不注入，并记录一条 warn 日志。
- 容器部署注意：`docker/docker-compose.full.yml` 仅挂载 `config.json` 与 `workspace`，需额外持久化 `instructions.json` 所在目录，否则重建容器会丢失配置。

## v0.5.10

### 新增

- 记忆 schema v3：`entries` 增加时间语义列与 `pinned_core`；`sources` 升级为证据记录；新增 `memory_relations`、`memory_clusters`、`memory_cluster_members`、`memory_summary_versions`、`memory_operations` 和 FTS5 索引。
- 一键迁移支持 v1 → v2 → v3：DDL 与版本号同一事务，逐列守卫，重复执行安全；备份收敛到 `memory/backups/` 并保留最新 2 份。
- 治理动作：`inspect / confirm / correct / archive / restore / forget`；`forget` 级联清理并按内容指纹阻止复活。
- 时间语义：今天/昨天/上周/上个月/去年夏天等短语解析为 `exact / date / approximate / range / planned`，近似时间不伪造单日。
- 混合检索：Anchor、FTS、LIKE、时间通道、1-Hop 关系扩展；`pinned_core` 命中锚点无条件置顶。
- 场景胶囊：`load_capsule` 支持 `t0` / `t0_compact`，公开渠道整体返回空。
- 三层预算记账：固定块、边界块、检索块分别计数，`memory audit` 输出实测 token。
- CLI：`memory repair`、`memory inspect`、`memory rebuild-fts`、`memory forget`、`memory replay-forget`、`memory capsule`。
- API：`GET /api/memory/ops`、`GET /api/memory/capsule/{id}`。

### 修复

- 台词/设定稿不再写入 `real/profile`；`记住` 只在句首触发，引号与【】内容按比例跳过，称呼提取忽略引号内和疑问句。
- 未知 predicate 保留 `attributes.original_predicate`；白名单补齐 `助手人设 / 系统架构 / 备份规范 / 场景 / 世界观`。
- `pinned_core` 条目不会被自动 supersede，冲突进入待审核，只能 `correct --force` 显式替换。
- 两字中文查询走 LIKE，修复 FTS5 trigram 对「生日」「同意」等短词 100% 失配。
- `use_count` 回写不再触发 FTS 重建。
- 固定注入预算不再被边界块静默突破，边界块有独立上限并计入总账。

### 升级

- 首次打开会先备份并升级 schema；在 `/memory` → “数据库迁移”执行数据迁移，或运行 `picoclaw memory migrate`。
- 迁移幂等，不删除条目；参考库的 9 条 relationship 与 14 条 `待分类` 会归位。

## v0.5.1

### 修复

- 记忆库表格改为固定列宽，状态列不再被挤出，重要度列不再被压扁。
- 类型列显示 predicate / facet；长文本截断时保留悬停完整内容提示。
- 记忆详情面板限制最大高度并支持内部滚动，长文本编辑时底部字段仍可访问。

### 升级

- 无数据库或配置文件结构变更。
- 更新 launcher 二进制并重启即可。

## v0.5.0

### 新增

- 记忆库 schema v2：`entries.facet`、`personas` 的 `(id, version)` 与 `realm/audience/scope`、`relationship_state.expires_at` 和 `relationship_state_history`。
- Launcher `/memory` 增加“数据库迁移”页，可一键备份并升级 schema v2；新增 `GET /api/memory/migration/status`、`POST /api/memory/migration/apply`。
- CLI 新增 `picoclaw memory migrate`。
- `memory` 工具支持 `subject`、`predicate`、`facet`、`value`、`supersedes_id`、`emotional_weight`、`valence`，以及 `update_state`。
- relationship 条目进入提示词检索候选，单次最多 2 条；注入命中后异步批量回写 `use_count/last_used_at`。
- 移除未使用的 `/api/memory/reindex` 空接口。

### 修复

- persona 注入按渠道、realm 和 audience 过滤；`fictional/private` 伴侣人设不再进入公开渠道。
- `personas` 同 id 多版本不再撞主键。
- supersede 只对 profile 单值事实自动生效；其他层需要显式 `supersedes_id`，避免同一 predicate 的不同侧面互相覆盖。
- 空 predicate 统一为“待分类”，未知 predicate 不再产生新的垃圾桶键。
- 迁移会把参考库 v13–v21 的 9 条 relationship 写入 predicate/facet，并保持 active。

### 升级

- 无配置文件结构变更；首次打开记忆库会创建 schema v2 备份并升级 schema。
- 在 `/memory` → “数据库迁移”执行一次数据迁移，把空 predicate 标记为“待分类”。

## v0.4.6

### 修复

- `boundary` 从固定块预算中独立出来，单独拼接在固定上下文末尾；大 profile / relationship 不再挤掉边界规则。
- `boundary` 注入增加 `audience` / `private_channels` 过滤，`private` 边界只进入私有渠道。
- `boundary` 注入增加 `inject_fictional` 过滤，未开启虚构注入时 `fictional` 边界不会进入真实对话。
- 新增回归测试：大 profile 不会挤掉 boundary；private / fictional boundary 不会在错误渠道出现。

### 升级

- 无数据库 schema 或配置文件结构变更。
- 更新 gateway / launcher 二进制并重启即可。

## v0.4.5

### 修复

- `memory` 工具的 search 改为跨层检索，默认覆盖 persona / profile / relationship / episodic / procedural / boundary，并支持 `realm` / `layer` / `status` 过滤。
- 修复工具搜索忽略 `realm/layer` 参数、只返回 active `episodic/procedural` 记录的问题；生日、画像、关系设定和 private 记忆现在可以被工具搜索到。
- 修复提示词检索返回无关记忆的问题：query 非空时，相似度为 0 的候选不再注入；移除 SQL 预 `LIMIT`，避免较早的相关记忆被截断。
- 保留提示词检索的 audience、私有渠道和 fictional 隔离；单字中文查询（如“海”）现在也能命中相关事件。
- 修复 `memory search` 在任何查询下都返回同一组 work/procedural 记录的问题。

### 新增

- Launcher `/memory` 增加“数据库修复”：按 realm / layer / status / audience / 关键词预览匹配，批量迁移分类；执行前自动用 SQLite `VACUUM INTO` 备份。
- 新增 `POST /api/memory/repair/preview` 和 `POST /api/memory/repair/apply`。

### 升级

- 无数据库 schema 或配置文件结构变更。
- 更新 launcher / gateway 二进制并重启即可。
- 生产数据如果仍是旧的 realm/layer 分布，可在 `/memory` 的“数据库修复”页面分批迁移；不需要手写 SQL。

## v0.4.4

### 修复

- 运行中的 gateway 会自动加载 CLI 对 `cron/jobs.json` 的新增、删除、启用和禁用，约 500ms 内生效，不再需要重启。
- gateway 停机期间到期的一次性任务会在启动后立即执行一次，不再永久丢失。
- 失败的一次性任务保留为 disabled，写入 `lastStatus`/`lastError`，可通过重新启用立即重试。
- Agent 调用、shell 命令和消息提交失败会真实写入任务状态；`cron list` 显示模式、上次运行、状态和错误信息。
- 配置重载时停止旧的 Cron/Heartbeat 调度器，避免新旧循环重复执行同一任务。
- `tools.cron.enabled=false` 时不再让已持久化任务静默空转，执行器仍会安装。
- 删除最后一个任务后 `jobs.json` 写入 `[]`，不再写入 `null`。
- Cron 日志接入项目 logger，失败和重载信息进入 gateway 日志。

### 新增

- Cron 任务支持 `deliver: true` / `--deliver` 直接投递，不经过 Agent 推理。
- CLI `cron add` 要求 `--channel` 和 `--to`，避免任务执行后没有投递目标。
- 定时任务文档补充热加载、过期补执行、失败保留、直接投递和超时说明。

### 升级

- 无配置或数据库结构变更。
- 更新 gateway / launcher 二进制并重启即可。

## v0.4.3

### 修复

- 记忆库列表改为服务端分页，每页 100 条，支持上一页、下一页和当前页码显示。
- 搜索或切换领域、类型、状态筛选时自动回到第 1 页，并滚动到列表顶部。
- 下一页通过多取 1 条判断是否还有数据，避免最后一页出现空白页。
- 记忆页面改为整页滚动，移除表格固定 520px 高度；宽屏下编辑面板保持吸顶，所有记录都可以通过翻页和页面滚动访问。

### 升级

- 无配置或数据库结构变更。
- 更新 launcher 二进制并重启即可。

## v0.4.2

### 变更

- 移除旧 `MEMORY.md` 与每日笔记的运行时兜底。SQLite 记忆库是唯一记忆源；`memory.enabled: false` 或数据库不可用时不再注入文件记忆。
- 系统提示不再要求模型更新 `MEMORY.md`，改为使用 `memory` 工具；workspace 提示中不再列出旧文件路径。
- 删除旧 `MemoryStore`，`MEMORY.md` 不再参与系统提示缓存失效；新增回归测试，确保旧文件不会进入提示词。
- 文档补充 `goolm,stdjson` 构建标签说明：直接调用 Go 时需要显式传入，`make build` 已包含。

### 升级

- 无配置或数据库结构变更。
- 可以直接删除 `workspace/memory/MEMORY.md`；运行时不会读取，也不会自动重建。
- `picoclaw memory import` 仍是显式的一次性旧数据导入命令；`picoclaw memory render` 仅用于手动导出，导出结果不会被运行时读回。

## v0.4.1

### 修复

- 普通聊天不再进入记忆待审核池。抽取器不再把“设定”“扮演”“剧情”“人设”“世界观”“虚构”“故事线”等常见角色扮演词当作记忆触发条件。
- 不再扫描助手回复中的记忆关键词；只有用户明确陈述才会生成记忆。
- 自动抽取仅处理明确的“记住/记一下/别忘了”、称呼、偏好/过敏、生日/纪念日和带日期的事件。

## v0.4.0

### 新增

- SQLite 长期记忆库（`workspace/memory/memory.db`），支持分层条目（`real/fictional/work/unknown`）、关系状态、人格、边界和来源追踪。
- 记忆去重：精确哈希、模板折叠、中文 bigram 相似度、SimHash 近似去重和冲突替代。
- 记忆审核队列（`pending_review`），不确定的记忆需人工审核后才进入提示词。
- Launcher 记忆页面（`/memory`）：概览、搜索编辑、审核、关系与人格、设置。
- `picoclaw memory` CLI：`import`、`audit`、`stats`、`compact`、`export`、`render`。
- `/api/memory/*` 关系与人格记忆接口。
- 0.3.x workspace 一次性导入：任务记录、会话摘要和旧 `MEMORY.md` 条目。
- 可迁移 workspace：`agents.defaults.workspace` 支持相对路径并按 `PICOCLAW_HOME` 解析，记忆库不保存机器相关绝对路径。

### 性能

- Pico 流式中间帧限流，减少高频全量快照。
- 最终流式帧先于会话保存和压缩发送。
- Pico WebSocket 写操作增加超时，慢客户端不再无限阻塞 agent worker。
- 模型 HTTP 连接池复用，减少并发会话的 TLS 握手。
- 会话 JSONL 追加改为批量异步写入，历史保存不再占用回复热路径。
- 单轮内复用工具定义。
- INFO 级别记录 TTFT 和 chunk 指标。

### 修复

- 修复异步子任务交付、渠道关闭和 agent 测试辅助代码中的数据竞争。
- 会话 API 不再在缓冲写入完成前读取 JSONL 文件。
- 记忆导入可重复执行，不再重复创建 pending 摘要或旧任务。
- 注入前按 `audience` 和 `private_channels` 过滤私密记忆。
- 导入时折叠旧任务模板并跳过占位条目。

### 变更

- README 围绕 0.4.0 重写；项目入口文档只维护英文和简体中文。
- SQLite 记忆启用后，运行时不再读取旧 `MEMORY.md`。
- 0.3.x 配置没有 `memory` 节时，加载时自动补默认值。

### 迁移

0.3.x → 0.4.0 **没有自动 schema 迁移**。详见 [从 0.3.x 迁移到 0.4.0](docs/migration/0.4.0.md) 和 [长期记忆指南](docs/guides/memory.md)。

### 不兼容变更

- 不再发布 Linux/mipsle 二进制：纯 Go SQLite 驱动不支持 MIPS32。
- 长期记忆状态保存在 `workspace/memory/memory.db`。
- 旧 `MEMORY.md` 内容如需保留，必须导入一次。
- 复制或导入 workspace 时必须停止 gateway 和 launcher。

## v0.3.3

### 变更

- 适配 OpenCode Go 的会话请求头：自动注入 `x-opencode-session`，修复 `400 MissingSessionID`。
- Launcher 应用蓝色亮色/暗色主题。

## v0.3.2

### 新增

- 可配置的默认 fallback 模型链。
- Pico 渠道逐轮 token 用量。
- DeltaChat 初步支持。

### 修复

- QQ 网关鉴权方案失效时自动重试。
- 修复 `write_file` 覆盖引导、`exec` 自定义 allow/deny 规则。
- 修复 LINE 响应体关闭错误处理。
- 修复 launcher setup CSRF、pnpm lockfile 重复条目、跨平台路径等问题。

### 变更

- 发布流程改为仅发布二进制包，停止 Docker Hub 发布。
- 升级 Anthropic SDK、golang.org/x/crypto、React 相关依赖等。
