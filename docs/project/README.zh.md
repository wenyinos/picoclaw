<p align="center">
  <img src="../assets/logo.webp" alt="PicoClaw" width="360">
</p>

<p align="center">
  <strong>用 Go 编写的超轻量个人 AI 助手。</strong><br>
  长期记忆、面向陪伴场景的控制台，以及一个可以整体复制迁移的 workspace。
</p>

<p align="center">
  <a href="https://github.com/wenyinos/picoclaw/blob/main/README.md">English</a> ·
  <a href="https://wenyinos.github.io/picoclaw/">在线文档</a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8?style=flat&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/github/v/release/wenyinos/picoclaw?label=Version&color=blue" alt="版本">
  <img src="https://img.shields.io/badge/Arch-x86__64%20%7C%20ARM64%20%7C%20RISC--V%20%7C%20LoongArch-blue" alt="架构">
  <img src="https://img.shields.io/badge/License-MIT-green" alt="许可证">
</p>

---

> **Fork 声明：** 本仓库是 [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)
> 的 `wenyinos/picoclaw` fork。Fork 创建于 2026 年 9 月，基线是上游 `main` 分支，
> 当时上游最新 tag 为 v0.3.1。本仓库的版本号（0.7 到 1.3.5）属于 fork 自己的发布线，
> 与上游 tag 不对应。Fork 保留上游 Go module 路径（`github.com/sipeed/picoclaw`）
> 以兼容既有 import，因此不支持 `go install github.com/wenyinos/picoclaw/...@<版本>`；
> 请使用 release 二进制，或在仓库内执行 `make build`。

## 一个会记住你的个人助手

PicoClaw 是一个可以运行在笔记本、家庭服务器或十美元开发板上的自托管 AI 助手。它接入你现有的聊天应用和模型服务，能执行工具，并把数据保存在你自己的 workspace 里。

**1.3.5 是当前稳定版本。** 本版本基于 `v1.3.1`（`81d9795b`）完整交付 **Phase 1 → Phase 6** 全部 14 个子项（提交 `957b6645`）：Anthropic 原生流式与路由统一（决策 1B，`alibaba-coding-anthropic` 默认 `DisablePromptCache: true`）、Gemini `CachedContentTokenCount`、流式冷却持久化、`web_fetch` 非 UTF-8 解码、零依赖 OOXML `read_office` 工具、Whisper ASR 与 OpenAI TTS（默认 MP3）；Seahorse 配置透传与异步 `sessionKey` 修复、Evolution `resourcelock` 清理、`/incognito` 无痕会话模式、零迁移多域 `relationship_state` 与 `capsule`、`forget-ledger.db` 多密钥轮换（`ledger_keys`）与来源撤回（`origin_retractions`）；完整持久 `MemoryUseManifest`、LLM/确定性事件时间抽取、B 段自动主题聚类建议与共同经历时间线、`summary_enabled` 外部摘要与 `allow_tool_forwarding` 防泄露守卫（决策 2A）；Cron `gronx`/IANA 时区校验/`RunJobNow`/20 条环形历史、持久化 `TodoTool`、Outbox `resourcelock`/退避重放/`/outbox`、4 渠道 `MediaResultSender`、统一 `IdentityLinks` 与 `/whoami`、共享校验/探测下沉与无头运维 CLI；独立 `token-usage.db`（`0600`）覆盖 15 处 LLM 调用点与预算熔断、Gateway 认证 SSE 与 Launcher 代理/观测页、Updater 回滚（严守 S-4，修复 X-7）、备份归档下载/上传与 `/api/memory/export` 筛选、动态 `/ready`、`POST /api/gateway/reload`、`bwrap` 隔离状态、MCP `ToolListChangedHandler` 动态刷新与 `.artifacts/mcp/` TTL 清理、Pico Web 非图片附件/会话管理/原生审批按钮；勿扰时段、承诺提议/查询、纪念日年度扫描、多目标私聊主动关怀、沟通偏好提案审批、纯图与引用图片路由修复（`HasReplyMedia`）及可选情感/复杂意图路由。主库 Schema 保持 **v4**，配置 Schema 保持 **v3**，无迁移、0 新增依赖。升级说明见 [1.3.5 发布说明](../releases/v1.3.5.md)、[1.3.1 发布说明](../releases/v1.3.1.md)、[1.3.0 发布说明](../releases/v1.3.0.md)、[1.2.7 发布说明](../releases/v1.2.7.md) 及更早版本发布说明。

### 版本进度

本表只记录本 fork 的独立版本线。上游 `sipeed/picoclaw` 有自己的 tag 与发布说明；
上游最新 release 为 v0.3.1。

