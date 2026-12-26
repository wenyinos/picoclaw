---
id: roadmap
title: 路线图与边界
---

# 路线图与边界

本页区分 1.3.5 已交付的能力与明确未接线的部分。配置字段或数据库表存在，不代表能力已经生效；0.9.15 起的记忆能力全部为 opt-in、默认关闭。`dsh-im` 指 DeepSeek Harness（DSH）的 IM 接入插件，是外部项目；其 5.13.0 渠道能力面是对齐目标，不是运行时依赖。

## 1.3.5 已交付

- **Phase 1 — Provider 与多模态**：Anthropic 原生流式与提示词缓存、Gemini cache token 统计、流式冷却持久化、非 UTF-8 `web_fetch` 解码、OOXML `read_office` 工具与 Whisper/OpenAI TTS 提供商。
- **Phase 2 — 记忆与治理**：Seahorse 配置/`sessionKey` 修复、Evolution 清理器、`/incognito` 临时无记忆会话、零迁移多域关系状态与 capsules、账本 HMAC 密钥轮换（`ledger_keys`）、跨备份 `origin_retractions` 同步、持久化 `MemoryUseManifest`、LLM + 确定性事件时间抽取、B 阶段主题建议/时间线、沟通偏好提案，以及已生效的 `summary_enabled` / `allow_tool_forwarding` 守卫。
- **Phase 3 — Cron、Todo、渠道与 CLI**：`todo` 持久化存储、Cron `gronx`/时区校验、`run_now` 与运行历史、Outbox 退避与 `/outbox`、4 渠道 `MediaResultSender`、`IdentityLinks`、`/whoami`，以及基于共享校验器/探测器的无头运维 CLI。
- **Phase 4 — 用量、可观测性与运维**：独立 Token 用量账本与预算熔断（`UsageBudgetConfig`）、Gateway SSE 可观测性、动态 `/ready`、更新器回滚、备份上传/下载、记忆导出筛选与 MCP 动态刷新。
- **Phase 5 — Pico Web**：会话搜索/重命名/导出/分叉、非图片文件上传与原生 Pico Web 审批卡片。
- **Phase 6 — 主动关怀与路由**：勿扰时段、承诺提议、生日纪念日扫描、多目标私聊主动召回、多模态路由修复与可选意图权重。
- 主库 Schema **v4**、配置 Schema **v3** 不变；无需迁移，**0 新增依赖**。

## 1.3.1 已交付

- **DeepSeek 图片搜索/以图搜图**：`send_image` 通过现有 `tools.web.deepseek_search` 接入 `text_to_image` 与 `image_to_image`；新增 `image` 参数，支持公网 URL、`media://` 引用或 workspace 本地路径，本地图片以 Base64 提交。文本搜图支持 Tavily、SerpAPI、DeepSeek，以图搜图仅使用 DeepSeek。
- **统一引用消息上下文**：QQ 原生（群聊/C2C）、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书把一层引用快照附加到当前 turn；引用图片下载并按现有图片限制处理，引用文件/语音/视频只保留类型和名称摘要且不下载实体。
- **命令安全 Prompt**：引用内容位于独立 `<im_reply_to>` 块，不进入 `msg.Content`，不影响命令、审批、问题回答或批量输入。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持（见 `docs/design/im-reply-reference-followup.zh.md`）。
- 主库 Schema v4、配置 Schema v3 不变，无需迁移，无新增 JSON 配置字段与依赖。

## 1.3.0 已交付

