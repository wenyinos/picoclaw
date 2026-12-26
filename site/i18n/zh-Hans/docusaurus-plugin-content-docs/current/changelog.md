---
id: changelog
title: 更新日志
---

# 更新日志

## 1.3.5（当前稳定版）

1.3.5 完成 Phase 1–6，涵盖 Provider 流式/缓存、多模态工具、记忆治理、运维可观测性、Pico Web、主动关怀与路由。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载，无需数据库迁移，**0 新增依赖**。

- **Phase 1 — Provider 与多模态**：Anthropic 原生流式与提示词缓存、Gemini cache token 用量统计、流式冷却持久化、非 UTF-8 `web_fetch` 解码、OOXML `read_office` 文档读取工具、Whisper/OpenAI TTS 提供商。
- **Phase 2 — 记忆与治理**：Seahorse 配置与 `sessionKey` 修复、Evolution 清理器、`/incognito` 临时无记忆会话、零迁移多域关系状态与 capsules、账本 HMAC 密钥轮换（`ledger_keys`）与跨备份 `origin_retractions` 同步、跨回合与摘要持久化 `MemoryUseManifest`、LLM + 确定性事件时间抽取、B 阶段主题建议/时间线、沟通偏好提案，以及生效的 `summary_enabled` / `allow_tool_forwarding` 守卫。
- **Phase 3 — 可靠性、Cron、Todo 与渠道**：`todo` 持久化存储、Cron `gronx`/时区校验与 `run_now`/运行历史、Outbox 指数退避与 `/outbox` 命令、4 渠道 `MediaResultSender`、`IdentityLinks`、`/whoami`，以及基于共享校验器/探测器的无头运维 CLI 命令。
- **Phase 4 — 用量、可观测性与运维**：独立 Token 用量账本与预算熔断（`UsageBudgetConfig`）、Gateway SSE 可观测性、动态 `/ready`、更新器回滚、备份上传/下载、记忆导出筛选与 MCP 动态刷新。
- **Phase 5 — Pico Web**：会话搜索/重命名/导出/分叉、非图片文件上传与原生 Pico Web 审批卡片。
- **Phase 6 — 主动关怀与路由**：勿扰时段、承诺提议、生日纪念日扫描、多目标私聊主动召回、多模态路由修复与可选意图权重。

## 1.3.1（上一稳定版）

1.3.1 新增 `send_image` 的 DeepSeek 图片搜索与以图搜图，并把 QQ 原生、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书的入站引用消息统一接入 Agent Prompt。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段，未新增依赖。

- **DeepSeek 图片搜索 / 以图搜图**：`send_image` 通过 `tools.web.deepseek_search` 接入 `text_to_image` 和 `image_to_image`；新增 `image` 参数，支持公网 URL、`media://` 引用或 workspace 本地路径，本地图片以 Base64 提交。Tavily 与 SerpAPI 继续用于文本搜图；Tavily 不支持以图搜图，SerpAPI 以图搜图未接入。
- **统一引用消息上下文**：一层引用快照转换为命令安全的 `<im_reply_to>` Prompt 块；引用图片下载并沿用现有图片限制，引用文件/语音/视频只保留类型和名称摘要。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持，见 `docs/design/im-reply-reference-followup.zh.md`。

## 1.3.0（上一稳定版）

1.3.0 完成 Wave 1（1.0–1.4）全部能力，并新增生图前把润色后的提示词回复到原渠道。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段。新增 1 个可选渠道字段 `dm_policy`（默认 `pairing`）与 1 个官方 Go 依赖 `golang.org/x/image v0.49.0`，无新增前端依赖。

- **按渠道 DM 配对码**：新增可选 `dm_policy`（`pairing`、`allowlist`、`open`，默认 `pairing`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`）。陌生私聊在下载附件和写会话前前置拦截并返回 5 语言引导文案，仅在 Dashboard 渠道页批准/拒绝/撤销（`PICOCLAW_HOME/state/pairing.json`，`0600`）。
- **命令作用域保护**：14 个高危/跨会话命令（`reload`、`model`、`switch`、`workspace`、`delivery`、`session`、`subagents`、`list`、`show`、`check`、`use`、`batch`、`send`、`cancel`）标为 `DirectOnly`，群聊/公开会话 fail-closed 拦截（保留 `/status`、`/reasoning`）；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单自动隐藏。
- **审批去盲批与原生按钮**：`ApprovalPrompter.SendApproval` 附带白名单脱敏参数摘要并使用 per-chat FIFO 队列防盲批；修复上下文丢失、误吞 placeholder、企微提前终结流轮次及 Discord 超时泄漏；新增 Telegram、飞书、QQ 原生批准/拒绝按钮（与 Discord 并列，Pico Web 按钮拆至 Wave 3.4）。
- **群历史、企微隔离与并发收口**：6 渠道 + `whatsapp_native` 在群触发早退前旁路归档群历史；解除 7 通道硬编码（支持钉钉与多 Bot）并撤掉 `weixin` 误声明；修复 `wecom`/`wecom_app` 实例命名、群触发过滤与 `reqid_store` 隔离；收口审计遗留 `C-2`、`C-4`、`G-4`、`G-5`、`G-10`。
- **WebP/BMP 解码与提示词回发**：引入 `golang.org/x/image v0.49.0` 打通静态 WebP/BMP 解码（BMP 发模型前强制转 JPEG，动画 WebP 不支持并回退）；`generate_image` 调用生图 Provider 前先将润色后的提示词回复到原渠道（10 秒超时，失败仅记警告不阻断）。

## 1.2.7（上一稳定版）

1.2.7 新增 Agnes Image 2.5 Flash 图片渠道、生成前 LLM 提示词润色、独立图片缓存与手动清理、TeleAI 短语音 ASR + MiMo ASR、代码审计整改与聊天列表虚拟化。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载；唯一新增依赖是前端 `@tanstack/react-virtual@^3.15.4`。

- `generate_image` 支持两个可切换 Provider：`teleai`（Xing-Image2.0，异步轮询）与 `agnes`（`agnes-image-2.5-flash`，同步 `POST https://apihub.agnes-ai.cn/v1/images/generations`，尺寸档位 `1K`–`4K` 默认 `2K`，`extra_body.response_format` 支持 URL 或 Base64）。后台「工具 → 图片生成」增加 Provider 下拉与尺寸档位。
- 调用图片 Provider 前，`generate_image` 先用当前 Agent 文本模型执行一次无工具快速润色，识别并展开简短需求中的对象/人物/概念为具体视觉特征（20 秒超时、600 tokens、归一化并截断到 2000 字符）；失败自动回退原始提示词。
- 生成图片使用独立 `generate-image-*` 缓存前缀；「工具 → 图片生成 → 图片缓存 → 清理图片缓存」（`POST /api/tools/image-cache/clean`）只删除超过 1 分钟的普通 `generate-image-*` 图片，不触碰 `send-image-*`、`tts-*.mp3`、目录和符号链接。
- `transcribe_audio` 改为 TeleAI 短语音识别 2202011（`ffmpeg` 解码 16 kHz/16 bit/单声道 PCM，按 60 秒切片，不需要公网媒体桥），并新增可切换的 MiMo ASR（`mimo-v2.5-asr`，OpenAI 兼容 `input_audio` data URL，wav/mp3 直传，`language` 支持 `auto`/`zh`/`en`）。语音设置在「语音 → 语音识别」卡片；工具页媒体设置只保留图片生成。
- 代码审计整改：`pinned_core` 的 realm/layer 守卫与 boundary supersede fail-closed、`/reload` 未配置 token 返回 503、`/health` 仅认证请求返回 PID、配置更新与 `.security.yml` 严格未知字段校验、`sanitizeSessionKey` 拒绝 `.`/`..`、日志目录/文件权限收紧、解压权限归一、Docker compose 非 root、CI 审计与权限修复、Cron 保存失败恢复调度、PID 临时文件唯一化、HTTP 重试请求安全重放，以及此前被吞错误改为记录日志。
- 前端：聊天消息列表接入 `@tanstack/react-virtual`（先过滤可见消息、动态测高、加载更早消息按索引锚定），并补齐剩余五语言硬编码文案。