| 版本 | 状态 | 主要内容 |
|---|---|---|
| 1.3.5 | 当前稳定版 | 完整交付 Phase 1–6（`957b6645`）：Anthropic 原生流式/路由（1B）、冷却持久化、`web_fetch` 非 UTF-8、`read_office`、Whisper/OpenAI TTS；Seahorse/Evolution 隔离、`/incognito`、零迁移多域 `relationship_state`/`capsule`、`forget-ledger.db` 多密钥轮换与来源撤回；持久 `MemoryUseManifest`、事件时间抽取、主题建议/时间线、`summary_enabled`/`allow_tool_forwarding`（2A）；Cron 校验/历史/`RunJobNow`、持久化 `TodoTool`、Outbox 重放/`MediaResultSender`、`IdentityLinks`/`/whoami`、无头运维 CLI；`token-usage.db` + Gateway SSE、Updater 回滚（S-4，修复 X-7）、备份下载/上传、MCP 动态刷新、Pico Web 深化与原生审批按钮；勿扰时段、承诺/纪念日、偏好提案审批、媒体路由与情感意图路由。Schema v4/v3 不变、0 新依赖 |
| 1.3.1 | 上一稳定版 | `send_image` 接入 DeepSeek 图片搜索与以图搜图（`image` 支持 URL、`media://` 或 workspace 路径，本地 Base64，DeepSeek `text_to_image`/`image_to_image`）；QQ 原生、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书统一引用消息，图片下载、文件/语音/视频仅摘要；Schema/配置不变、无新依赖 |
| 1.3.0 | 上一稳定版 | 按渠道 DM 配对码（`dm_policy` 默认 `pairing`）、14 个 `DirectOnly` 命令作用域与群菜单隐藏、脱敏审批摘要 + Telegram/飞书/QQ 原生按钮、群历史早退归档/钉钉与多 Bot/企微隔离 + 审计修复（C-2/C-4/G-4/G-5/G-10）、WebP/BMP 解码（`golang.org/x/image v0.49.0`）、生图润色提示词先回发原渠道 |
| 1.2.7 | 上一稳定版 | Agnes Image 2.5 Flash 图片渠道（`apihub.agnes-ai.cn`，与 TeleAI 切换）、`generate_image` 提示词 LLM 润色、独立 `generate-image-*` 图片缓存与手动清理、TeleAI 短语音 ASR + MiMo ASR、代码审计整改、聊天列表虚拟化（`@tanstack/react-virtual`）、五语言文案与文档/站点同步 |
| 1.2.6 | 上一稳定版 | 可选 `generate_image`（TeleAI Xing-Image2.0）与 `transcribe_audio`（TeleAI Xing-Audio4.0）工具，默认禁用且仅私聊：后台「媒体与语音」可编辑 Provider 配置、`.security.yml` 存凭据且 GET 脱敏、默认总超时 600 秒、本地音频 ffmpeg 解码与 60 秒切片、五语言文案与文档/站点同步 |
| 1.2.5 | 上一稳定版 | 可选 `bilibili` / `xiaohongshu` CLI 工具（默认禁用，需 `uv tool install bilibili-cli` / `xiaohongshu-cli`，`audio` 默认切分可选装 `bilibili-cli[audio]` 的 `av`）：群聊只读、私聊登录/写入、删除需 `confirm`、workspace 路径限制、二维码 PNG + 后台轮询固定通知、Cookie 登录写入 CLI 凭证文件、后台卡片/状态/签名与五语言文案 |
| 1.2.0 | 上一稳定版 | 全仓代码审查全面整改（17 笔提交，Phase 1–5）：安全/CSRF/XSS/SSRF/Egress 加固、死锁/竞态/生命周期修复、`resourcelock` 兜底 fail-closed、1.1.6 合规闭环、性能优化与前端主包瘦身 41%、19→61 Go 模块拆分、`go vet`/linter 清理、CI 门禁升级、Node 原生前端单测（34 用例） |
| 1.1.7 | 上一稳定版 | Web 渠道 boundary 提案审批：Pico 类型白名单、pending `memory_change_plans`、Dashboard 批准/拒绝、封闭 `supersedes_id` 旁路；Cron Start/Stop 竞态修复；全量 Prettier 与 hooks 告警清理 |
| 1.1.6 | 上一稳定版 | 2026-12 跨进程配置/Cron 并发修复：配置写锁与 Gateway 数据锁解耦、配置对读锁与安全发布、Cron `jobs.json` 跨进程锁 |
| 1.1.5 | 上一稳定版 | 2026-12 安全与可靠性整改：严格备份/还原证明、渠道/MQTT/企业微信应用/MaixCam/邮件认证、setup token 会话、更新器仅校验摘要、媒体/配置/工具约束、发布与安装器加固 |
| 1.1.3 | 上一稳定版 | 经过校验的记忆备份与整机迁移、可取消还原与健康报告、跨进程锁、可配置保留数与可选定时记忆备份 |
| 1.1.2 | 上一稳定版 | 删除 SILK 出站；QQ 直接发 MP3 语音（`file_type=3`），微信发 MP3 文件；弃用 SILK 配置字段 |
| 1.1.1 | 上一稳定版 | 短暂的 SILK 转换修复，已被 1.1.2 删除 |
| 1.1.0 | 上一稳定版 | SILK（1.1.2 已删除）、五语言机器人文案、出站防护/outbox、Telegram 分域白名单、飞书话题/命令面板、钉钉 card/text、WhatsApp LID、每 bot `agent_id`/`alias` 与连接测试；保留 1.0.1 Matrix E2EE |
| 1.0.1 | 上一稳定版 | Matrix E2EE 加密媒体（AES-256-CTR、SHA-256 校验、拒绝明文媒体）；保留 1.0.0 的 IM 能力面 |
| 1.0.0 | 上一稳定版 | 全量 IM 能力：企业微信应用、邮件、Matrix goolm E2EE、iMessage 附件、飞书 live COT、钉钉 AI Card、QQ 原生菜单、Slack/Discord 流式、Discord 审批、WhatsApp native、微信群发队列、群历史、主动投递、多实例控制台 |