- **按渠道 DM 配对码**：新增可选 `dm_policy`（默认 `pairing`，可选 `allowlist`/`open`；豁免 `pico`、`pico_client`、`maixcam`、`mqtt`、`slack_webhook`、`teams_webhook`），状态存 `PICOCLAW_HOME/state/pairing.json`（`0600`），5 语言引导文案与 Dashboard 审批。
- **命令作用域保护**：14 个 `DirectOnly` 命令群聊/公开会话 fail-closed 拦截（保留 `/status`、`/reasoning`），Telegram 分作用域注册，飞书/QQ/钉钉/企微群菜单自动隐藏。
- **审批去盲批与原生按钮**：白名单脱敏参数摘要、per-chat FIFO 队列、上下文/placeholder/企微/Discord 泄漏修复，以及 Telegram、飞书、QQ 原生批准/拒绝按钮（与 Discord 并列，Pico Web 拆至 Wave 3.4）。
- **群历史、企微隔离与并发收口**：6 渠道 + `whatsapp_native` 早退前旁路归档群历史、支持钉钉与多 Bot、撤掉 `weixin` 误声明、`wecom`/`wecom_app` 实例隔离，并收口审计遗留 `C-2`、`C-4`、`G-4`、`G-5`、`G-10`。
- **图片解码与提示词回发**：`golang.org/x/image v0.49.0` 静态 WebP/BMP 解码（BMP 发模型转 JPEG，动画 WebP 回退），`generate_image` 生成前先回发润色后的提示词。
- 主库 Schema v4、配置 Schema v3 不变，无需迁移。

## 1.2.7 已交付

- **Agnes 图片渠道与提示词润色**：`generate_image` 在 `teleai`（Xing-Image2.0）与 `agnes`（`agnes-image-2.5-flash`，同步 `POST https://apihub.agnes-ai.cn/v1/images/generations`，尺寸 `1K`–`4K`）之间切换；生成前由 Agent 文本模型识别实体并展开提示词，失败回退原词。
- **图片缓存清理**：生成图片使用 `generate-image-*`；「工具 → 图片生成 → 图片缓存」（`POST /api/tools/image-cache/clean`）删除超过 1 分钟的普通文件，不影响 `send-image-*` 与 `tts-*.mp3`。
- **语音识别**：TeleAI 短语音 2202011（ffmpeg 解码 60 秒 PCM 切片，无需公网媒体桥）与可切换 MiMo ASR（`mimo-v2.5-asr`），在「语音 → 语音识别」配置。
- **代码审计整改与前端**：pinned_core realm/layer 守卫、boundary supersede fail-closed、`/reload` fail-closed、`/health` PID 仅认证返回、配置/安全文件严格校验、Docker 非 root、CI 修复、聊天列表虚拟化（`@tanstack/react-virtual`）与五语言文案。
- 主库 Schema v4、配置 Schema v3 不变，无需迁移。

## 1.2.6 已交付

- **可选媒体工具**：`generate_image`（TeleAI Xing-Image2.0，1–4 张、7 种宽高比、4 档质量）与 `transcribe_audio`（TeleAI 短语音识别 2202011，公网 URL 或 workspace 文件），默认关闭且仅私聊，未配置凭据时显示 `requires_image_provider` / `requires_asr_provider`。
- **可编辑 Provider 配置**：图片生成在「工具 → 图片生成」，语音识别在「语音 → 语音识别」；凭据保存在 `.security.yml`，GET 脱敏（`api_key_set`/`app_id_set`）；默认总超时 600 秒。
- **本地音频解码**：`ffmpeg` 将本地音频转为 16 kHz/16 bit/单声道 PCM，按 60 秒切片以 Base64 提交，不需要公网 URL；流式 ASR 暂未接线。
- 主库 Schema v4、配置 Schema v3 不变；未新增 Go/前端依赖，无需数据库迁移。

## 1.2.5 已交付

- **可选 CLI 集成**：`bilibili`（`bili`，`uv tool install bilibili-cli`）与 `xiaohongshu`（`xhs`，`uv tool install xiaohongshu-cli`）工具默认禁用，卡片显示 `requires_bili_cli` / `requires_xhs_cli` 阻塞原因。
- **访问边界**：私聊与群聊可读，登录/退出与写入仅私聊，删除类需 `confirm=true`；本地路径限制在 workspace 内，`bilibili audio` 输出到 `<workspace>/media/bilibili-audio-*`（默认切分另需可选 `bilibili-cli[audio]` PyAV）。
- **登录**：二维码 PNG 发到聊天并后台轮询、结束后发固定通知（不唤醒模型、全局仅一个登录进程）；或把粘贴的 Cookie 写入 CLI 自己的凭证文件并用 `status` 校验。
- 主库 Schema v4、配置 Schema v3 不变；未新增 Go/前端依赖，无需数据库迁移。