## 1.2.6（上一稳定版）

1.2.6 新增两个可选的媒体工具，默认接入 TeleAI：`generate_image`（Xing-Image2.0）与 `transcribe_audio`（Xing-Audio4.0）。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载，未新增 Go/前端依赖。

- 两个工具默认禁用且默认仅私聊。后台「工具 → 媒体与语音」页可编辑 Provider 配置（base URL、提交/查询/文件路径、模型、Task ID、超时、API Key/App ID）；活动 Provider 默认预填 TeleAI。
- 凭据只写入 `.security.yml`（0600）；GET 只返回 `api_key_set` / `app_id_set` 并支持显式清除。未配置凭据时卡片显示 `requires_image_provider` / `requires_asr_provider`。
- 默认总超时 600 秒（60–1800），从提交时刻起算；轮询间隔默认 3 秒（图片）与 2 秒（ASR）。实测：1 张 normal 约 25 秒，4 张 16:9 highres 约 89 秒。
- `transcribe_audio` 支持公网 URL 或 workspace 音频文件；配置 `public_base_url` 后，本地音频通过随机、30 分钟有效的 `/api/asr-media/{token}` 路由暴露；流式 ASR 暂未接线。
- 5 语言文案、工具配置文档、语音指南与站点页面同步更新；`pkg/config/security.go` 的 `reflect.Ptr` 旧别名改为 `reflect.Pointer`。

## 1.2.5（上一稳定版）


1.2.5 新增两个可选的本机命令行集成工具：`bilibili`（`uv tool install bilibili-cli`，命令 `bili`）与 `xiaohongshu`（`uv tool install xiaohongshu-cli`，命令 `xhs`）。主库 Schema 保持 **v4**、配置 Schema 保持 **v3**，旧 `config.json` 可直接加载，未新增 Go/前端依赖。

- 两个工具默认禁用，对应命令不在 gateway 的 `PATH` 中时卡片显示阻塞原因 `requires_bili_cli` / `requires_xhs_cli`，并写明安装命令；卡片控制私聊/群聊范围。
- 工具内部以固定参数直接调用 CLI（无 shell、不经过 `exec`）。只读动作在私聊和群聊均可用；登录/退出及所有写入或删除动作仅限私聊，删除类需 `confirm=true`。本地文件参数必须位于 workspace 内，`bilibili audio` 输出到 `<workspace>/media/bilibili-audio-*`。
- `login` 支持 `method=qrcode`（将二维码 PNG 发到当前聊天，后台轮询最长约 4 分钟，结束后发固定通知、不唤醒模型；全局同一时间仅一个登录进程）或 `method=cookies`（写入用户粘贴的 Cookie 到 CLI 自己的凭证文件并用 `status` 校验）。
- 服务端需安装 `bili` 与 `xhs`；仅 `bilibili audio` 默认切分时需要 `uv tool install 'bilibili-cli[audio]'` 安装 PyAV。不需要浏览器、Camoufox、Xvfb 或 ffmpeg。真实只读冒烟已确认 `bili hot`/`bili search` 正常，`xhs` 未登录路径返回明确的 `not_authenticated`。

## 1.2.0（上一稳定版）

1.2.0 聚焦安全与并发加固、性能与体积优化、架构拆分与五语言一致，以及严格 CI/lint 门禁与原生单测。主库 Schema 保持 **v4**，配置 Schema 保持 **v3**，无需数据库迁移，旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段。