<details>
<summary>更早版本（0.7.0–0.9.31）</summary>

| 版本 | 状态 | 主要内容 |
|---|---|---|
| 0.9.35 | 已发布 | 检索证据门槛、`semantic_min_similarity` 默认 0.50、时间数量查询、块片段、整条向量兜底降权、profile/realm 排序；数据库维护入口与重启按钮 |
| 0.9.33 | 已发布 | 分块语义索引（`entry_embedding_chunks`）、查询类型分流与 BM25、语义/最终分下限、MMR 与 realm/profile 配额 |
| 0.9.32 | 已发布 | 后台「最大并行会话数」（1–8）、记忆页「创建索引」手动回填（缺 `entry_embeddings` 不执行）、`embedding_model` 别名解析修复 |
| 0.9.31 | 已发布 | Voice Studio（阿里云伶鹊）第三个语音 Provider：平台原点映射 `/v1/tts/synthesize`、平台音色 ID（系统音色或克隆音色）、preset/style 模式 |
| 0.9.30 | 已发布 | 默认关闭的伴侣状态（情绪/阶段/里程碑）、知乎站内搜索/热榜/直答/知识库/PDF-PPT 工具（统一密钥）、工具私聊/群聊双开关、除硬件外默认开启 |
| 0.9.21 | 已发布 | 后台 Agent 全局温度设置、`memory` search 支持 `limit`、gofmt 全仓、0.9.20 QQ 部署验证 |
| 0.9.20 | 已发布 | QQ 传输层替换为 GoQQBot v0.3.0（内置 token 刷新与 WS 重连），修复会话超时后的 4004 反复掉线 |
| 0.9.16 | 已发布 | `memory` 工具语义检索（共享 LRU、词面降级）、persona 按域隔离（`personas.domain_id`，显式迁移）、向量规模文档说明 |
| 0.9.15 | 已发布 | 可选模型抽取（失败降级规则）、主动联系（承诺/计划/语气/静默）、本地向量语义检索通道、按渠道记忆域路由、可选 `entry_embeddings` 迁移 |
| 0.9.6 | 已发布 | 知乎全网搜索 Provider、workspace 内 `rm`/`chmod` 放开且限制在工作区、`workspace/memory` 删除保护、常驻停止生成按钮 |
| 0.8.21 | 已发布 | Telegram MP3 原生语音气泡且不转码、MediaStore 语音来源标记、企业微信 AMR/文件降级、可选 Telegram 富消息及普通消息回退 |
| 0.8.11 | 已发布 | 日志页 2000 行上限、隐藏页轮询降频、日志行 memo、流式思考纯文本、Markdown 延迟渲染、workspace 音频缓存与手动清理、微信 MP3 文件降级 |
| 0.8.10 | 已发布 | 语音意图回复且不重复文字、停止生成、MiMo/Qwen 自定义预设与自动生成、官方音色列表、QQ 平台 ASR、5 语言 Voice/Memory 页面；微信语音条表述在 0.8.11 修正 |
| 0.8.0 | 已发布 | 全局语音页、MiMo 三模式、独立 Qwen-Audio-TTS、渠道语音默认关闭、QQ MP3 语音条与 TTS 缓存清理；DeepSeek 搜索 |
| 0.7.30 | 已发布 | QQ 群全量消息、按钮互动、撤回与结构化发送、生命周期通知、可选 Webhook；中英双语文档站与 Launcher 文档链接 |
| 0.7.26 | 已发布 | 「数据库修复」一次性升级向导：预览/确认、强制主库+账本备份、安全恢复默认域、历史 cleanup 结案并记录残余审计、重新计算恢复状态；测试副作用清理 |
| 0.7.25 | 已发布 | Replay blocked/revision 门禁、恢复 readiness、分 locator 账本回执、后继清理任务、origin event 生产接线、持久抽取引用、realm/导入隔离、Seahorse race 修复、预算/LIKE/egress 修正、OpenAPI 3.1 |
| 0.7.20 | 已发布 | Correct 墓碑强制、模型治理收口到 owner、严格写入 DTO、审计 actor/request、原子新库初始化与修复前备份、Seahorse 会话隔离和逐条清理、来源根证据、全发送点门禁、TTL/层过滤前置 |
| 0.7.10 | 已发布 | chat kind 贯穿提示词/工具、工具统一治理、存储层秘密禁入、单 Provider 发送门禁、账本备份/校验、FTS/LIKE 权限前置、Correct/摘要/清理一致性 |
| 0.7.4 | 已发布 | 恢复 deprecated `private_channels`，修复 0.7.3 启动阻断 |
| 0.7.3 | 已发布 | 私密渠道排除制；群聊/公开会话不参与自动抽取 |
| 0.7.2 | 已发布 | 显式迁移；v3/缺对象 v4 数据库故障关闭 |
| 0.7.1 | 已发布 | fallback/流式发送点门禁基础、JSONL 遗忘清理、治理工作台 |
| 0.7.0 | 已发布 | Schema v4、域/绑定/许可、独立遗忘账本、来源事件、摘要证据、承诺/回忆、持久任务 |