## 1.2.0 已交付

- **安全与并发加固**：多 Bot 脱敏、IPAllowlist 顺序、`ExecTool` 鉴权/进程组超时、代理 DNS SSRF、Seahorse 摘要 DAG 修复、Memory API 统一治理、死锁/闭通道 panic 清零与 `resourcelock` fail-closed。
- **性能与体积优化**：零分配向量余弦扫描、`applyMMR` 降阶、`LoadConfig` 单次解析、`ContextBuilder` 热路径去 YAML；前端 5 语言动态懒加载与精简高亮，入口主包 `956.26 kB` → `561.73 kB`（gzip `173.26 kB`，降幅约 41%）。
- **架构拆分与五语言一致**：19 个超千行 Go 文件同包拆分为 61 个内聚模块；前端大页面模块化拆分、`window.confirm` 清零、共享 `<LanguageSwitcher />` 与 `check-i18n.mjs` 静态校验（5 语言 1,442 keys）。
- **严格门禁与原生单测**：`go vet` 0 告警（消除 7 处 `copylocks`），高价值 `golangci-lint` 清零并启用 `ineffassign`。CI 补齐 `-race`/格式/审计/发布硬门禁，并新增 `pkg/tokenizer` 与零新依赖 Node 原生前端纯逻辑单测（34 用例）。
- 主库 Schema 保持 **v4**，配置 Schema 保持 **v3**，无需数据库迁移，旧 `config.json` 可直接加载，未删除或重命名任何已发布 JSON 配置字段。

## 1.1.7 已交付

- **Web 渠道 boundary 提案**：模型只能从 `memory.boundary_proposal_channels`（默认 `["pico"]`）中配置的 Pico 类型 Web 聊天生成 pending `boundary_add` / `boundary_correct` 计划；pending 计划不会进入提示词。
- **Owner 批准**：记忆「治理与运行」显示目标、当前/提案正文、realm、importance 与过期时间；批准时重新校验 payload digest 与目标 `row_revision`，拒绝则丢弃计划。模型、IM 与 CLI 不能批准。
- **封闭 supersedes 旁路**：`supersedes_id` 指向 boundary 也走提案路径。
- 主库 Schema v4、配置 Schema v3 保持不变，无需迁移；包含前端全量 Prettier 与 React hooks 告警清理。

## 1.1.6 已交付

- **配置写锁解耦**：配置写入使用独立 `config-write` 锁命名空间与配置文件同目录的 `.locks`，Dashboard/CLI 保存不再被 Gateway 长期持有的共享数据锁阻塞；全量备份持有配置共享读锁，全量还原持有配置独占写锁。
- **配置对一致发布**：`config.json` 与 `.security.yml` 先备份再原子 rename 覆盖并支持回滚，`LoadConfig` 获取共享读锁，避免文件缺失或混合代次读取。
- **Cron 跨进程串行化**：`CronService` 对 `<workspace>/cron/jobs.json` 的修改通过 `<workspace>/cron/.locks` 跨进程锁串行化，合并前重新加载磁盘最新状态并保留较新运行状态；整机备份排除该锁目录。
- 主库 Schema v4、配置 Schema v3 保持不变，无需迁移。

## 1.1.5 已交付

- **安全与可靠性整改**：记忆备份配对证明、严格账本还原与回滚、清理租约 fencing、渠道认证/投递终态、Dashboard setup token 与服务端会话、仅校验严格 SHA-256 的官方来源更新器（不要求发布者签名）、图片/TTS 等媒体限制、配置原子写入与候选式热重载、前端竞态修复、五语言补全，以及发布/Docker/安装器加固。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；旧配置可加载，新增字段均可选。

## 1.1.3 已交付