- **安全与并发加固**：多 Bot 脱敏、IPAllowlist 顺序、`ExecTool` 鉴权/进程组超时、代理 DNS SSRF、Seahorse 摘要 DAG 修复、Memory API 统一治理、死锁/闭通道 panic 清零与 `resourcelock` fail-closed。
- **性能与体积优化**：零分配向量余弦扫描、`applyMMR` 降阶、`LoadConfig` 单次解析、`ContextBuilder` 热路径去 YAML；前端 5 语言动态懒加载与精简高亮，入口主包 `956.26 kB` → `561.73 kB`（gzip `173.26 kB`，降幅约 41%）。
- **架构拆分与五语言一致**：19 个超千行 Go 文件同包拆分为 61 个内聚模块；前端大页面模块化拆分、`window.confirm` 清零、共享 `<LanguageSwitcher />` 与 `check-i18n.mjs` 静态校验（5 语言 1,442 keys）。
- **严格门禁与原生单测**：`go vet` 0 告警（消除 7 处 `copylocks`），高价值 `golangci-lint` 清零并启用 `ineffassign`。CI 补齐 `-race`/格式/审计/发布硬门禁，并新增 `pkg/tokenizer` 与零新依赖 Node 原生前端纯逻辑单测（34 用例）。

## 1.1.7（上一稳定版）

1.1.7 新增 owner 审批的 Web 渠道 boundary 提案，主库 Schema v4、配置 Schema v3 保持不变。模型只能从 `memory.boundary_proposal_channels`（默认 `["pico"]`）中配置的 Pico 类型 Web 聊天发起 `boundary_add` / `boundary_correct`，提案以 pending 状态写入 `memory_change_plans`，在记忆后台由 owner 批准前不会进入提示词。批准时重新校验 payload digest 与目标 `row_revision`，拒绝则丢弃提案。`supersedes_id` 指向 boundary 也走提案，IM 渠道、模型与 CLI 不能批准。本次还修复 `CronService` 在 `Start` 后立即 `Stop` 时可能永久阻塞的竞态并增加回归测试，同时包含前端全量 Prettier 与记忆页 React hooks 告警清理。

## 1.1.6（上一稳定版）

1.1.6 修复配置与 Cron 的跨进程并发问题，主库 Schema v4、配置 Schema v3 保持不变。配置写入使用独立 `config-write` 锁命名空间，Dashboard/CLI 在 Gateway 持有长期共享数据锁时也能正常保存配置。配置写锁位于配置文件同目录，`LoadConfig` 获取共享读锁。`config.json` 与 `.security.yml` 先备份再原子 rename 覆盖并支持失败回滚，避免文件缺失或混合代次读取。Cron `jobs.json` 的读改写通过 `<workspace>/cron/.locks` 跨进程锁在 Gateway、Dashboard 与 CLI 间串行化，并在合并前重新加载磁盘最新状态。

## 1.1.5（上一稳定版）

1.1.5 是 2026-12 代码审查后的安全与可靠性整改版本（66 项 P1/P2/P3）。新增/加强记忆备份配对证明与严格账本还原、清理租约 fencing、渠道认证与投递终态、Dashboard 首次设置令牌与服务端会话、仅校验严格 SHA-256 的官方来源更新器（不要求发布者签名）、配置原子写入与候选式热重载、前端竞态修复、五语言补全，以及发布/Docker/安装器加固。主库 Schema 保持 v4、配置 Schema 保持 v3，旧配置可加载。

## 1.1.3（上一稳定版）

1.1.3 增加经过校验的记忆备份与整机迁移，主库 Schema 保持 v4、配置 Schema 保持
v3。记忆备份先合并 WAL，再用 `VACUUM INTO` 生成 `memory.db` 与
`forget-ledger.db` 快照，写入后回读校验，并按 `memory.backup_retention`
（默认 2）轮转。整机归档额外包含配置、`.security.yml`、launcher 登录库、
模型目录、home state/skills 与 workspace；logs、cache、media 和嵌套备份被排除。

还原采用排队 + 启动前应用：记忆还原在打开 Store 前、整机还原在读取配置前执行。
待还原显示大小/SHA-256 并支持取消；当前文件移动到 `pre-*-restore-*`，安装或
迁移失败自动回滚。launcher、gateway 与 CLI 通过跨进程锁串行化操作，仪表盘显示
最近还原健康状态（Schema、账本、intent、cleanup）。CLI 覆盖备份、列表、还原与
取消；自动备份仅覆盖记忆库且默认关闭。

整机归档包含明文密钥、未加密；整机迁移要求 `memory.db_path` 位于 workspace 内。

## 1.1.2（上一稳定版）

1.1.2 删除 SILK 出站并恢复 MP3 投递，主库 Schema 保持 v4、配置 Schema 保持 v3。
QQ 直接上传原始 `send_tts` MP3 作为 `file_type=3` 语音；微信作为完整文件附件发送。
SILK 在生产不可用。go-silk 输出在 QQ 无法播放（dsh-im/QQ SDK 参考实现使用
silk-wasm），iLink 会静默丢弃 bot 方向 `voice_item`。旧 `voice_silk_enabled` /
`voice_max_seconds` 字段保留但忽略，旧配置仍可加载。

## 1.1.1（上一稳定版）

1.1.1 修复 QQ/微信 SILK 语音条，主库 Schema 保持 v4、配置 Schema 保持 v3。
`send_tts` 的出站媒体类型是 `voice`，而 1.1.0 的转换条件只接受 `audio`，导致 MP3
被当作文件发送。现在两种类型都会转换；QQ 将 `voice` 归类为语音上传，微信生成
`voice_item` 且 `encode_type=6`。跳过原因会写入日志，并有微信上传/发送模拟测试与
服务端真实 22.968 秒 24kHz 单声道样本验证。

## 1.1.0（上一稳定版）

1.1.0 完成 P0 出站可靠性、SILK 语音条、五语言机器人固定文案与 P1 渠道能力，
主库 Schema 保持 v4、配置 Schema 保持 v3。旧 `config.json` 可直接加载。

### 新增