</details>

v4 之后没有主库 Schema 变更。1.3.5 基于 1.3.1 完整交付 Phase 1–6（提交 `957b6645`，PR CI `51950761571` 6/6 全绿、`build` `51950761153` 与 `Deploy Pages` `51948965326` 通过），0 新增依赖，仅增加两处主库外独立存储扩展（`forget-ledger.db` 的 `ledger_keys`/`origin_retractions` 与独立 `token-usage.db`）；1.3.1 新增 `send_image` DeepSeek 图片搜索/以图搜图与统一引用消息（QQ 原生、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书；图片下载、文件/语音/视频仅摘要）；1.3.0 新增按渠道 DM 配对码（`dm_policy`）、14 个 `DirectOnly` 命令作用域、脱敏审批摘要与 Telegram/飞书/QQ 原生按钮、群历史早退归档与多 Bot 支持、企微多实例隔离、5 项并发审计收口（C-2/C-4/G-4/G-5/G-10）、WebP/BMP 解码及生图润色提示词先回发且不改主库/配置 Schema；1.2.7 新增 Agnes 图片渠道、提示词润色、图片缓存清理、短语音 ASR/MiMo ASR、审计整改与聊天虚拟化且不改主库/配置 Schema；1.2.6 新增可选图片生成与语音识别工具（`generate_image`、`transcribe_audio`）且不改主库/配置 Schema；1.2.5 新增可选本机 CLI 工具（`bilibili`、`xiaohongshu`）且不改主库/配置 Schema；1.2.0 完成 Phase 1–5 安全、并发、性能、重构与 CI 门禁全面整改，1.1.7 增加 boundary 提案审批，1.1.6 修复配置/Cron 跨进程并发，1.1.5 完成安全与可靠性整改，1.1.3 增加备份/整机迁移，1.1.2 删除 SILK 出站，1.0.1 新增 Matrix E2EE 加密媒体（AES-256-CTR、SHA-256 校验、拒绝明文媒体）。1.0.0 在不改动主库 Schema 的前提下补齐 IM 能力：企业微信应用、邮件、Matrix（goolm 文本 E2EE）、iMessage 附件、群历史与 `group_history`/`group_file` 工具、可选群上下文注入、排队/插话持久化与重启提示、主动投递与 `/delivery` 会话同步、上下文增强、入站图片限制、工具审批（Discord/Telegram/飞书/QQ 原生按钮）、多实例控制台，以及飞书/钉钉/QQ/Slack/Discord/WhatsApp/微信原生能力。保留 0.9.35 的检索证据门槛与 0.9.33 的分块语义索引、查询分流、MMR 与 realm/profile 配额。与 schema 相邻的新增仍是可选表 `entry_embeddings`、`entry_embedding_chunks`（显式 migrate 或设置页按钮创建，缺表不阻塞启动）与 required 修复列 `personas.domain_id`（旧 v4 库缺列时 fail-closed，显式迁移补列，旧行回填 `legacy_unassigned`）。

明确边界：

- 脚本只允许私聊。
- `preferred` 隔离在 bwrap 缺失时回退。
- MCP 参数不受 `restrict_to_workspace` 约束。
- OAuth 凭据不迁移。
- 1.0.1 的 Matrix E2EE 支持加密的 text/notice 与媒体，但设备验证、密钥备份/SSSS、交叉签名 UI 未提供。
- Office Connector 不是 IM 渠道。
- 各平台真实账号仍需部署验收。
- Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 仍未接入入站引用消息。
- Wave 4.3 长期扩展池尚未立项/实施。
- 动画 WebP 暂不支持解码，自动回退其他候选格式。
- `question` 待回答 15 分钟后过期。
- 图片搜索不提供原生表情消息。
- Sogou 与 Bing Image Search 不使用。
- 严禁重新引入 SILK 出站，严守 S-4 不重加更新器签名校验。
- 音色克隆、Qwen3-TTS、每条回复自动语音、长音频拆分仍未实现。

可选能力默认关闭。模型抽取在 `review_required` 时全部候选进入审核且只写 `profile`/`episodic`。语义检索会把记忆正文发送给所配置的 Embedding Provider。主动联系共享每日上限与话题冷却、群聊/公开渠道整体跳过。域没有自己的 active persona 时回退 `legacy_unassigned` 全局默认。0.9.20 的 QQ 传输层（GoQQBot）已于 2026-12-07 完成部署验证：上线后 10 小时窗口内 `4004`/`9005` 错误为 0。

### 能长期保存的记忆