- **经过校验的记忆备份**：合并 WAL，用 `VACUUM INTO` 生成 `memory.db` 与 `forget-ledger.db` 快照，回读校验、manifest 校验和与可配置保留数。
- **整机迁移**：配置、密钥、launcher 登录库、模型目录、home state/skills 与 workspace，含 SQLite 快照；排除 logs、cache、media 与嵌套备份。
- **安全还原生命周期**：排队后在打开 Store/配置前应用，支持取消、大小/SHA-256 详情、回滚副本、旧账本拒绝、跨进程锁与恢复后健康状态。
- **备份策略**：可选定时记忆备份、保留数、CLI backup/list/restore/cancel 与 owner-only 仪表盘还原。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；不需要迁移。

## 1.1.2 已交付

- **删除 SILK 出站**：go-silk 输出在 QQ 无法播放；dsh-im/QQ SDK 参考实现使用 silk-wasm。SILK 包、转换代码与前端开关已删除。
- **恢复 MP3 投递**：QQ 直接把原始 MP3 作为 `file_type=3` 语音发送；微信因 iLink 丢弃 bot 方向 `voice_item`，改为发送 MP3 文件。
- `voice_silk_enabled`/`voice_max_seconds` 保留为弃用字段并忽略，旧配置仍可加载。Schema v4 与配置 Schema v3 不变。

## 1.1.1 已交付

- **SILK 类型修复（已废弃）**：1.1.1 调整过转换条件，1.1.2 已删除该功能。
- QQ 将 `voice` 映射为语音上传类型；微信生成 `voice_item` 且 `encode_type=6`。
- 超限、非 24kHz 单声道与编码失败会记录日志。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；不需要迁移。

## 1.1.0 已交付

- **五语言机器人文案**：`agents.defaults.bot_language` 本地化固定命令、菜单、help、usage 与错误；模型自由回复不强制语言。
- **SILK 语音条（1.1.2 已删除）**：go-silk 在 QQ 无法播放，已恢复 MP3 投递。
- **出站可靠性**：工具调用原文防护，以及最终发送失败的有界持久化 outbox。
- **渠道能力**：Telegram 支持分域白名单，飞书增加话题、命令面板与助手中心卡，钉钉支持回复格式与卡片菜单，WhatsApp 处理 LID 自聊。此外支持每 bot 配置 `agent_id`/`alias`，并提供渠道连接测试。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；不需要迁移。

## 1.0.1 已交付

- **Matrix E2EE 加密媒体**：图片、文件、音频、视频在上传前使用 AES-256-CTR 加密，以 `file` 对象发送；入站密文校验 SHA-256 后解密并写入 MediaStore；加密房间内的明文媒体会被拒绝。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；不需要迁移。

## 1.0.0 已交付（保留）

- 全量 dsh-im IM 能力：企业微信应用、邮件、Matrix（goolm 文本 E2EE）、iMessage（所有平台，文本与附件）、群历史、排队/插话持久化、主动投递、上下文增强、入站图片限制、Discord 审批按钮、多实例控制台与扩展命令集。
- 平台原生更新：飞书 live COT/卡片/线程/合并转发、钉钉 AI Card/媒体、QQ 原生菜单、Slack/Discord 流式、WhatsApp native 模式、微信额度队列。
- 主库 Schema 保持 v4，配置 Schema 保持 v3；新能力默认关闭。

## 0.9.35 已交付（保留）