- `agents.defaults.bot_language`（默认 `zh`，可选 `en`、`pt-BR`、`bn-IN`、`cs`）本地化固定命令、菜单、help、usage 与错误文案；模型自由回复不强制语言。
- QQ/微信 SILK 语音条：`voice_silk_enabled` 与 `voice_max_seconds`（5/15/30/60）。只编码 24kHz 单声道 TTS；超限或编码失败发送完整文件。riscv64/loong64 与 `-race` 构建返回 unsupported。
- 最终回复、流式更新与 message 工具的工具调用原文防护。
- 出站失败 outbox：`<workspace>/state/outbound-failed.json`（0600、原子写），每聊天最多 4 条、最多 3 次重试，`delivery_unknown` 不自动重试。
- Telegram `dm_allow_from`、`group_allow_from`、`command_allow_from`。
- 飞书 `auto_topic_on_mention`、`native_command_panel`、`assistant_center_card`，语音输入自动语音回复。
- 钉钉 `reply_format=card|text` 与 `card_menu`。
- WhatsApp native 识别 LID 自聊，禁用编辑并发送新的完整回答。
- 每 bot `agent_id` 与控制台 `alias`，以及渠道连接测试 API 与后台诊断。
- 新设置的五语言控制台文案。

### 已知边界

- 飞书、钉钉、WhatsApp 的 P1 行为由单元/协议测试覆盖，尚未在真实租户验收。
- 连接测试是凭证与连通性探测，不发送聊天消息。
- SILK 不接受 44.1kHz 输入。

## 1.0.1（上一稳定版）


1.0.1 新增 Matrix E2EE 加密媒体，主库 Schema 保持 v4、配置 Schema 保持 v3。
图片、文件、音频、视频在上传前使用 AES-256-CTR 加密并以 `file` 对象发送；
入站密文校验 SHA-256 后解密。加密房间内的明文媒体会被拒绝。设备验证、
密钥备份/SSSS 与交叉签名 UI 仍未提供。

## 1.0.0（上一稳定版）

1.0.0 一次性补齐 dsh-im 的 IM 能力，主库 Schema 保持 v4、配置 Schema 保持 v3。
`dsh-im` 指 DeepSeek Harness（DSH）的 IM 接入插件，是外部项目；本版本以其
5.13.0 渠道能力面作为对齐目标，不引入运行时依赖。旧 `config.json` 可直接加载，
新能力均为可选。

### 渠道与共享能力

- 新渠道：企业微信应用（`wecom_app`）、邮件（`email`）、Matrix（`matrix`，goolm 文本 E2EE）、iMessage（`imessage`，所有平台，文本 + 图片/文件附件）。
- Telegram、Discord、Slack、飞书、QQ、WhatsApp 可选群历史，提供 `group_history` / `group_file`；可选上下文注入是独立开关，默认关闭。
- 每渠道 `message_mode=steer|queue`，排队消息持久化，在途任务中断只发送一次提示。
- 主动投递目标、带鉴权的 `/api/proactive/send`、控制台管理与 `/delivery` 会话同步。
- `tools.approval` 支持 Discord 批准/拒绝按钮（仅发起人）与文字回退；上下文增强与入站图片限制。
- 扩展命令：`/new`、`/status`、`/version`、`/model`、`/reasoning`、`/compact`、`/session`、`/workspace`、`/history`、`/steer`、`/batch`、`/send`、`/cancel`、`/menu`、`/delivery`。

### 平台更新

- 飞书 live COT/卡片/线程/合并转发、钉钉 AI Card/媒体、QQ 原生菜单、Slack/Discord 流式、WhatsApp native 模式、微信额度队列，以及可新增/删除渠道实例的控制台。

### 升级

- 不需要数据库迁移；Schema 仍为 v4。只有缺少 `personas.domain_id` 的旧 v4 库仍需显式 `picoclaw memory migrate`。
- Matrix E2EE 使用默认 `goolm` 构建标签；加密房间只支持 text/notice，加密媒体明确拒绝。

## 0.9.35（已发布）

### 检索质量

- 增加证据门槛：没有词面、锚点、时间或有效语义证据的条目不再仅凭 importance/recency 通过，无证据查询可以返回空结果。
- `semantic_min_similarity` 默认值调整为 `0.50`；`retrieval_min_score` 保持 `0.12`，短关键词查询内部使用更高的 `0.15` 下限。
- `几天`、`多少天`、`多久`、`多长时间`、`7天` 等数量/时长查询使用 temporal 画像，明确写出时长的条目优先于只泛泛提到主题的条目。
- 语义命中返回最佳块片段并保留 entry ID；提示词注入标记 `layer/realm/chunk`，不再倾倒整条长文。
- 整条向量只作为无分块条目的兜底并降低权重；短英文 profile 不再压过主题记忆，fictional 交错从实际最高分 realm 开始。

### 记忆后台

- 「数据库维护」合并原「数据库迁移」与「数据库修复」，并包含 0.7.26 一次性升级向导。
- 各记忆标签增加用途说明；数据库维护页说明确认与备份行为。
- 保存记忆设置后刷新 Gateway 状态，需要重启时右上角显示「重启 Gateway」按钮。

## 0.9.33（上一稳定版）

### 分块检索

- 长条目按标题/段落切块写入可选表 `entry_embedding_chunks`；检索取同一 entry 的最佳块余弦。
- 尚未分块的条目在渐进回填期间继续使用整条向量。
- 「创建索引」返回 `chunks_processed`/`chunks_remaining`。

### 查询分流与评分

- 短关键词查询以 FTS/BM25 与锚点为主；长句/疑问句以语义为主。正文中一次晚出现的命中不再得到满词面分。
- `semantic_min_similarity`（默认 0.40）与 `retrieval_min_score`（默认 0.12）过滤弱候选；无答案查询可返回空。
- MMR（λ=0.75）、`memory` 工具 2 条 profile 上限与 realm 交替合并减少重复版本与短画像刷屏。

## 0.9.32（上一稳定版）

### 会话并行

- 后台「配置 → 智能体」新增「最大并行会话数」（1–8，默认 1）：`1` 为串行；`2–8` 允许不同会话并行，同一会话的消息仍串行。保存到 `agents.defaults.max_parallel_turns`，修改后需重启 Gateway。
- API 保存校验 0–8（`0` 兼容旧配置，等同串行），超出范围拒绝。

### 手动语义索引

