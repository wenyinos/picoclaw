---
id: intro
title: 简介
sidebar_label: 简介
slug: /
---

# PicoClaw：会记住事情的私人 AI 助手

PicoClaw 是用 Go 编写的自托管私人 AI 助手。它可以运行在笔记本、家庭服务器或小板上，接入你常用的聊天应用，执行工具，并维护一个属于你的 workspace。

本站文档对应 **`wenyinos/picoclaw` fork** 的 **1.3.5** 版本。上游项目为
[`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)。本 fork 的 0.7–1.3.5
版本号属于独立发布线，与上游 tag 不对应；上游最新 release 为 v0.3.1。

`dsh-im` 指 DeepSeek Harness（DSH）的 IM 接入插件，是外部项目。1.0.0 以其
5.13.0 的渠道能力面作为对齐目标；dsh-im 不是 PicoClaw 的运行时依赖。

## 这个分支的重点

0.7–1.3.5 系列把记忆 V4 基础变成受治理、故障关闭的记忆系统，并补齐 dsh-im 的
IM 能力面：

| 领域 | 能力 |
| --- | --- |
| 🧠 **长期记忆** | SQLite 是唯一运行时来源。Schema v4 提供归属域、复核队列和版本化人设。 |
| 🔐 **遗忘** | 删除前先把义务写入独立 HMAC 账本；备份/恢复与重放都是显式操作。 |
| 🛡️ **外发控制** | 每次真实 Provider 调用（主调用、fallback、重试、流式、`/btw`、子代理、摘要）都可按 `allowed_chat_recipients` 检查。 |
| 🚦 **恢复门禁** | 未决 intent 或未完成清理会让记忆故障关闭，而不是返回旧状态。 |
| 🧾 **清理回执** | JSONL 与 Seahorse 清理按 locator 报告结果；缺回执不视为成功。 |
| 🖥️ **陪伴控制台** | `/memory` 提供总览、搜索、复核、关系/人设编辑、设置、数据库维护以及 0.7.26 升级向导。 |
| 📦 **可迁移 workspace** | 相对路径、成对迁移 `memory.db` + `forget-ledger.db`，不写入机器相关绝对路径。 |
| 💾 **备份与迁移** | 经过校验的记忆/整机归档，排队还原、回滚副本与恢复后健康检查。 |

## 1.3.5 新特性

1.3.5 完成 Phase 1–6，覆盖 Provider 流式/缓存、多模态工具、记忆治理、运维可观测性、Pico Web、主动关怀与路由（主库 Schema **v4**、配置 Schema **v3**，无需迁移，旧 `config.json` 可直接加载，**0 新增依赖**）。

- **Provider 与多模态** — Anthropic 原生流式与提示词缓存、Gemini cache token 统计、流式冷却持久化、非 UTF-8 `web_fetch` 解码、OOXML `read_office` 文档读取工具，以及 Whisper/OpenAI TTS 提供商。
- **记忆与治理** — 账本 HMAC 密钥轮换（`ledger_keys`）与跨备份 `origin_retractions` 同步、`/incognito` 临时无记忆会话、持久化 `MemoryUseManifest`、LLM 与确定性事件时间抽取、B 阶段主题建议/时间线、沟通偏好提案，以及已生效的 `summary_enabled` / `allow_tool_forwarding` 守卫。
- **运维、可观测性与 Pico Web** — `todo` 持久化、Cron `gronx`/时区校验与 `run_now`/运行历史、Outbox 指数退避与 `/outbox` 命令、独立 Token 用量账本与预算熔断、动态 `/ready` 与 Gateway SSE、更新器回滚、备份上传下载与导出筛选、MCP 动态刷新，以及 Pico Web 原生审批卡片、非图片上传与会话搜索/重命名/导出/分叉。
- **主动关怀与路由** — 勿扰时段、承诺提议、生日纪念日扫描、多目标私聊主动召回、`IdentityLinks` 与 `/whoami`、4 渠道 `MediaResultSender`、多模态路由修复及可选意图权重。

## 1.3.1 新特性

1.3.1 为 `send_image` 新增 DeepSeek 图片搜索与以图搜图，并把 QQ 原生、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书的入站引用消息统一接入 Agent Prompt（主库 Schema **v4**、配置 Schema **v3**，无需迁移，旧 `config.json` 可直接加载）。

- **DeepSeek 图片搜索 / 以图搜图**：`send_image` 通过现有 `tools.web.deepseek_search` 配置接入 `text_to_image` 与 `image_to_image`；新增 `image` 参数，支持公网 URL、`media://` 引用或 workspace 本地路径，本地图片以 Base64 提交。文本搜图支持 Tavily、SerpAPI 与 DeepSeek，以图搜图仅使用 DeepSeek。
- **统一引用消息上下文**：QQ 原生（群聊/C2C）、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书把一层引用快照附加到当前 turn；引用文字/作者进入 `<im_reply_to>` Prompt 块，引用图片下载并沿用现有图片限制，引用文件/语音/视频只保留类型和名称摘要。
- **命令安全**：引用内容不进入 `msg.Content`，不参与命令、审批、问题回答或批量输入判定。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持，见 `docs/design/im-reply-reference-followup.zh.md`。

## 1.3.0 新特性

1.3.0 完成 Wave 1（1.0–1.4）全部能力以及生图前润色提示词回发原渠道（主库 Schema **v4**、配置 Schema **v3**，无需迁移，旧 `config.json` 可直接加载）。

- **按渠道 DM 配对码**：新增可选字段 `dm_policy`（默认 `pairing`，可选 `allowlist` / `open`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`）。陌生私聊在渠道入口前置拦截并返回 5 语言引导文案，仅在 Dashboard 渠道页批准/拒绝/撤销（`PICOCLAW_HOME/state/pairing.json`，`0600`）。
- **命令作用域保护**：14 个高危/跨会话命令标为 `DirectOnly`，在群聊/公开会话 fail-closed 拦截（保留 `/status`、`/reasoning`）；Telegram 分作用域注册命令，飞书/QQ/钉钉/企微群聊菜单自动隐藏。
- **审批去盲批与原生按钮**：审批提示附带白名单脱敏参数摘要并使用 per-chat FIFO 队列；除 Discord 外新增 Telegram、飞书、QQ 原生批准/拒绝按钮（Pico Web 按钮拆至 Wave 3.4）。
- **群历史、企微隔离与并发收口**：6 渠道 + `whatsapp_native` 在群触发早退前旁路归档群历史（支持钉钉与多 Bot，撤掉 `weixin` 误声明），修复企微/企微应用实例隔离，并收口审计遗留 `C-2`、`C-4`、`G-4`、`G-5`、`G-10`。
- **图片解码与提示词回发**：引入 `golang.org/x/image v0.49.0` 打通静态 WebP/BMP 解码（BMP 发模型前强制转 JPEG，动画 WebP 自动回退）；`generate_image` 生成前先把润色后的提示词回复到原渠道。

## 1.2.7 新特性

1.2.7 新增 Agnes Image 2.5 Flash 图片渠道、生成前 LLM 提示词润色、独立图片缓存清理、TeleAI 短语音 ASR 与 MiMo ASR、代码审计整改与聊天列表虚拟化，并保留 1.2.6 媒体工具和 1.2.5 CLI 工具（主库 Schema v4、配置 Schema v3，无需迁移，旧 `config.json` 可直接加载）。

- **图片生成**：`generate_image` 支持 `teleai`（Xing-Image2.0）与 `agnes`（`agnes-image-2.5-flash`，同步 `POST https://apihub.agnes-ai.cn/v1/images/generations`，尺寸档位 `1K`–`4K`）切换；生成前由当前 Agent 文本模型润色提示词（识别并展开对象/人物/概念），失败回退原词。产物使用 `generate-image-*` 前缀，可在「工具 → 图片生成 → 图片缓存」手动清理。
- **语音识别**：`transcribe_audio` 使用 TeleAI 短语音 2202011（ffmpeg 解码 60 秒 PCM 切片，不需要公网媒体桥），也可切换到 MiMo ASR（`mimo-v2.5-asr`）；两者都在「语音 → 语音识别」卡片配置。
- **审计整改与前端**：pinned_core realm/layer 守卫、boundary supersede fail-closed、`/reload` fail-closed、`/health` PID 仅认证返回、配置/安全文件严格校验、Docker 非 root、CI 门禁、聊天列表虚拟化（`@tanstack/react-virtual`）与五语言文案补齐。

## 1.2.6 新特性

1.2.6 新增可选的图片生成与语音识别工具，并保留 1.2.5 的 CLI 工具和 1.2.0 的安全、并发、性能与工程质量基线（主库 Schema v4、配置 Schema v3，无需迁移，旧 `config.json` 可直接加载）。

- **图片生成**：`generate_image` 通过 TeleAI Xing-Image2.0 根据提示词生成 1–4 张图片，支持 7 种宽高比（`1:1`、`9:16`、`16:9`、`4:3`、`3:4`、`2:3`、`3:2`）与 4 档质量（`normal`、`highres`、`midres`、`lowres`）；结果经 SSRF 与真实图片校验后写入 `<workspace>/media/send-image-*`，通过 MediaStore 发送。
- **语音识别**：`transcribe_audio` 通过 TeleAI 短语音识别（2202011）转写公网音频 URL 或 workspace 内音频文件，支持热词（≤500）与标点/ITN 开关；本地音频由 `ffmpeg` 解码为 16 kHz/16 bit/单声道 PCM 后按 60 秒切片提交，不需要公网文件 URL。
- **默认值与配置**：两个工具默认禁用且仅私聊（`chat_scope.private=true`、`chat_scope.group=false`）。图片生成在「工具 → 图片生成」配置，语音识别在「语音 → 语音识别」卡片配置；活动 Provider 默认预填 TeleAI 且可修改。凭据保存在 `.security.yml`，GET 仅返回 `api_key_set` / `app_id_set`；未配置凭据时卡片显示 `requires_image_provider` / `requires_asr_provider`。
- **超时**：默认总超时 600 秒（60–1800）；图片轮询默认 3 秒。流式 ASR 暂未接线。

## 1.2.5 新特性

1.2.5 新增两个可选的本机 CLI 工具（默认禁用）：`bilibili`（`bili`，`uv tool install bilibili-cli`）与 `xiaohongshu`（`xhs`，`uv tool install xiaohongshu-cli`），卡片显示 `requires_bili_cli` / `requires_xhs_cli` 阻塞原因；群聊只读、私聊登录与写入、删除需 `confirm=true`、workspace 路径限制、二维码 PNG 登录后台轮询与 Cookie 登录写入 CLI 凭证文件。

## 1.1.7 新特性

1.1.7 新增 owner 审批的 Web 渠道 boundary 提案。模型只能从 `memory.boundary_proposal_channels`（默认 `["pico"]`）中配置的 Pico 类型 Web 聊天生成 `boundary_add` / `boundary_correct` 提案；提案以 pending 状态写入 `memory_change_plans`，不会进入提示词，必须在记忆后台由 owner 批准或拒绝。批准时重新校验 payload digest 与目标 `row_revision`；`supersedes_id` 指向 boundary 也走提案。IM 渠道、模型与 CLI 都不能批准。本次还修复 `CronService` 在 `Start` 后立即 `Stop` 时可能永久阻塞的竞态。主库 Schema v4、配置 Schema v3 不变，无需迁移。

## 1.1.6 新特性

1.1.6 修复配置与 Cron 的跨进程并发问题。配置写入使用独立 `config-write` 锁命名空间，锁目录位于配置文件同目录，因此 Gateway 运行时 Dashboard 与 CLI 也能正常保存配置；`LoadConfig` 获取共享读锁，`config.json`/`.security.yml` 先备份再原子 rename 覆盖，失败回滚。`CronService` 对 `<workspace>/cron/jobs.json` 的读改写通过 `<workspace>/cron/.locks` 跨进程锁在 Gateway、Dashboard 与 CLI 间串行化，持锁后重新加载磁盘最新状态再合并修改。主库 Schema v4、配置 Schema v3 不变，无需迁移。

## 1.1.5 新特性

1.1.5 是 2026-12 代码审查后的安全与可靠性整改版本。主库 Schema v4、配置 Schema v3 保持不变，旧 `config.json` 可直接加载。安全与恢复方面，本版本收紧了记忆备份/还原证明与故障关闭恢复，并加强了渠道认证（企业微信应用、MaixCam、MQTT、邮件、LINE）、Dashboard 首次设置令牌与服务端会话，以及更新器来源/摘要校验（不要求发布者签名）。运行与配置方面，补齐了图片/ASR/TTS 约束、配置原子写入和热重载。同时修复前端竞态、补全五语言文案，并加固了发布、Docker 与安装器。

## 1.1.3 新特性

1.1.3 增加经过校验的记忆备份与整机迁移。记忆备份先合并 WAL，再用
`VACUUM INTO` 生成 `memory.db` 与 `forget-ledger.db` 快照，写入后回读校验，
并按可配置数量轮转。整机归档额外包含配置、密钥、launcher 登录库、home 状态
与 workspace，用于跨机器迁移。

还原采用排队 + 启动前应用：记忆还原在打开 Store 前、整机还原在读取配置前执行。
仪表盘显示待还原详情、最近还原健康状态并支持取消，失败时保留 `pre-restore-*`
回滚副本。launcher、gateway 与 CLI 通过跨进程锁串行化操作。主库 Schema v4、
配置 Schema v3 不变。

## 1.1.2 新特性

1.1.2 删除 SILK 出站并恢复 MP3 投递。QQ 直接上传原始 `send_tts` MP3 作为
`file_type=3` 语音；微信作为完整文件附件发送。SILK 在生产不可用。go-silk 输出
在 QQ 无法播放（dsh-im/QQ SDK 参考路径使用 silk-wasm），iLink 会静默丢弃 bot
方向 `voice_item`。旧 SILK 配置字段保留但忽略。

## 1.1.1 新特性

1.1.1 短暂修复 QQ/微信 SILK 转换，已被 1.1.2 删除；主库 Schema v4、配置 Schema v3。
`send_tts` 的出站媒体类型是 `voice`，但 1.1.0 的转换条件只接受 `audio`，导致 MP3
被当作文件发送。现在两种类型都会转换，QQ 将 `voice` 归类为语音上传，微信生成
`voice_item` 且 `encode_type=6`。跳过原因会写入日志，并用服务端真实 22.968 秒
24kHz 单声道样本与微信上传/发送模拟测试验证。

## 1.1.0 新特性

1.1.0 补齐 IM 能力，同时保持主库 Schema v4、配置 Schema v3，旧配置可直接加载。

- **五语言机器人文案**：`agents.defaults.bot_language` 默认 `zh`，可选 `en`、`pt-BR`、`bn-IN`、`cs`；只影响固定命令、菜单、help、usage 与错误，模型自由回复不强制语言。
- **SILK 语音条（1.1.2 已删除）**：go-silk 路径在 QQ 无法播放，iLink 丢弃 bot 语音；1.1.2 恢复 MP3 投递。
- **出站可靠性**：最终回复与流式回复剥离工具调用原文；最终发送失败进入有界持久化 outbox。
- **渠道能力**：Telegram 支持分域白名单，飞书增加话题、命令面板与助手中心卡，钉钉支持 card/text 格式与卡片菜单，WhatsApp 处理 LID 自聊。此外支持每 bot 配置 `agent_id` 与 `alias`，并提供后台渠道连接测试。
- **Matrix E2EE 媒体**：保留 1.0.1 能力。

飞书、钉钉、WhatsApp 的 P1 行为由单元/协议测试覆盖，仍需真实租户验收；连接测试是凭证与连通性探测，不发送聊天消息。

## 1.0.1 补丁（保留）

1.0.1 新增 Matrix E2EE 加密媒体，同时保持主库 Schema v4、配置 Schema v3。
图片、文件、音频、视频在上传前使用 AES-256-CTR 加密，以 `file` 对象发送；
入站密文校验 SHA-256 后解密并写入 MediaStore；加密房间内的明文媒体会被拒绝。
设备验证、密钥备份/SSSS 与交叉签名 UI 仍未提供。

## 1.0.0：IM 能力（保留）

1.0.0 一次性补齐 dsh-im 的 IM 能力，同时保持主库 Schema v4、配置 Schema v3。旧配置可直接加载，新能力默认关闭。

- **新渠道**：企业微信应用（`wecom_app`）、邮件（`email`）、Matrix（`matrix`，含 goolm 文本 E2EE）、iMessage（`imessage`，所有平台，文本 + 图片/文件附件）。
- **群历史**：Telegram、Discord、Slack、飞书、QQ、WhatsApp 可选群归档，提供 `group_history` / `group_file` 工具；可选上下文注入是独立开关，默认关闭。
- **排队与恢复**：每渠道 `message_mode=steer|queue`；排队消息跨重启持久化，在途任务中断后只发送一次提示，不重放任务。
- **主动投递**：稳定 `bot_id + target_id`、带鉴权的 `/api/proactive/send`、控制台管理与 `/delivery` 会话同步。
- **审批**：`tools.approval` 为指定工具启用审批；Discord 显示批准/拒绝按钮，仅发起人可操作，失败回退文字。
- **上下文与图片**：每渠道来源块/提示词，以及入站图片大小、数量、模型副本限制。
- **平台能力**：飞书 live COT/卡片/线程/合并转发、钉钉 AI Card/媒体、QQ 原生菜单、Slack/Discord 流式、WhatsApp native 模式、微信额度队列，以及多实例控制台。

## 0.9.35 保留能力

- **证据门槛检索**：没有词面、锚点、时间或有效语义证据的条目不再仅凭 importance/recency 通过；无证据查询可以返回空，而不是伪造 top-k。
- **校准分数下限**：`semantic_min_similarity` 默认值调整为 `0.50`；`retrieval_min_score` 保持 `0.12`，短关键词查询使用更高的内部下限。`几天`、`多少天`、`7天` 等数量/时长查询走 temporal 画像，明确写出时长的条目优先。
- **分块片段与兜底权重**：语义命中返回最佳块片段并保留 entry ID；提示词注入标记 `layer/realm/chunk`。整条向量只作为无分块条目的兜底，权重低于块证据。
- **profile 与 realm 排序**：短英文 profile 不再因高重要度或 real 层优先压过主题记忆；fictional 交错从实际最高分 realm 开始。
- **记忆后台自明性**：数据库迁移与修复合并为「数据库维护」，各标签增加用途说明；保存需要重启的设置后，右上角显示「重启 Gateway」按钮。

## 0.9.32 保留能力

- **最大并行会话数**：后台配置页新增 `agents.defaults.max_parallel_turns`（1–8，默认 1）。`1` 为全串行；`2–8` 允许不同会话并行，同一会话的消息仍然串行。修改后需重启 Gateway。
- **手动语义索引**：记忆设置页「创建索引」按钮调用 `POST /api/memory/embeddings/backfill`，返回模型、已处理/剩余数量与分块数量。
- **缺表保护**：手动回填先检查 `entry_embeddings` 与 `entry_embedding_chunks`；任一表不存在时返回明确错误且不调用 Embedding API，迁移完成前按钮保持禁用。
- **Embedding 别名修复**：`memory.embedding_model` 支持 `model_list` 的 `model_name` 别名，并解析为真实 Provider 模型 ID 用于 `/embeddings` 请求与本地向量键。

## 0.9.31 保留能力

- **Voice Studio 渠道**：阿里云伶鹊作为第三个 TTS Provider。Base URL 只填平台原点，映射到唯一 `/v1/tts/synthesize`，使用 Bearer 认证；返回音频会立即下载并校验真实 MP3。
- **平台音色 ID**：音色 ID 来自 Voice Studio 控制台：系统音色或克隆音色均以 UUID 填入。PicoClaw 不内置固定列表，不上传参考音频，也不调用克隆 API。
- **预置与风格模式**：风格指令来自自定义预设或按 `voice_request` 自动生成；请求固定 MP3、24 kHz、volume 50、rate 1.0、pitch 1.0。记忆 Schema 仍为 v4，旧 `config.json` 可直接加载。

## 0.9.30 保留能力

- **伴侣状态（可选，默认关闭）**：助手情绪由关系事件驱动并按半衰期衰减；关系阶段由 owner 确认后生效；关系里程碑进入固定块。无 Schema 变更；`dependent_risk` 是保护模式，不是更高亲密度。
- **知乎内容与工具**：站内搜索、热榜、直答、知识库列表/检索/上传与 PDF/PPT 小工具；五个工具复用现有 `tools.web.zhihu_search.access_secret`，知识库与小工具仅私聊可用。
- **工具聊天范围**：每个工具卡片有私聊/群聊双开关；除硬件外全部默认开启，`skills`、MCP、`exec`、`run_program`、`zhihu_knowledge`、`zhihu_tools` 强制仅私聊。

## 0.9.21 保留能力

- **Agent 全局温度**：后台配置页新增 `agents.defaults.temperature`（0–2，留空使用 Provider 默认值），作用于所有 agent 模型调用。
- **`memory` search 的 `limit`**：工具支持 `limit`（1–50，默认 20，越界钳制）。

## 0.9.20 保留能力

- **QQ 稳定重连**：GoQQBot v0.3.0 传输层负责 access-token 刷新与 WebSocket 重连；部署验证的 10 小时窗口内 4004/9005 错误为零。

## 0.9.16 保留能力

- **memory 工具语义检索**：工具 `search` 装配查询向量并与提示词检索共享 LRU 缓存，失败退回词面通道。
- **persona 按域隔离**：`personas.domain_id`（required 修复列，需显式迁移）让每个记忆域保有独立 active persona，并回退 legacy 全局默认。

## 0.9.15 保留能力

- **模型记忆抽取（可选）**：`llm_extraction_enabled` + `extract_model`：由模型生成结构化记忆候选，失败自动降级规则抽取。候选沿用受治理写入路径：层白名单、分数裁剪、按需进入审核队列，并在 `sources` 记录 `extraction_model`/`prompt_version` 溯源。
- **主动联系（可选）**：`proactive_recall_enabled`：承诺到期、计划记忆、抽取标记的语气问候与静默问候（`proactive_silence_hours`，默认 72 小时）四类触发器；每轮 heartbeat 最多一条，共享每日上限与话题冷却，群聊/公开渠道跳过，投递状态 fail-closed。
- **语义检索（可选）**：`semantic_retrieval_enabled` + `embedding_model`：新增第六检索通道，对本地向量（`entry_embeddings`）做余弦召回；SQL 权限过滤、内容哈希新鲜度、模型隔离与查询向量 LRU 缓存，失败自动退回词面通道。旧 v4 库需执行可选 `picoclaw memory migrate`（记忆设置页也提供内联按钮）。
- **记忆域（可选）**：`domain_routes` 把渠道（可指定单个会话）映射到记忆域，让不同关系各自保有独立记忆；未映射会话留在隔离的 legacy 域。persona 自 0.9.16 起按域隔离，域内没有 active persona 时回退 legacy 全局默认。
- **保留能力**：0.9.6 的知乎搜索与 workspace/memory 文件策略、0.9.5 的私聊执行策略与严格 bwrap 隔离、0.9.0 的 Go 1.27.4 运行时、API Key 认证、QQ 路由、`/cron` 页面、V4 记忆、语音/Telegram 投递与统一搜索继续可用。

0.7.26 的一次性数据库修复向导仍然可用。历史版本变更见[更新日志](./changelog.md)。

## 核心能力

- **聊天通道**：Telegram、Discord、Slack、飞书/Lark、企业微信、微信、QQ、钉钉、LINE、IRC、MQTT、VK、DeltaChat、WhatsApp（bridge 或原生）以及 Pico WebSocket UI。
- **模型 Provider**：40 个 Provider ID，支持 OpenAI 兼容端点、Anthropic、Gemini、Bedrock、Azure、本地运行时与 fallback 链。
- **工具**：文件、Shell、网页搜索/抓取、消息、媒体、MCP、Skills、Cron、Heartbeat、Hooks 与异步子代理。
- **语音**：MiMo、Qwen-Audio-TTS 与 Voice Studio Provider、基于意图的语音回复、自定义/自动来源、MP3 输出、渠道级手动开启和音频缓存自动清理。
- **入口**：CLI（`onboard`、`agent`、`gateway`）、桌面 launcher、Docker 与 Android/Termux。

## 当前需注意的边界

- Launcher 默认监听回环地址；首次设置需要 `$PICOCLAW_HOME/launcher-setup-token` 或 `PICOCLAW_LAUNCHER_SETUP_TOKEN` 提供的一次性令牌。
- Docker Compose 从本仓库构建本地 `picoclaw-local:*` 镜像，不拉取上游镜像；更新时用 `docker compose ... build` 或 `up --build` 重建。
- 官方更新校验匹配的 SHA-256 校验和，Dashboard 只对固定目标 `picoclaw-launcher` 执行 `stable`/`nightly` 更新。当前不包含发布者签名校验。
- 语音 TTS 校验完整 MP3 结构、脱敏 Provider 错误，并默认拒绝私有音频 URL 目的地（需显式配置）；手动与后台清理只删除超过 1 分钟的普通 `tts-*.mp3` 文件。
- 图片输入拒绝未知/不支持的格式与超限像素头，不回退原图。LINE 出站仅支持文本；Email 要求认证且对齐的邮件头；MQTT 始终校验 TLS。
- 文档站构建要求 Node.js >=22。

## 从这里开始

- [快速开始](./getting-started.md)：安装并运行 PicoClaw。
- [长期记忆](/docs/memory)：记忆模型与配置。
- [记忆运维](/docs/memory-operations)：遗忘、恢复与 0.7.26 升级向导。
- [Schema v4 与迁移](/docs/memory-schema-v4)：显式数据库迁移。
- [聊天通道](./channels/index.md)：接入聊天应用。
- [Provider](./providers/index.md)：配置模型。

## 项目链接

- GitHub：[`wenyinos/picoclaw`](https://github.com/wenyinos/picoclaw)
- Issues：[`wenyinos/picoclaw/issues`](https://github.com/wenyinos/picoclaw/issues)
- 上游：[`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)

记忆系统会在本地保存个人数据。请保护 workspace 与备份，不要把 launcher 暴露到不可信网络。