- **SQLite 记忆库**：位于 `workspace/memory/memory.db`，支持精确/近似去重、冲突替代，并为每次写入保留证据链。
- **分层记忆**：用户画像、关系状态（称呼、阶段、纪念日、边界）、事件记忆、流程知识和版本化人设。
- **真实与虚构隔离**：角色扮演和故事设定单独保存，不会混入真实用户画像；写入防火墙会拦住台词和设定稿。
- **人工审核队列**：不确定的记忆进入 `pending_review`，审核通过前不注入提示词。
- **独立遗忘账本**：`forget` 先写 `forget-ledger.db`，再修改主库；恢复旧备份不会复活已遗忘内容，`replay-forget` 按 manifest entry ID 与权限域重放，不再全库扫描正文哈希。账本缺失或身份损坏时读取仍可用，但 `forget` 故障关闭；迁移/修复备份同时保存主库与账本；`memory forget-audit` 可只读审计历史操作。
- **权限域与 chat kind**：条目带 `domain_id`，去重、自动替换和胶囊读取不跨域；群聊/公开会话在提示词与 `memory` 工具中只允许 audience 为空或 `all`。
- **工具统一治理**：模型仅保留 `add / search / inspect / 非核心 correct / legacy capsule / forget 预览` 白名单，全部经 `MemoryService` 携带可信 domain、channel 与 chat kind；确认、归档/恢复、关系状态以及任何 force/pinned 变更只能由 owner 执行。boundary 是例外：来自 `memory.boundary_proposal_channels` 中允许的 Pico 类型 Web 聊天时，模型生成 pending `boundary_add` / `boundary_correct` 提案，owner 在记忆后台批准后才写入，模型/IM/CLI 不能批准。密码、验证码、API Key、私钥在 `Store.Add` 层直接拒绝。
- **证据约束摘要**：手工主题/阶段簇、逐 claim 绑定来源、发布前校验 generation 与 cluster 成员、变更即失效。摘要是可撤销视图，不是权威事实。
- **时间语义**：今天/昨天/上周/去年夏天等短语被确定性地解析为 `date / range / approximate / planned`；近似时间不伪造单日。
- **混合检索**：Anchor（facet/predicate/标题）、FTS5、LIKE、时间重叠和 1-Hop 关系扩展；FTS/LIKE 的权限过滤也进入 SQL `LIMIT` 之前，不可见记录不会挤掉合法命中。
- **场景胶囊**：`load_capsule` 一次取回 T0 写作铁律（完整版或紧凑版），按真实 chat kind/渠道隔离，公开或群聊整体返回空。
- **真实预算记账**：固定块、边界块、检索块分别计数，`memory audit` 打印实测 token。
- **Schema v4 迁移**：仅 v3 → v4 单段显式迁移，先 `VACUUM INTO` 备份主库与账本；v1/v2 必须先用 0.6.x 升到 v3。
- **备份与整机迁移**：记忆页可创建经过回读校验的 `memory-backup-*.tar.gz`（主库 + 遗忘账本，保留数可配置、可选自动备份），还原由 owner 确认并在打开 Store 前应用。整机归档额外包含 `config.json`、`.security.yml`、launcher 登录库、workspace 会话、人格文件、cron 状态与一致的 SQLite 快照，用于跨机器迁移；logs、cache、media 被排除。整机归档含明文密钥，不加密。
- **发送点门禁**：`memory.allowed_chat_recipients` 非空时，携带记忆或会话派生内容的主调用、fallback、重试、流式、`/btw`、子代理与后台摘要都必须匹配，否则返回不可重试的 `memory egress denied`；策略拒绝后不会静默改投。
- **跨存储遗忘清理**：JSONL 与 Seahorse 都先验证完整来源根再删除，覆盖重复消息、工具调用文本和依赖被删消息的摘要；无法核验的片段保持 `partial/unavailable`，不猜测删除。
- **渠道可见性（排除制）**：默认所有渠道可读私密记忆，在设置页排除个别渠道；群聊/公开会话在提示词和工具中始终不可见。

### 面向关系的控制台

Launcher 新增独立的 **记忆** 页面（`/memory`）：

- 概览：条目数量、数据库大小、关系状态、待审核数量。
- 数据库维护 → 迁移：schema 版本、空 predicate、relationship 数量、FTS 行数与 tokenizer，一键备份升级。
- 设置 → 备份与还原：记忆/整机归档、保留数与自动备份策略、待还原详情/取消、最近还原报告与恢复后健康状态。
- 按领域、类型、状态搜索和编辑记忆。
- 审核队列：确认真实事实、标记虚构、归档噪声。
- 关系与人格编辑：称呼、阶段、纪念日、边界、人设版本。
- 设置：注入预算、自动抽取、私密渠道、保留周期。
- 一次性导入 0.3.x workspace。

### workspace 可以随意迁移

- workspace 内部不保存机器相关的绝对路径。
- `agents.defaults.workspace` 支持相对路径 `"workspace"`，运行时按 `PICOCLAW_HOME` 解析。
- `memory.db` 与 `forget-ledger.db` 自包含；停止进程后复制整个 memory 目录即可换机器运行，恢复时两者必须成对使用。
- 会话使用追加式 JSONL，并异步落盘，不阻塞消息返回。

### 更快、更安静的回答