- 记忆设置页新增「创建索引」按钮，调用 `POST /api/memory/embeddings/backfill`，按每批 16 条处理全部待回填向量，返回 `model`、`processed` 与 `remaining`。
- 接口先检查 `entry_embeddings`：可选表不存在时返回明确错误且不调用 Embedding API；迁移完成前按钮保持禁用，重复点击返回 409。

### 修复

- `memory.embedding_model` 的 `model_list` 别名会解析为真实 Provider 模型 ID，用于 `/embeddings` 请求与本地向量键，修复此前别名请求被 Provider 拒绝的问题。

## 0.9.31（更早稳定版）

### Voice Studio 渠道

- 阿里云伶鹊第三个 TTS Provider：Base URL 只填平台原点，确定性映射到唯一 `/v1/tts/synthesize`，Bearer 认证；带路径的 Base URL 拒绝。
- 默认模型 `cosyvoice-v3-flash`；请求固定 `format=mp3`、`sample_rate=24000`、`volume=50`、`rate=1.0`、`pitch=1.0`。
- 返回的音频 URL 会立即下载、限制大小、校验真实 MP3，写入 MediaStore 后再投递。
- 支持 `preset` 与 `style` 模式；风格指令来自自定义预设或按 `voice_request` 自动生成。

### 音色与克隆

- 音色使用平台音色 ID（UUID）：系统音色或控制台克隆音色均可；不内置固定列表。
- 克隆仍在 Voice Studio 控制台完成：PicoClaw 不上传参考音频，也不调用克隆 API；语音页在音色字段旁给出了说明。
- 无新增必填配置；API Key 仍只写入 `.security.yml`。

## 0.9.30（较早版本）

### 伴侣状态（可选）

- 助手情绪由关系事件驱动并按半衰期衰减（默认关闭）。
- 关系阶段：系统只写候选，owner 确认后生效；门控只收紧主动联系上限、静默阈值与话题冷却。
- 关系里程碑进入固定块，最多 3 条；模型/规则候选保持 pending，owner 复核后才 active。
- 无 Schema 变更；伴侣状态使用 `relationship_state` 内部键，只支持单 legacy 域。

### 知乎内容与工具

- 站内搜索、热榜与直答。
- 知识库列表/分页/RAG 检索/单文件上传。
- PDF 解析与 PPTX 生成，支持任务状态恢复。
- 五个工具复用 `tools.web.zhihu_search.access_secret`，没有独立密钥；知识库与小工具仅私聊，公共内容工具可用于私聊/群聊/公开渠道。

### 工具聊天范围

- 每个工具卡片有私聊/群聊两个独立开关，`enabled` 由两者推导。
- 除硬件工具（`i2c`/`spi`/`serial`）外全部默认开启。
- `exec`、`run_program`、`find_skills`、`install_skill`、MCP/discovery、`zhihu_knowledge`、`zhihu_tools` 强制仅私聊。

## 0.9.21（上一稳定版）

### 界面与工具

- 后台配置页新增 Agent 全局温度设置（`agents.defaults.temperature`，0–2，留空用 Provider 默认）。
- `memory` 工具 `search` 支持 `limit`（1–50，默认 20，越界钳制）。

### 工程

- 全仓 `gofmt` 格式化（无行为变更）与 0.9.20 QQ 部署验证记录（10 小时零 4004/9005）。

## 0.9.20（上一稳定版）

### QQ 渠道

- 传输层替换为 GoQQBot v0.3.0：内置 access-token 刷新与 WebSocket 重连，修复平台约 30 分钟会话超时后反复 `4004 Authentication fail` 掉线。
- 消息、语音、ASR、按钮、webhook 与 cron 行为不变；botgo 仅保留 `dto`/`options` 纯类型依赖。

## 0.9.16（上一稳定版）

### 记忆

- `memory` 工具的 `search` 现在装配查询向量并与提示词检索共享 LRU 缓存；失败自动退回词面/时间通道。
- persona 按记忆域隔离（`personas.domain_id`，required 修复列，需显式迁移；域优先并回退 `legacy_unassigned` 全局默认）。
- 文档补充语义检索规模边界（默认关闭；开启后为全向量扫描）。

## 0.9.15（上一稳定版）

### 记忆：多域路由（可选开启）

- `memory.domain_routes` 将渠道（可指定单个会话）映射到记忆域；路由贯通抽取、`memory` 工具、检索、关系状态与主动联系。域由 owner 通过 `POST /api/memory/domains` 创建。persona 仍按聊天绑定；未映射会话留在隔离的 legacy 域。

### 记忆：模型抽取（可选开启）

- `memory.llm_extraction_enabled` + `memory.extract_model`：由模型生成结构化记忆候选，失败自动降级规则抽取。候选沿用同一套治理（去重、证据、来源事件、审核）；层白名单与数值裁剪不变。

### 记忆：主动联系（可选开启）

- `memory.proactive_recall_enabled`：承诺到期、计划候选、语气问候（来自抽取）与静默问候（`proactive_silence_hours`，默认 72）四类触发器。每轮 heartbeat 最多注入一条，共享每日上限（默认 3）与话题冷却（默认 3 天）；群聊/公开渠道跳过；投递状态 fail-closed。

### 记忆：语义检索（可选开启）

- `memory.semantic_retrieval_enabled` + `memory.embedding_model`：新增第六检索通道，对本地向量（`entry_embeddings`）做余弦召回；SQL 权限过滤、内容哈希新鲜度、模型隔离、查询向量 LRU 缓存与词面自动降级。旧 v4 库需显式 `picoclaw memory migrate` 创建可选表；迁移页通过 `optional_migrations` 提示待创建对象，可选迁移不阻塞启动。

## 0.9.6（上一稳定版）

### 搜索

- 新增知乎全网搜索 Provider `tools.web.zhihu_search`：`GET https://developer.zhihu.com/api/v1/content/global_search`，使用 Access Secret 与 `X-Request-Timestamp`；`range` 映射 `publish_time` 过滤；只参与 `web_search`，不参与 `send_image`，默认关闭。
- 后台网页搜索新增 Zhihu Search 卡片与五语言文案；`auto` 顺序为 DeepSeek → Tavily → SerpAPI → 知乎。