- **证据门槛检索**：没有词面、锚点、时间或有效语义证据的条目不再仅凭 importance/recency 通过；无证据查询可以返回空。
- **校准分数下限**：`semantic_min_similarity` 默认 `0.50`；`retrieval_min_score` 保持 `0.12`，短关键词查询内部使用 `0.15` 下限。
- **时间数量查询**：`几天`/`多少天`/`多久`/`多长时间`/`7天` 等查询让明确时长事实获得直接证据，优先于泛主题匹配。
- **分块片段**：语义命中返回最佳块与 entry ID；提示词注入标记 `layer/realm/chunk`。整条向量只作为无分块条目的低权重兜底。
- **profile/realm 排序**：短英文 profile 不再压过主题记忆；fictional 交错从实际最高分 realm 开始。
- **记忆后台**：数据库迁移与修复合并为「数据库维护」，各标签增加用途说明；需要重启的设置保存后右上角显示「重启 Gateway」。
- **分块语义索引**：长条目按标题/段落切块写入可选表 `entry_embedding_chunks`；检索取同一 entry 的最佳块余弦，尚未分块的条目回退整条向量。
- **查询分流与分数下限**：短关键词以 FTS/BM25 与锚点为主，长句/疑问句以语义为主；`semantic_min_similarity`（0.50）与 `retrieval_min_score`（0.12）过滤弱候选，无答案查询可返回空。
- **MMR 与配额**：MMR（λ=0.75）、`memory` 工具 2 条 profile 上限、real/fictional 交替合并，减少重复版本与短画像刷屏。
- **最大并行会话数**：后台设置 `agents.defaults.max_parallel_turns`（1–8，默认 1）；`1` 为串行，`2–8` 允许不同会话并行，同一会话的消息仍串行。
- **手动语义索引**：记忆设置页「创建索引」回填整条与分块向量，报告已处理/剩余与分块数量；任一可选表不存在时拒绝执行。
- **Embedding 别名解析**：`memory.embedding_model` 别名解析为真实 Provider 模型 ID，用于 `/embeddings` 请求与向量键。
- **Voice Studio 渠道**：阿里云伶鹊第三个 TTS Provider，只填平台原点的 Base URL 映射到唯一 `/v1/tts/synthesize`，平台音色 ID 由控制台提供，支持 `preset`/`style` 模式，返回音频会校验真实 MP3。
- **伴侣状态（可选，默认关闭）**：助手情绪按半衰期衰减、关系阶段由 owner 确认、关系里程碑进入固定块；`dependent_risk` 是保护模式，不是更高亲密度。
- **知乎内容与工具**：站内搜索、热榜、直答、知识库列表/检索/上传与 PDF/PPT 小工具，统一复用 `tools.web.zhihu_search.access_secret`；知识库与小工具仅私聊。
- **工具聊天范围**：每个工具卡片有私聊/群聊双开关；除硬件外全部默认开启，`skills`、MCP、`exec`、`run_program`、`zhihu_knowledge`、`zhihu_tools` 强制仅私聊。
- 后台配置页新增 Agent 全局温度设置（`agents.defaults.temperature`，0–2，留空用 Provider 默认）与 `memory` search 的 `limit` 支持（1–50，越界钳制）。
- QQ 传输层替换为 GoQQBot v0.3.0（内置 token 刷新与 WS 重连），修复会话超时后的 `4004 Authentication fail` 反复掉线。
- `memory` 工具的语义检索：`search` 装配查询向量并与提示词检索共享 LRU 缓存，失败退回词面通道。
- persona 按记忆域隔离：`personas.domain_id`（required 修复列，显式 migrate；域优先，回退 `legacy_unassigned` 全局默认）。
- 模型记忆抽取（可选，`llm_extraction_enabled` + `extract_model`）：结构化候选，失败自动降级规则；层白名单、分数裁剪、审核队列与 `extraction_model`/`prompt_version` 溯源。
- 主动联系（可选，`proactive_recall_enabled`）：承诺到期、计划记忆、抽取标记的语气问候与静默问候；每轮 heartbeat 最多一条，共享每日上限与话题冷却，群聊/公开跳过，投递状态 fail-closed。
- 语义检索（可选，`semantic_retrieval_enabled` + `embedding_model`）：第六检索通道，对本地向量做余弦召回；SQL 权限过滤、内容哈希新鲜度、模型隔离、查询向量 LRU 缓存与词面降级。
- 记忆域（可选，`domain_routes`）：按渠道（或单个会话）路由抽取、`memory` 工具、检索、关系状态与主动联系。
- 可选 `entry_embeddings` 迁移：仪表盘 `optional_migrations` 提示 + 记忆设置页内联迁移按钮。
- 知乎全网搜索 Provider `tools.web.zhihu_search`：Access Secret 认证、`publish_time` 时间过滤、纯文本结果、后台卡片与五语言界面。
- workspace 内完整文件管理：允许 `rm -rf` 与 `chmod`；守卫拒绝 `/`、`..`、`~`、`$HOME`、`$PWD`、`cd` 逃逸与 `-C` 目录参数，并在边界判断前解析符号链接。
- `workspace/memory` 与自定义 `memory.db_path` 目录禁止直接删除或替换文件；仍可用 `sqlite3` 修改数据。
- Web 对话停止生成按钮在思考、工具调用与工具反馈期间保持可见；只有普通/最终出站消息才结束 typing。
- `exec` 只允许私聊：Pico Web、Telegram 私聊、QQ C2C 等默认启用；群聊/公开永久拒绝，cron 命令任务同样受限。
- `tools.exec.isolation=preferred|required|off` 提供严格 bwrap profile：`PICOCLAW_HOME` 只读、workspace 可写、`sessions/` 只读，并增加 PID 隔离与 capability 限制。
- 网络默认允许（`allow_network=true`），网页搜索、图片搜索和语音继续正常工作；只有 `allow_network=false` 才启用 `--unshare-net`。
- 默认 `memory/memory.db` 可由私聊直接维护；workspace 外路径需要 `tools.exec.maintenance_paths`。
- 新增可选 `run_program`，使用 argv 与程序/子命令 allowlist。
- 路径 allowlist 默认按目录根匹配；修复 symlink 新文件与 `file://` 检查。
- 审批 hook 重载失败后 fail-closed；审批后的 cwd 绑定实际执行目录。
- 0.9.0 的 Go 1.27 运行时、API Key 认证、QQ 路由与 `/cron` 页面继续可用。