0.5 的流式优化仍然保留：Pico 中间帧限流，最终帧在会话保存和压缩之前发布，WebSocket 写操作有超时，模型连接池复用，会话追加批量落盘。本机 Pico WebSocket 测试中首个可见帧在 1ms 内到达，主要延迟来自模型本身。

### 几乎随处可跑

- x86_64、ARM64、ARMv7、RISC-V、LoongArch。
- 不发布 Linux/mipsle：纯 Go SQLite 驱动不支持 MIPS32。
- Linux、macOS、Windows、Android/Termux、Docker。
- OpenAI 兼容接口、Anthropic、Gemini、Bedrock、Azure、本地模型等。
- Telegram、Discord、Slack、飞书、企业微信、QQ、IRC、MQTT，以及原生 Pico WebSocket 界面。

---

## 核心能力

0.7 的记忆能力建立在 PicoClaw 原有功能之上：

- **聊天渠道** — Telegram、Discord、Slack、飞书/Lark、企业微信、微信、QQ、钉钉、LINE、IRC、MQTT、VK，以及原生 Pico WebSocket 界面。见[聊天应用](../guides/chat-apps.zh.md)。
- **模型服务** — OpenAI 兼容接口、Anthropic、Gemini、Bedrock、Azure、本地模型；支持 fallback 链和侧问题轻量模型。见[模型配置](../guides/providers.zh.md)。
- **工具** — 文件读写编辑、Shell 执行、网页搜索/抓取、消息发送、媒体与图片处理、定时任务和子代理。见[工具配置](../reference/tools_configuration.zh.md)。
- **MCP** — 连接外部 Model Context Protocol 服务，把其工具暴露给 Agent。见 [MCP CLI](../reference/mcp-cli.md)。
- **技能** — 工作区、全局和内置技能源；支持搜索、安装并在对话中使用。见[配置指南](../guides/configuration.zh.md)。
- **自动化** — 定时任务支持 CLI 热加载、直接投递、Shell 命令和失败状态可见；另有心跳任务、Hooks 和可选的 Agent 自进化。见[定时任务](../reference/cron.md)、[Hooks](../architecture/hooks/README.zh.md) 和 [Agent 自进化](../architecture/agent-self-evolution.md)。
- **子代理** — 异步后台任务和长任务编排。见[派生与异步任务](../guides/spawn-tasks.md)。
- **使用界面** — CLI（`onboard`、`agent`、`gateway`）、桌面 Launcher、Docker 和 Android/Termux。见 [Docker](../guides/docker.zh.md) 和 [Termux](../guides/android-termux.md)。
- **记忆** — SQLite 长期记忆、关系/人设、审核队列、跨层搜索、数据库维护、控制台和 CLI。见[长期记忆](../guides/memory.zh.md)。

---

## 快速开始

### 使用发布二进制

```bash
picoclaw onboard
picoclaw gateway
# 可选桌面控制台
picoclaw-launcher
```

打开 `http://localhost:18800` 使用 Launcher，记忆页面位于 `/memory`。

### 从源码构建

需要 Go 1.27+、pnpm、make；Web 前端使用 Node.js `^20.19.0 || ^22.13.0 || >=24`，文档站构建使用 Node.js 22+。

```bash
git clone https://github.com/wenyinos/picoclaw.git
cd picoclaw

make build              # 终端/gateway 二进制
make build-launcher     # 内嵌 Web UI 的桌面 Launcher
```

产物输出到 `build/`。

Dashboard 前端或语言文案改动提交前，在 `web/frontend` 运行：

```bash
pnpm run lint
pnpm run build
pnpm run check:i18n   # 校验 en/zh/pt-BR/bn-IN/cs 五语言键集合、占位符与复数形状
```

新增用户可见文案必须同时写入五个 locale 文件；`check:i18n` 不通过表示存在缺键或插值不一致。

本 fork 不支持 `go install github.com/wenyinos/picoclaw/cmd/picoclaw@<版本>`：
`go.mod` 有意保留上游 module 路径（`github.com/sipeed/picoclaw`）和上游 `replace`
指令，Go 会拒绝远程安装。请使用 release 二进制，或在当前仓库内构建。

如果直接调用 Go，请带上项目构建标签：

```bash
CGO_ENABLED=0 go build -tags stdjson ./...
```

`stdjson` 选择标准库 JSON 后端。

---

## 记忆配置

```json
{
  "agents": {
    "defaults": {
      "workspace": "workspace"
    }
  },
  "memory": {
    "enabled": true,
    "db_path": "memory/memory.db",
    "budget_tokens": 1200,
    "auto_extract": true,
    "private_channel_exclusions": [],
    "inject_fictional": false,
    "review_required": true,
    "episodic_retention_days": 365
  }
}
```

0.3.x 的旧配置不需要手动添加 `memory` 节：加载时会自动补齐默认值。把 workspace 写成相对路径 `"workspace"`，配置即可跨机器、跨用户迁移。

SQLite 数据库是唯一的运行时记忆源。PicoClaw 运行时永远不会读取 `MEMORY.md` 或每日笔记；即使 `memory.enabled` 为 `false`，也只是完全不注入长期记忆，不会回退到 Markdown。