### 执行安全与 workspace

- workspace 内恢复完整文件管理：`rm -r/-f`、链式 `rm -rf` 与 `chmod NNN` 不再被全局拒绝；root wipe、磁盘、提权、进程、包管理、容器、外发与命令替换仍被拦截。
- 边界检查展开 `~`/`$HOME`/`$PWD`，拒绝裸 `/` 与裸 `..`，校验 `cd`/`pushd`/`popd` 与 `-C` 目录参数，并先解析符号链接。
- 保护 `workspace/memory` 与自定义 `memory.db_path` 目录：允许 `sqlite3` 修改，拒绝 rm/mv/truncate/覆盖写/`find -delete`/`rsync`/内嵌 `sh -c`/Python `rmtree` 等删除或替换；父目录与 workspace 根同样受保护。

### Web 对话

- 停止生成按钮在思考、工具调用与工具反馈期间保持可见；只有普通/最终出站消息才结束 typing，前端不再因中途消息清除 `isTyping`。

### 兼容

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无迁移。
- 旧 `config.json` 继续加载；知乎 Provider 为可选字段且默认关闭。
- 0.9.5 的私聊脚本、严格隔离、`allow_network=true`、直接 SQLite 维护与 `run_program` 保持不变。

## 0.9.5（已发布）

### 执行安全

- 脚本只允许私聊：Pico Web、Telegram 私聊、QQ C2C 等默认启用；群聊和公开频道永久拒绝。
- cron 命令任务继承 `payload.chat_type`；群聊/公开及缺少 `chat_type` 的旧任务失败关闭。
- `tools.exec.allow_network` 与 `tools.run_program.allow_network` 默认 `true`；网页搜索、图片搜索与语音不受影响；只有需要 `--unshare-net` 的脚本才设为 `false`。
- `tools.exec.isolation=preferred|required|off` 提供严格 bwrap profile：`PICOCLAW_HOME` 只读、workspace 可写、`sessions/` 只读，并增加 PID 隔离与 capability 限制。
- 路径 allowlist 默认按目录根匹配，`re:` 才启用正则；修复 symlink 新文件与 `file://` 检查。
- 审批 hook 重载失败后 fail-closed；审批后的 cwd 绑定实际执行目录。

### 脚本与 SQLite

- 默认 `memory/memory.db` 可由 private exec 直接维护；workspace 外路径需配置 `tools.exec.maintenance_paths`。
- 新增可选 `run_program`，使用 argv 数组执行 allowlist 程序，不经过 shell。
- 沿用现有 `.backup` / `VACUUM INTO` 与 `memory audit` / `recovery-status` 流程。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 旧配置继续加载；新增字段均为可选。
- 群聊脚本按设计停止；网络默认保持可用。

## 0.9.0（已发布）

### 运行时与依赖

- 最低工具链升级到 Go 1.27.4，直接依赖同步更新；保留 `stdjson` 与 `goolm` 构建标签，SQLite 使用纯 Go 驱动。
- 核心、Launcher、前端与文档站均使用 Go 1.27.4 重新构建和验证。

### 认证与渠道

- 移除 OAuth/Token 登录、凭据页、设备码流程与本地 token 存储；模型、语音和搜索 Provider 只使用 API Key。
- 移除 Copilot、Antigravity、Codex OAuth、Claude OAuth 与 Matrix/mautrix 运行时。旧 `matrix` 配置字段仍可加载，但通道不再注册。

### QQ 路由与定时任务

- QQ 发送、媒体、输入状态、撤回与结构化消息统一使用裸 `group_openid`；会话作用域的 `group:` / `direct:` 前缀在发送前剥离。
- 入站日志新增 `group_openid`；缺少该字段并回退旧 `group_id` 时记录告警。
- 定时任务保存裸 Chat ID 与 `payload.chat_type`，智能体回合保留群聊/私聊/频道语义。
- 远程渠道的 `message` 工具只能发送到当前会话。
- QQ 新增 `settings.allowed_groups`，校验入站消息、互动回调与群内 cron 创建；留空允许所有群。
- 新增 `/cron` 页面与 `/api/cron/jobs` API，可查看、创建、编辑、启停和删除 `<workspace>/cron/jobs.json` 中的任务；运行中的 gateway 自动重载。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- `allowed_groups` 为可选字段，留空保持原来的允许所有群行为；旧配置文件继续加载。
- OAuth 凭据不会迁移为 API Key；Matrix 用户需要迁移到其他受支持渠道。
- 旧定时任务继续运行；缺少 `chat_type` 时按原行为执行。已被转成小写的 OpenID 无法恢复大小写，需要重新创建任务。

## 0.8.21（上一稳定版）

### 语音投递

- **Telegram 原生语音气泡**：`send_tts` 的 MP3 通过 `SendVoice` 上传，显示为原生语音气泡；不做音频转码。
- **语音来源标记**：`tool:send_tts` 的出站媒体标记为 `voice`；普通音乐和转发音频仍走 `SendAudio`。
- **企业微信降级**：企业微信语音消息只接受 AMR（2 MB、60 秒）；MP3 继续作为文件附件，不做隐式转码。

### Telegram 富消息

- 新增 `use_rich_messages` 渠道配置和后台开关，默认关闭。
- 最终回复使用 Bot API `sendRichMessage`，流式使用 `sendRichMessageDraft`；失败自动回退普通消息。
- 已核对 Bot API 10.5；当前 telego 支持到 10.1，因此接入 Rich Messages；10.2–10.5 的 Ephemeral Messages、Widgets、TON 与 `setMySettings` 未启用。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 新字段可选，旧配置文件继续加载。
- 修改渠道设置后重启 gateway 或 launcher。

## 0.8.20（上一稳定版）

### Agent 工具