- Go 1.27.4 最低工具链与直接依赖更新；保留 `stdjson`/`goolm` 构建标签与纯 Go SQLite。
- 认证只保留 API Key。移除 OAuth/Token 登录、凭据页与本地 token 存储；Copilot 与 Matrix/mautrix 运行时不再注册。
- 旧 `matrix` 配置字段仍可加载，避免旧 `config.json` 严格校验失败；但通道本身不可用。（Matrix goolm E2EE 已在 1.0.0/1.0.1 恢复）
- QQ 发送、媒体、输入状态、撤回与结构化消息统一使用裸 `group_openid`；会话作用域前缀在发送前归一化。
- QQ `allowed_groups` 与 cron `chat_type`；远程渠道的 `message` 工具不能把回复改投到其他会话。
- `/cron` 页面与 `/api/cron/jobs`，管理持久化定时任务，并与 CLI、gateway 共用 `<workspace>/cron/jobs.json`。
- 保留 0.8.21 的语音/Telegram 能力与受治理的 V4 记忆系统。
- Telegram `send_tts` MP3 通过 `SendVoice` 发送为原生语音气泡，不做转码；普通音频仍是音频附件。
- MediaStore `tool:send_tts` 来源标记，只有合成语音进入语音消息路径。
- 企业微信保持 AMR-only 语音限制；TTS MP3 降级为文件附件。
- 可选 Telegram 富消息（`use_rich_messages`），支持最终回复与流式草稿，失败自动回退普通消息。
- 已核对 Bot API 10.5；适配器使用当前 telego 支持的 10.1 Rich Messages。Ephemeral Messages、Widgets、TON 与 `setMySettings` 未启用。
- `send_image` 意图识别与图片/表情包发送；Tavily/SerpAPI 搜索、候选并发下载、workspace 媒体缓存与定时清理。
- `search_files`（glob/grep）、`download_file`、编号文本 `question` 与会话级 `todo`，全部进入后台工具库卡片。
- `web_search` 与 `send_image` 共用 Tavily/SerpAPI 配置；Sogou 从运行时移除，Bing Image Search 不接入。
- 日志页 2000 行上限、日志行 memo、隐藏页轮询降频、流式思考纯文本与正文 Markdown 延迟渲染；0.8.10 的语音与记忆功能面保留。
- TTS 音频改存 `<workspace>/media`；语音页可手动清理超过一分钟的缓存，不影响其他媒体。
- 明确语音请求的意图回复（笑话、歌曲、故事、语音回复），不重复文字，否定表达优先。
- 通过 `message.stop` 静默停止生成，中止当前回合且不产生 `/stop` 消息或停止确认。
- MiMo 设计模式与 Qwen 风格模式支持 `custom` / `auto` 来源；自定义预设优先且不能为空，自动模式根据 `voice_request` 生成一句话。
- 官方可搜索的 MiMo/Qwen 音色列表。
- QQ 群聊与 C2C 入站语音只使用平台 ASR；微信 TTS MP3 作为文件附件发送，iLink 丢弃 bot 方向 `voice_item`，原生微信语音条不可用。
- Voice 与 Memory 后台页面 5 种语言本地化。
- MiMo 预置音色、风格指令与音色设计；独立 Qwen-Audio-TTS 原生协议；Provider 设置可编辑，API Key 只写保存。
- 全局语音页、渠道级手动开启（全部默认关闭）与支持渠道的 MP3 投递；QQ 不超过 60 秒发送原生语音条。
- TTS 缓存复用统一媒体 TTL，并清理过期未注册 MP3。
- SQLite 长期记忆 schema v4，包含归属域、复核队列与版本化人设。
- 显式 v3 → v4 迁移，对数据库与账本执行 `VACUUM INTO` 备份。
- 独立遗忘账本、HMAC 选择器、分后端回执与 `recovery-status`。
- 故障关闭的恢复门禁；普通聊天可在无记忆状态下运行。
- 主调用、fallback、重试、流式、`/btw`、子代理与后台摘要的发送点 egress 检查。
- 混合检索，状态/域/realm/受众/TTL 在 `LIMIT` 之前由 SQL 过滤。
- `/memory` owner 控制台：总览、搜索、复核、关系/人设、设置、迁移、修复与 0.7.26 升级向导。
- QQ 群全量消息、按钮/键盘互动、撤回、结构化发送、生命周期通知与可选 Webhook。
- 40 个模型 Provider ID、20+ 种渠道类型、工具、MCP、Skills、Cron、Hooks、Heartbeat 与子代理。
- 中英双语文档站：[wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/)。