### 记忆 CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> --yes
picoclaw memory replay-forget
picoclaw memory cleanup
picoclaw memory ledger-verify --backup <path>
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render
```

数据模型、去重规则、审核流程和 API 详见 [长期记忆指南](../guides/memory.zh.md)。

---

## 迁移到 1.3.1

1.3.1 与 1.3.0、1.2.7、1.2.6、1.2.5、1.2.0、1.1.7、1.1.6、1.1.5、1.1.3 保持相同的主库 Schema（v4）和配置 Schema（v3）：当前 v4 数据库和旧 `config.json` 都可以直接加载，无需数据库迁移。**行为变更提示**：未显式设置 `dm_policy` 的受控 IM 渠道升级后默认按 `"pairing"` 保护，陌生私聊会收到配对码提示（已在 `allow_from` 白名单内的用户不受影响）；可在 Dashboard 渠道页批准配对，或按需改为 `"allowlist"` / `"open"`。`generate_image` 会在调用图片生成 Provider 前先把润色后的提示词回发至原渠道。从 1.1.3 或更早版本升级时，渠道与首次 setup token 的配置变化请查看 [1.1.5 发布说明](../releases/v1.1.5.md)、[1.1.7 发布说明](../releases/v1.1.7.md) 的 boundary 提案控制，以及 [1.2.0 发布说明](../releases/v1.2.0.md) 的整改详情。下面的步骤是 **0.7 系列引入的一次性 v3 → v4 记忆迁移**，只适用于尚未升级到 v4 的 workspace，或缺少 required `personas.domain_id` 列的旧 v4 库。若 `picoclaw memory stats` 已显示 schema v4 且该列存在，可直接跳到第 5 步。

记忆库仍是 `workspace/memory/memory.db`。**0.7.2 起不再在启动时自动迁移**。已有
v3 数据库（或缺对象的 v4 库）以故障关闭模式打开，普通读写返回 `schema migration
required`，直到运行 `picoclaw memory migrate` 或使用 `/memory` → “数据库维护 →
迁移”。v1 / v2 数据库不会被就地升级：先用 0.6.x 打开一次升到 v3。完整步骤见
[Memory Schema v4](../reference/memory-schema-v4.zh.md)。

1. **停止服务**

   ```bash
   systemctl --user stop picoclaw picoclaw-launcher
   ```

2. **备份 workspace**

   ```bash
   cp -a ~/.picoclaw/workspace ~/.picoclaw/workspace.backup-$(date +%F)
   ```

3. **启动 1.3.1，必要时执行记忆迁移**

   如果数据库仍是 v3，记忆读写会保持关闭，直到显式迁移完成。

   ```bash
   systemctl --user start picoclaw picoclaw-launcher
   ```

   打开 `http://localhost:18800/memory` → “数据库维护 → 迁移”，执行迁移。命令行等价操作：

   ```bash
   picoclaw memory migrate
   ```

   1.3.1 主库 Schema 仍为 v4。早于 `personas.domain_id` 的旧 v4 库会以故障关闭模式打开，直到显式迁移补上 required 列；当前 v4 库可直接启动。同一次迁移还会创建语义检索使用的可选表 `entry_embeddings` 与 `entry_embedding_chunks`（迁移页与记忆设置页都会提示待创建状态，设置页还提供「创建索引」手动回填），迁移幂等且先备份。

   迁移是幂等的。执行时会新增 v4 治理列与表、逐字段重建 `sources`、建立隔离域 `legacy_unassigned`、把精确指纹索引改为域内唯一、缺失时重建 FTS，并在 `memory/backups/` 轮转生成 `memory.db.bak-*` 与 `forget-ledger.db.bak-*` 快照（各保留最新 2 份）。已删除的 v1 → v2 → v3 修复不会重放。

4. **验证**

   ```bash
   sqlite3 ~/.picoclaw/workspace/memory/memory.db "PRAGMA integrity_check;"
   ```

   同时检查条目数，以及公开渠道是否看不到 `fictional/private` 伴侣人设。

5. **仅 0.3.x workspace**

   在升级前后运行一次 `picoclaw memory import --from ~/.picoclaw/workspace`。旧 `MEMORY.md` 运行时永远不会被读取。

说明：