- **`send_image`**：识别明确的图片/表情包请求，搜索 Tavily 或 SerpAPI，最多并发下载 5 张候选，并把第一张可用图片作为回复发送；缓存为 `<workspace>/media/send-image-*`。
- **`search_files`**：不经过 shell 的 glob 路径匹配与 grep 内容搜索，遵守 workspace 限制，跳过二进制文件、符号链接和常见依赖/构建目录。
- **`download_file`**：把公开 http(s) URL 保存到 workspace，带 SSRF、重定向、大小和覆盖保护。
- **`question`**：所有渠道发送编号纯文本，下一条匹配回复映射回所选选项；待回答问题 15 分钟后过期。
- **`todo`**：会话级任务清单，支持四种状态，最多一个 `in_progress`；仅存在于内存，不进入长期记忆。

### 搜索 Provider

- Sogou 从 `web_search` 与 `send_image` 运行时移除，原因是反爬风控会拦截频繁调用；`tools.web.sogou` 仅为旧配置兼容保留，加载后忽略。
- SerpAPI 同时支持 Google 网页搜索与 Google Images；Tavily、SerpAPI Key 由网页搜索和图片搜索共用，不再有图片专用 Key。
- 不接入 Bing Image Search。
- `web_search` 自动顺序为 DeepSeek Search → Tavily → SerpAPI；`send_image` 在 Tavily / SerpAPI 间随机选择并失败回退。

### 工具库

- `search_files`、`download_file`、`question`、`todo`、`send_image` 均有后台工具库卡片和独立开关。
- 没有可用搜索 Provider 时，`web_search` 不注册，卡片显示 `requires_search_provider`。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 旧配置文件继续加载；废弃的 Sogou 设置会被忽略。
- 修改搜索 Provider 后需重启 gateway 或 launcher。

## 0.8.11（上一稳定版）

### Web 控制台稳定性

- **日志页限长**：只保留最近 2000 行，Gateway run 切换时同样限长，长时间停留不再无限增长数组和 DOM。
- **后台降载**：日志行 memo，未变化行跳过 ANSI 解析；页面隐藏时轮询从 1 秒降到 2 秒。
- **流式降载**：思考块改为纯文本渲染，不再每帧解析 Markdown、rehype 和语法高亮；正文 Markdown 使用延迟值。

### 音频缓存

- TTS 音频改存 `<workspace>/media`，不再写系统临时目录，随 workspace 一起备份和迁移。
- 语音页新增「清理音频缓存」，后端对应 `POST /api/voice/cache/clean`；只删除超过 1 分钟的 `tts-*.mp3`，不碰其他媒体、目录或符号链接。

### 微信音频修正

- iLink `voice_item` 只接受 SILK；MP3 `VoiceItem` 接口返回成功但微信客户端不显示，10.8 秒短语音与 83.5 秒长语音均复现。
- PicoClaw 改为把 TTS MP3 作为文件附件发送，不再伪装成原生语音条；SILK 语音条需要编码器与 60 秒分段，暂未实现。
- 0.8.10 的“微信原生语音发送”表述按此修正；QQ MP3 语音条不受影响。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 0.8.10 的语音与记忆功能保持不变；回滚到 0.8.10 不需要删除配置字段。

## 0.8.10（上一稳定版）

### 语音交互

- **按意图语音回复**：“讲个笑话”“唱个歌”“用语音回复”“tell me a joke”“sing a song”等明确请求会调用 `send_tts`；语音就是整条回复，不再重复文字。否定表达优先。
- **自定义或自动来源**：MiMo 设计模式使用 `voice_design_mode`，Qwen 风格模式使用 `instruction_mode`。`custom` 固定使用后台预设并拒绝空预设；`auto` 根据 `voice_request` 生成一句话。
- **快速生成**：文本模型 5 秒超时、96 输出 token、低温度，支持时关闭思考；失败时回退原始请求。
- **官方音色**：MiMo/Qwen 默认音色改为可搜索的官方预置列表，同时保留自定义值。

### 对话与渠道

- **停止生成**：对话页发送 `message.stop`，Pico 转换为静默 `/stop` 中止当前回合，不产生 `/stop` 用户消息或停止确认文字。
- **QQ 入站语音**：群聊与 C2C 只使用平台 `asr_refer_text`；缺失时回复“没听清，再说一遍”，不下载 SILK/WAV，也不运行本地 ASR。
- **微信出站语音**：使用 iLink 原生 `VoiceItem` 发送 MP3，`encode_type=7`，不再作为普通文件附件。

### 后台与本地化

- 工具页新增 `send_tts` 状态；语音页新增配置检测和重启 Gateway 按钮。
- Voice 与 Memory 页面补齐英文、简体中文、巴西葡萄牙语、孟加拉语和捷克语，包含默认模式选项与导航入口。
- AGENTS.md 增加本地化硬性要求：所有用户可见文案必须走 i18n，新增键必须覆盖 5 个 locale，占位符保持一致。

### 升级

- 主库 Schema 仍为 v4，配置 Schema 仍为 v3，无数据库迁移。
- 新字段均可选；缺少 `voice_design_mode` / `instruction_mode` 时按 `custom` 兼容。
- 回滚到 0.8.0 前需移除新字段，否则旧二进制会因严格未知字段校验拒绝加载。

## 0.8.0（上一稳定版）

### 语音合成

- **全局语音页**：独立 MiMo 与 Qwen-Audio-TTS 配置档案，Base URL、模型、音色可编辑，API Key 只写保存，并统一管理音频缓存。
- **MiMo 三种模式**：预置音色、自然语言风格指令、文本音色设计，支持设计文本自动优化。
- **独立 Qwen-Audio-TTS**：原生非流式 `SpeechSynthesizer` Endpoint，公共 `/compatible-mode/v1` Base 固定映射，立即下载并校验 MP3。
- **渠道级授权**：所有渠道默认关闭语音，QQ 也需手动开启；不支持音频的渠道保持禁用。
- **QQ MP3**：纯 Go CBR/VBR 时长解析，不超过 60 秒发送语音条，超长降级文件。
- **缓存清理**：复用 MediaStore TTL，并清理过期未注册的 TTS MP3。

### 工具与搜索

- 新增 DeepSeek 搜索渠道。
- 网页搜索收敛为 Tavily、搜狗与 DeepSeek；旧配置字段保留，保证历史 `config.json` 仍可加载。