### 新工具边界

- `question` 待回答 15 分钟后过期，不自动续跑。
- `todo` 已在 1.3.5 实现重启持久化（仍独立于受治理的长期记忆）。
- 表情包是普通 GIF/PNG/WebP 图片，不提供原生 sticker API。
- Sogou 不再使用；`tools.web.sogou` 仅为旧配置加载保留。
- 不接入 Bing Image Search。
- 企业微信原生语音需要 MP3 → AMR 转码，本版本不做。
- Telegram 富消息被 Bot API 或客户端拒绝时回退普通消息。
- Bot API 10.2–10.5 的 Ephemeral Messages、Widgets、TON 与 `setMySettings` 未启用；当前 telego 支持到 10.1。

## IM 渠道后续计划

1.3.5 保留上述能力；以下为剩余后续项。

后续计划：

- Matrix 加密 UX：设备验证、密钥备份/SSSS 与交叉签名 UI。1.0.1 已覆盖
  text、notice 与媒体事件并延续至 1.3.5。
- 上述渠道的真实账号验收；当前测试均使用 mock 传输。
- Discord/Telegram/飞书/QQ/Pico Web 之外渠道的原生审批按钮（其他 IM 渠道使用文字回退）。
- Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 的引用消息接入（见 `docs/design/im-reply-reference-followup.zh.md`）。
- Office Connector 明确不在范围内：它是 AI Office 云端连接器，不是 IM 渠道。

## 已预留但未接线

以下内容以配置字段、表或 API 形式存在，但在 1.3.5 中不是生产可用能力：

- 在 PicoClaw 内上传参考音频做音色克隆（Voice Studio 克隆音色在平台控制台创建后用音色 ID 引用）、Qwen3-TTS 与 Qwen 内联音色设计。
- 每条回复自动转语音，以及超长音频自动拆分。
- **群聊上下文自动回复**：群内仍只有 `mention_only`、`prefixes` 或“回复所有完整群消息”的默认行为；最近上下文缓冲、规则/模型判定、每群限频、免打扰时段与默认纯文本尚未实现。
- `sensitivity_capture` 默认 `explicit_only`。（在 1.3.5 中，`todo` 持久化、Pico Web 原生审批卡片、持久化 `MemoryUseManifest`、`/incognito` 临时无记忆会话、LLM + 确定性事件时间抽取、`summary_enabled` 与 `allow_tool_forwarding` 均已落地。）