- v0.4.6 tag 仍然保留；安装 1.3.1 才能获得 DeepSeek `send_image` 图片搜索/以图搜图、统一引用消息、按渠道 DM 配对码（`dm_policy`）、`DirectOnly` 命令作用域、脱敏审批摘要与 Discord/Telegram/飞书/QQ 原生按钮、群历史早退归档、企微多实例隔离、WebP/BMP 解码及生图润色提示词回发，以及 1.2.7 及更早全部能力（Agnes/TeleAI `generate_image`、TeleAI 短语音/MiMo `transcribe_audio`、`bilibili`/`xiaohongshu` CLI 工具、Phase 1–5 整改、owner 审批 Web boundary 提案、跨进程配置/Cron 修复、经过校验的记忆/整机备份、MP3 语音投递、五语言文案、受治理记忆链路、证据门槛检索、伴侣状态、知乎工具、工具私聊/群聊双开关与 Voice Studio）。
- 恢复数据库备份后，先用 `picoclaw memory ledger-verify --backup <账本快照>` 校验主库与账本身份，再重放遗忘；重新启用长期记忆前运行 `picoclaw memory recovery-status`。
- 升级后若出现 `default_domain_missing`、`entries_without_domain` 或历史 `cancelled_cleanup_jobs`，打开 `/memory` →「数据库维护 → 修复」→「一次性升级向导」。它会预览、强制备份、恢复默认域、把无法验证的历史清理义务结案为 `legacy_closed`，并重新检查 readiness；`legacy_closed` 不等于已验证删除。
- 历史 0.3.x → 0.4.0 迁移文档：[migration/0.4.0.zh.md](../migration/0.4.0.zh.md)。
- 旧 `MEMORY.md` 只作为导入源；原始会话历史仍在 `workspace/sessions/*.jsonl`。
- `memory.db` 是 WAL 模式 SQLite；复制 workspace 前先停进程，或运行一次 `picoclaw memory audit` checkpoint。


## 模型与渠道

PicoClaw 支持 OpenAI 兼容接口，以及 Anthropic、Gemini、Bedrock、Azure 和本地模型。在 `model_list` 中配置模型，Launcher 的模型页面可以添加和测试。

聊天渠道包括 Telegram、Discord、Slack、飞书/Lark、企业微信、微信、QQ、钉钉、LINE、IRC、MQTT、VK，以及原生 Pico WebSocket 界面。

- [模型配置指南](../guides/providers.zh.md)
- [聊天应用配置](../guides/chat-apps.zh.md)
- [配置参考](../guides/configuration.zh.md)

---

## 文档

- [在线文档](https://wenyinos.github.io/picoclaw/)
- [1.3.1 发布说明](../releases/v1.3.1.md)
- [1.3.0 发布说明](../releases/v1.3.0.md)
- [1.2.7 发布说明](../releases/v1.2.7.md)
- [1.2.6 发布说明](../releases/v1.2.6.md)
- [1.2.5 发布说明](../releases/v1.2.5.md)
- [1.2.0 发布说明](../releases/v1.2.0.md)
- [1.1.7 发布说明](../releases/v1.1.7.md)
- [1.1.6 发布说明](../releases/v1.1.6.md)
- [1.1.5 发布说明](../releases/v1.1.5.md)
- [1.1.3 发布说明](../releases/v1.1.3.md)
- [1.1.2 发布说明](../releases/v1.1.2.md)
- [1.1.1 发布说明](../releases/v1.1.1.md)
- [1.1.0 发布说明](../releases/v1.1.0.md)
- [1.0.1 发布说明](../releases/v1.0.1.md)
- [1.0.0 发布说明](../releases/v1.0.0.md)
- [项目海报](../assets/picoclaw-poster.png)
- [长期记忆](../guides/memory.zh.md) · [English](../guides/memory.md)
- [Memory Schema v4 迁移（v3 → v4）](../reference/memory-schema-v4.zh.md)
- [历史 0.5.x 迁移](../migration/0.5.10.zh.md)
- [变更日志](https://github.com/wenyinos/picoclaw/blob/main/CHANGELOG.md)
- [配置指南](../guides/configuration.zh.md)
- [路由与会话](../guides/routing-guide.md)
- [会话系统](../architecture/session-system.zh.md)
- [Agent 自我进化](../architecture/agent-self-evolution.md)
- [文档索引](../README.md)

---

## 关于本仓库

本仓库是 `wenyinos/picoclaw` fork，不是上游 `sipeed/picoclaw` 本体。Fork 基线是
v0.3.1 之后的上游 `main` 快照，并使用自己的版本线；上方的 Fork 声明与版本进度表
说明了 module 路径和 `go install` 限制。

与上游的主要差异：

- **受治理的长期记忆（Schema v4）**：权限域、复核队列、版本化 persona、
  独立 HMAC 遗忘账本、故障关闭恢复、证据约束摘要、发送点门禁，以及整条/分块
  混合检索、MMR 与场景胶囊。
- **陪伴能力**：关系/persona 状态、可选的助手情绪/关系阶段/关系里程碑，
  以及 `/memory` 控制台。
- **更完整的 IM 能力**：1.0.x 的 dsh-im 对齐（企业微信应用、邮件、Matrix
  goolm 文本 E2EE 与加密媒体、iMessage、群历史、排队/插话持久化、主动投递、
  Discord 审批、多实例控制台），以及前文列出的
  飞书/钉钉/QQ/Slack/Discord/WhatsApp/微信更新。
- **执行与 workspace 安全**：仅私聊 `exec`、bwrap 隔离、workspace 路径校验
  与 `workspace/memory` 删除保护。
- **语音与搜索**：多 Provider TTS（MiMo、Qwen-Audio-TTS、Voice Studio）、
  Telegram 原生 MP3 语音气泡、Tavily/SerpAPI/知乎搜索与图片发送。

发布二进制由本仓库构建。上游文档不描述这些 fork 特有行为。

## 许可证

MIT，详见 [LICENSE](https://github.com/wenyinos/picoclaw/blob/main/LICENSE)。