### 升级

- 主库 Schema 不变（v4），配置无需迁移（schema v3）。
- 旧 `voice.tts_model_name` 与 `model_list` TTS 配置继续可用。
- 全局和所有渠道默认关闭语音。

## 0.7.30（上一稳定版）

### QQ 群聊与单聊

- **群全量消息**：`receive_all_group_messages` 可选开启 `GROUP_MESSAGE_CREATE`，遵循 `group_trigger`，并与 @ 消息共用去重；群路由使用官方 `group_openid` / `member_openid`。
- **消息操作**：群聊/C2C 撤回；支持键盘、引用、Markdown 模板、Ark 与 Embed 的结构化发送。
- **互动**：按钮与快捷菜单的 `INTERACTION_CREATE` 使用 `PUT /interactions/{id}` 回应；消息反馈只写审计。
- **生命周期事件**：可选通知机器人入退群、成员变化、入群申请、好友与 C2C 接收开关；通知不进入记忆抽取。
- **Webhook**：`transport=webhook`，支持 `op=13` 验证、`X-Bot-Appid` 与 Ed25519 签名校验；WebSocket 仍为默认。

### 文档

- 新增中英双语文档站 [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/)，移除葡萄牙语。
- 首页与当前版本页面同步更新；Launcher 文档链接指向新站。

### 升级

- 主库 Schema 不变（v4），配置无需迁移（schema v3）；新增 QQ 配置全部可选，默认保持原行为。

## 0.7.26

### 一次性修复向导

- **数据库修复 → 一次性升级向导**，处理 0.7.20 → 0.7.25 常见的 `default_domain_missing`、`entries_without_domain` 与历史 `cancelled_cleanup_jobs`。
- 修改前只读预览 Schema、默认域、孤儿条目、历史清理任务和所有剩余阻塞项。
- 执行前要求 owner 显式确认（`confirm=true`）。
- 强制对 `memory.db` 与 `forget-ledger.db` 执行 `VACUUM INTO` 备份；备份失败即停止。
- 需要时执行 v3 → v4，并只恢复已知的 `legacy_unassigned` 默认域，不猜 owner。
- 把 `cancelled`、`blocked`、`failed` 清理任务结案为 `legacy_closed`，审计 operation 为 `legacy_cleanup_close`，reason code 为 `legacy_cleanup_unverified`。报告保留 `residual_risk`，不宣称副本已验证删除。
- 存在 pending/running cleanup、pending/blocked ledger intent、不支持的 Schema 或账本不可用时拒绝完成。
- 重新计算恢复门禁，并返回 `restart_required=true`。

### 运行时与界面修复

- `/memory` 展示向导步骤、阻塞原因、备份路径、历史结案数量和残余风险，并提示重启 gateway/launcher。
- `runRecoveryPreflight` 不再关闭 `OpenForWorkspace` 返回的进程级缓存 Store，修复预检后 `sql: database is closed`。
- 设置保存不再回传只读字段 `available_channels`，修复 `json: unknown field "available_channels"`。保存后仍需 `/reload` 或重启，因为 `gateway.hot_reload` 默认关闭。
- 新增 `GET /api/memory/upgrade/preview` 与 `POST /api/memory/upgrade/apply`。
- 任务状态新增 `legacy_closed`；恢复状态显示历史结案数，但不把它当作阻塞。

## 0.7.25

- **恢复门禁**：未决 intent、未完成清理、缺默认域或账本不可用时，长期记忆故障关闭；普通聊天可在无记忆状态下运行。
- **账本回执**：按 `backend + locator_key` 记录 `forget_receipts`，状态包括 `removed/verified_absent/unavailable/outcome_unknown`；缺回执或 `removed=0` 不算完成。
- **Replay 门禁**：manifest v2 保存 domain 与 `expected_revision`；blocked、unsupported、unapproved intent 不执行。
- **任务重排**：`memory requeue-job` 为 blocked/failed/cancelled 任务创建 successor，并把旧行标记 `superseded`。
- **Realm 与导入隔离**：群聊/公开会话只接受 `realm=real`；HTTP 导入返回 `410`，CLI 导入默认 private/pending/legacy。
- **来源事件**：入站抽取和 `memory` 工具由宿主生成 `origin_event_id`，保留多个 sources。
- **清理与运行时**：修复 Seahorse race、渠道停止死锁，转义 LIKE，真实赋值 `FixedUsage`，补全 egress 检查。

## 0.7.20

- 强制执行 Correct 墓碑检查；`Update` 不能改正文、生命周期状态或直接提升 pinned。
- 模型治理改为 owner-only，写入 DTO 严格校验，补齐 actor/request/reason 审计。
- Seahorse 会话隔离与逐条消息清理。
- egress 覆盖 `/btw`、摘要与子代理循环。
- 来源根证据与 `LIMIT` 前的 TTL/layer 过滤。

## 0.7.10

- 在 prompt 与工具路径执行 chat-kind 约束。
- `Store.Add` 层拒绝秘密内容。
- 账本备份与 `ledger-verify`。
- 单 Provider egress 修复。
- `Correct`、摘要与清理一致性修复。

## 0.7.4

- 恢复已废弃的 `private_channels` 字段，确保 0.7.2 配置仍可加载，并修复 0.7.3 启动阻塞。

## 0.7.3

- 私密渠道可见性改为排除制：`private_channel_exclusions`。
- 群聊/公开会话跳过自动抽取。

## 0.7.2

- 显式 v3 → v4 迁移；v3 或缺对象的 v4 库故障关闭。
- v1/v2 库必须先用 0.6.x 构建升级。

## 0.7.1

- 为 fallback 与流式调用增加初始 egress 门禁。
- JSONL 遗忘清理与治理 dashboard。

## 0.7.0

- 记忆 Schema v4：归属域、actor binding、处理授权、独立遗忘账本、来源事件、摘要证据、承诺/回忆与持久任务。

更早版本见 [GitHub Releases](https://github.com/wenyinos/picoclaw/releases)。