## 明确边界

- 记忆不是安全边界。同 UID 且可访问文件系统的进程可以绕过应用层。
- 账本中的 `applied` 只表示主库阶段完成，不代表所有外部副本已删除。
- `legacy_closed` 表示义务不再阻塞记忆，不代表已验证删除。
- 群聊/公开会话看不到私密记忆，但渠道的 `allow_from` 是访问控制，不是记忆权限。
- `budget_tokens=0` 不是可靠的关闭记忆方式；请使用显式启用与权限控制。
- `allowed_chat_recipients` 为空是兼容模式，不是严格默认拒绝。
- 模型抽取、语义检索、主动联系与域路由全部 opt-in、默认关闭；开启语义检索会把记忆文本发送给所配置的 Embedding Provider。未路由会话留在隔离的 `legacy_unassigned` 域；路由到未注册的域时记忆保持该域隔离，不回退全库视图。
- 模型抽取只写 `profile`/`episodic` 层，`review_required` 时全部候选进入审核；语义检索开启后扫描全部已存向量（万级无感，十万级需评估主机内存）；主动联系共享每日上限与话题冷却、群聊/公开渠道跳过，到期只生成提醒候选、不判违约。
- 域没有自己的 active persona 时回退 `legacy_unassigned` 全局默认。0.9.20 的 QQ 传输层（GoQQBot）已于 2026-12-07 完成部署验证：上线后 10 小时窗口内 4004/9005 错误为 0（部署前 12-06 全天为 4004×19、9005×42），QQ API 连接保持 ESTABLISHED。
- **更新器信任边界**：更新只指向官方 `wenyinos/picoclaw` 仓库（`stable`/`nightly`；Dashboard API 固定替换 `picoclaw-launcher`，拒绝自定义 `url`/`binary`）。校验要求匹配的 SHA-256 与匹配平台/架构的制品。当前不包含发布者签名校验。CLI 自定义 HTTPS 源仍需 `--allow-custom-source` 与校验和。
- **Dashboard 暴露面**：Launcher 默认绑定回环地址；`-public`/`-host` 或 `PICOCLAW_LAUNCHER_HOST` 属于显式暴露。首次设置密码需要本机一次性令牌（`$PICOCLAW_HOME/launcher-setup-token` 或 `PICOCLAW_LAUNCHER_SETUP_TOKEN`），不是 `PICOCLAW_LAUNCHER_TOKEN`。
- **Docker 本地构建链**：Compose 从本仓库构建本地 `picoclaw-local:agent/gateway/launcher` 镜像，不再拉取上游镜像。可通过 `PICOCLAW_VERSION`/`PICOCLAW_GIT_COMMIT`/`PICOCLAW_BUILD_TIME` 注入 `VERSION`/`GIT_COMMIT`/`BUILD_TIME`，并用 `picoclaw version` 或启动器版本显示核验。
- **图片输入**：未知/不支持的图片格式、损坏图片以及头尺寸超过单边 16384 px、单图 40 MP 或每回合 80 MP 的图片会在完整解码前被拒绝，不回退原图。
- **渠道加固边界**：Email 需要可信 `authserv_id` 与对齐的 DMARC/DKIM/SPF；MQTT 始终校验 TLS 链与主机名；企业微信应用只接受加密回调；MaixCam 要求 HMAC 设备认证并定向回复；LINE 出站仅文本，调用图片/语音会明确拒绝。
- **工具链/文档站**：Docusaurus 站点要求 Node.js >=22；Dashboard 前端按 `web/frontend/package.json` 使用 pnpm。

## 如何跟踪变更

- [更新日志](./changelog.md)：版本级变更。
- [GitHub Releases](https://github.com/wenyinos/picoclaw/releases)：二进制与发布说明。
- [长期记忆](/docs/memory)：记忆契约。
- Wave 2–4 后续增强路线图：见仓库内 `docs/design/enhancement-roadmap-followup.zh.md`。
