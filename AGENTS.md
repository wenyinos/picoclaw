# PicoClaw 项目工作区指令

本文件是 PicoClaw 仓库的工程规范，供人和 AI 代理共同遵守。与全局 `~/.zcode/AGENTS.md` 同时生效；冲突时以更具体、更严格的本文件为准。

**本次核查基线：1.3.5，代码以本地 1.3.5 提交（`957b6645`）为准，主分支 `main`；主库 Schema v4，0.7.26 引入的「数据库修复」一次性升级向导仍保留且不改变主库版本。0.9.15 增加四项可选记忆能力（LLM 抽取、主动联系、语义检索、多域路由），全部默认关闭。0.9.16 补齐 memory 工具的语义检索与 persona 按域隔离。0.9.20 将 QQ 传输层替换为 GoQQBot v0.3.0（botgo 仅保留 dto/options 纯类型）。0.9.21 新增后台 Agent 全局温度设置（`agents.defaults.temperature`）与 `memory` search 的 `limit` 支持。0.9.30 新增默认关闭的伴侣状态（助手情绪、关系阶段、关系里程碑）、知乎站内搜索/热榜/直答/知识库/小工具（复用 `tools.web.zhihu_search.access_secret`），并把工具页改为私聊/群聊双开关（硬件默认关闭，skills/MCP 强制私聊）。0.9.31 新增 Voice Studio（阿里云伶鹊）语音渠道（平台原点映射 `/v1/tts/synthesize`、平台音色 ID（系统音色或克隆音色）、preset/style 模式，音色克隆在平台控制台完成，PicoClaw 不上传参考音频）。0.9.32 新增后台「最大并行会话数」（`agents.defaults.max_parallel_turns`，1–8）与记忆页「创建索引」手动语义索引回填（`entry_embeddings` 表缺失时拒绝执行），并修复 `memory.embedding_model` 别名解析为真实模型 ID。0.9.33 重构长期记忆检索：可选分块表 `entry_embedding_chunks`、查询类型分流与 BM25、`semantic_min_similarity`/`retrieval_min_score` 下限、MMR 与 realm/profile 配额，以及规则版查询理解。0.9.35 在上线反馈后加固证据门槛与分数下限（`semantic_min_similarity` 默认 0.50、短关键词 0.15）、时间数量查询、块片段返回、整条向量兜底降权和 profile/realm 排序，并把记忆页迁移/修复合并为「数据库维护」、增加保存后重启按钮。** 该基线用于说明实现状态，不是后续任务可以跳过源码核对的依据。

1.1.3 **增加记忆备份/还原与整机迁移**。记忆备份位于 `<memory>/backups/memory-backup-*.tar.gz`，先合并 WAL，再用 `VACUUM INTO` 生成 `memory.db` + `forget-ledger.db` 快照，写入后回读校验，按 `memory.backup_retention`（默认 2）轮转；可选 `memory.backup_auto_enabled` / `backup_interval_hours` 由 gateway 定时创建记忆库备份。还原采用排队 + 启动前应用：记忆还原在打开 Store 前应用，整机还原在读取配置前由 launcher 应用；当前文件移动到 `pre-*-restore-*`，失败自动回滚；支持取消、最近还原报告与恢复健康状态。整机归档位于 `PICOCLAW_HOME/backups/full-backup-*.tar.gz`，含配置、`.security.yml`、launcher 登录库、模型目录、home state/skills 与 workspace；排除 logs/cache/media/runtime-user-env/嵌套备份，要求 `memory.db_path` 位于 workspace 内。launcher/gateway/CLI 通过跨进程锁串行化操作。CLI 为 `memory backup [--full]`、`list-backups [--full]`、`restore ... [--apply]`、`cancel-restore [--full]`；模型工具只能创建/列出记忆备份并预览还原。主库 Schema v4、配置 Schema v3 不变。

1.1.2 **彻底删除 SILK 出站功能并恢复 MP3 发送**。1.1.0/1.1.1 曾加入 `pkg/audio/silk`、`voice_silk_enabled` 与 `voice_max_seconds`，但实测不可用：go-silk 输出的码流虽可被 SILK 解码器解码，QQ 客户端仍无法播放；同一 PCM 下与 dsh-im 使用的 silk-wasm 参考实现相比，文件更小、电平低约 4.6 dB、码率约 18 kbps vs 27 kbps。微信 iLink 的 bot 方向 `voice_item` 会被平台静默丢弃（API 返回 0，客户端无气泡），官方插件也从不发送 VOICE。因此 1.1.2 删除整个 SILK 包、QQ/微信转换代码、前端开关与示例字段；QQ 恢复发送原始 MP3（`file_type=3`，平台文档支持），微信恢复把 TTS MP3 作为完整文件附件发送。已发布的 `voice_silk_enabled`/`voice_max_seconds` JSON 字段保留为 Deprecated 并忽略，以保证旧 `config.json` 仍可加载。主库与配置 Schema 不变。**禁止重新引入 SILK 出站，除非改用 silk-wasm 等价编码器并在真实 QQ/微信客户端完成播放验收；不得仅凭“SILK 文件可解码”宣称可用。**

1.1.0 在 1.0.1 基础上完成 IM 补全：P0 出站可靠性（工具调用原文防护 + `<workspace>/state/outbound-failed.json` outbox）、`agents.defaults.bot_language` 五语言固定命令/菜单文案，以及 P1 渠道能力（Telegram 分域白名单、飞书话题/命令面板/助手中心卡、钉钉 `reply_format`/`card_menu`、WhatsApp LID 自聊、每 bot `agent_id`/`alias` 与连接测试）。主库 Schema 仍为 v4，配置 Schema 仍为 v3；默认构建标签为 `stdjson,goolm`。飞书/钉钉/WhatsApp 的 P1 行为由单元/协议测试覆盖，真实租户验收仍待部署环境完成；连接测试是凭证/连通性探测，不发送聊天消息。1.0.1 的 Matrix E2EE 支持加密的 text/notice 与媒体（AES-256-CTR，事件携带 `file` 对象），设备验证、密钥备份/SSSS、交叉签名 UI 仍未提供；Office Connector 不属于 IM 范围。

1.1.5 **安全与可靠性整改（基于 `d165d3e1` 审查的 66 项 P1/P2/P3，已随 1.1.5 发布）**：仍以主库 Schema v4、配置 Schema v3 为边界，未恢复旧迁移链或新增 SILK。新增硬约束包括：记忆备份主库+账本同逻辑时点快照与 manifest 配对证明。活动账本缺失/损坏/不可读、义务不齐时常规还原 fail closed，灾备替换仅 owner 可用并要求 `REPLACE-UNVERIFIED-MEMORY-LEDGER` / `REPLACE-UNVERIFIED-FULL-INSTALL`，不是常规 CLI/仪表盘开关。清理租约 fencing，`running + root_no_match` 不得记为 `verified_absent`。恢复健康 `applied_unverified` 保持未就绪。整机归档解压有累计预算、回滚按清单逆序且拒绝路径重叠/跨文件系统。出站发送只有 `confirmed` 算成功，outbox 不自动重放 `unknown/partial`。心跳仅 private/direct，Evolution 外部 LLM 默认关闭并需 `evolution.llm_allowed_receivers`。Dashboard 首设需 `launcher-setup-token`/`PICOCLAW_LAUNCHER_SETUP_TOKEN`，会话由服务端吊销。更新器只接受官方仓库与固定目标，当前仅强制 SHA-256 校验，不包含发布者签名校验或公钥注入。语音清理只匹配 `tts-*.mp3`，`.silk` 保留；真实租户/平台仍需部署环境验收。
1.1.6 **配置与 Cron 跨进程并发修复**：配置写锁使用独立命名空间 `config-write:<canonical path>`，不再与运行中 Gateway 长期持有的 `config.json` 共享数据锁冲突；配置写锁目录为配置文件同目录的 `.locks`（默认仍是 `PICOCLAW_HOME/.locks`），`LoadConfig` 获取共享配置读锁，`config.json`/`.security.yml` 先复制备份再原子 rename 覆盖，失败回滚；全量备份/还原与配置写锁协调。`CronService` 对 `<workspace>/cron/jobs.json` 的读改写使用跨进程文件锁（`<workspace>/cron/.locks`），持锁后重新加载磁盘最新任务再合并修改，整机备份排除该锁目录。主库 Schema v4、配置 Schema v3 不变，不新增配置字段。

1.1.7 **Web 渠道 boundary 提案审批**：新增 `memory.boundary_proposal_channels`（默认 `["pico"]`，仅 Pico 类型 Web 聊天，显式 `[]` 禁用）。模型 `add`/`correct` 命中 boundary 或 `supersedes_id` 指向 boundary 时只写 `memory_change_plans` 的 pending `boundary_add`/`boundary_correct`（24 小时过期），不进入提示词；owner 在「记忆 → 治理与运行 → 边界变更提案」批准/拒绝，批准时校验 payload digest 与 `row_revision` 后才写 `entries`。IM/模型/CLI 不能批准；直接 chat boundary 写入仍拒绝。主库 Schema v4、配置 Schema v3 不变，无迁移。前端全量 Prettier 与记忆页 hooks 告警清理。

1.2.0 **全仓代码审查全面整改与工程质量升级（17 笔整改提交，Phase 1 → Phase 5，1.2.5 继续保留）**：主库 Schema v4、配置 Schema v3 不变，无需迁移，未删除/重命名任何已发布 JSON 配置字段，未引入 SILK 出站编码。安全、隐私与治理方面，完成多 Bot 脱敏、`IPAllowlist` 外移、认证库 `0600` 与 setup 限流、`ExecTool`/bwrap/SSRF/Seahorse DAG/Egress 闭环，以及前端 XSS 防护与 `launcherFetch`。并发与可靠性方面，解除死锁、修复竞态与闭通道 panic，修正 Gateway 启停序与热重载防双跑，完善 `CronService` 与 `outbound_outbox`，将 `resourcelock` 非 Unix/Windows 兜底改为 fail-closed，并完成 1.1.6 合规闭环、消除 7 处 `copylocks`。性能方面，完成后端与前端优化（入口主包 `956.26 kB` → `561.73 kB`）。架构与工程质量方面，将 19 个超千行 Go 文件拆为 61 个子模块，实现 `go vet` 0 告警与高价值 `golangci-lint` 清零，迁移 `gomodguard_v2` 并升级 CI/Makefile/Dockerfile 门禁，同时新增 `pkg/tokenizer` 单测和零新依赖 Node 原生前端纯逻辑单测（34 用例）。

1.2.5 **可选 Bilibili / 小红书 CLI 工具**：新增 `bilibili`（`bili`，`uv tool install bilibili-cli`）与 `xiaohongshu`（`xhs`，`uv tool install xiaohongshu-cli`）两个原生工具，默认禁用；工具页各一张卡片，命令不在 gateway `PATH` 时显示阻塞原因 `requires_bili_cli` / `requires_xhs_cli`，卡片描述注明需先安装命令行工具。工具内部用固定 argv 直接调用 CLI，不经过 `exec` 工具、无 shell；只读动作在私聊和群聊均可用，`login`/`logout` 及所有写入/删除动作仅私聊，删除类需 `confirm=true`；本地文件参数限制在 workspace 内，`bilibili audio` 输出固定到 `<workspace>/media/bilibili-audio-*`（默认切分模式另需选装 `bilibili-cli[audio]` 的 PyAV，`no_split` 不需要）。`login` 支持 `method=qrcode`（二维码 PNG 发到聊天、后台轮询后发固定通知、不唤醒模型、全局同一时间仅一个登录进程）与 `method=cookies`（写入 `~/.bilibili-cli/credential.json` 或 `~/.xiaohongshu-cli/cookies.json` 并 `status` 校验，失败恢复旧文件）；凭证由 CLI 管理，结果与日志不回显 Cookie。不需要浏览器、Camoufox、Xvfb 或 ffmpeg。主库 Schema v4、配置 Schema v3 不变，无迁移，未新增依赖。

1.3.5 **Phase 1 → Phase 6 完整交付（基于 `81d9795b` → `957b6645`）**：主库 Schema v4、配置 Schema v3 不变（无迁移），0 新增依赖，严禁 SILK 出站，严守 S-4 不重加更新器签名校验。仅新增两处主库外独立存储扩展：独立遗忘账本 `forget-ledger.db` 的 `ledger_keys` 与 `origin_retractions`，以及独立 `<PICOCLAW_HOME>/state/token-usage.db`（`0600`）。
- **Phase 1**：`1A`（`5056a4a6`）按决策 1B 将 `protocol == "anthropic"` 统一切换至原生 `pkg/providers/anthropic_messages`（流式 SSE/系统提示缓存/媒体/Thinking，`alibaba-coding-anthropic` 默认 `DisablePromptCache: true`）、Gemini `CachedContentTokenCount`、流式冷却持久化（`<workspace>/state/provider-cooldown.json`）；`1B`（`66eb40e6`）`web_fetch` 非 UTF-8 解码、零依赖 OOXML `read_office` 工具、Whisper ASR 与 OpenAI TTS（默认 MP3）渠道接入及 5 语言 UI。
- **Phase 2**：`2A`（`17cff587`）Seahorse `ContextManagerConfig` 与 `short_compaction` 异步 `sessionKey` 修复、Evolution cleaner（`resourcelock`）及多后端回执去重、`/incognito` 无痕会话模式（阻断 5 处记忆写入面）；`2B`（`f8b818aa`）零迁移多域 `relationship_state`（`d:<domain_id>:<raw_key>`）与解除多域 `capsule` fail-closed（含抗枚举）；`2C`（`8d0ba031`）独立账本 `ledger_keys` 多密钥轮换与 `origin_retractions` 来源撤回表、`rotate-ledger-key` CLI、跨备份同步与对账。
- **Phase 3**：`3A`（`391aaed6`）完整持久 `MemoryUseManifest` 写入 `memory_dependencies`（`used_in`）；`3B`（`d63916cc`）LLM/确定性事件时间抽取、严格 `validateTemporalInput` 与 `memory` 工具时间参数；`3C`（`f7c6a8e7`）自动主题聚类建议（`/api/memory/clusters/suggest`、`/approve`）、共同经历时间线（`/api/memory/timeline`）、`summary_enabled` 外部摘要接线、基于清单的 `allow_tool_forwarding` 防泄露守卫（决策 2A）。
- **Phase 4**：`4A`（`890adb41`、`4a233c7a`）Cron `gronx`/IANA 时区校验、`RunJobNow`、环形执行历史（上限 20）、持久化 `TodoTool`（`<workspace>/state/todos.json`）、Outbox `resourcelock` + 指数退避后台重放 + `/outbox`、4 渠道 `MediaResultSender`（Discord/Telegram/飞书/微信）、统一 `IdentityLinks` 与 `/whoami`；`4B`（`e560c416`）下沉共享校验/探测（`pkg/config/validate.go`、`pkg/channels/probe`、`pkg/providers/probe.go`）并补齐无头运维 CLI（`config validate|show`、`doctor`、`gateway status|reload|stop`、`channel list|test`、`model test|remove`、`memory backfill-embeddings|search`）。
- **Phase 5**：`5A`（`77f028f4`）独立 `token-usage.db`、15 处 LLM 调用点接线与 `UsageBudgetConfig` 熔断、Gateway 认证 SSE（`/api/internal/events/stream`、`/api/internal/logs/stream`、`/api/internal/usage/summary`，解除写超时 + 15s 心跳）及 Launcher SSE 代理与观测页；`5B`（`23c64fc7`）Updater 回滚（严守 S-4，修复 X-7）、备份归档下载/上传、`/api/memory/export` 附件头与筛选、动态 `/ready`、`POST /api/gateway/reload`、`GET /api/system/isolation`、MCP `ToolListChangedHandler` 动态刷新与 `.artifacts/mcp/` TTL 清理；`5C`（`212ed6cd`）Pico Web `site.webmanifest` 修复、token `usage` 展示、非图片附件上传、会话搜索/重命名/导出/分叉/截断（`POST /api/internal/session/reset`）、`PicoChannel` 实现 `ApprovalPrompter`/`ApprovalCleaner`（`kind: "approval"`、`POST /pico/approval` 与 WS `approval.resolve`，规避 `typing.stop`，重连重放）。
- **Phase 6**：`6A`（`39b3fdd9`）勿扰时段（`HeartbeatConfig.QuietHours`）、`memory` 工具 `propose_commitment`/`list_commitments`、生日/纪念日年度循环扫描（`proactive_anniversary_advance_days` 默认 3 天）、多目标私聊主动关怀；`6B`（`28f27636`）沟通偏好提案审批（复用 `memory_change_plans` `preference_add`/`preference_correct`，绝不走 Evolution）、修复纯图 `HasAttachments`/`ConversationDepth`/`llm_media.go` 与 `/btw` 媒体路由（含引用图片 `HasReplyMedia`）、可选情感/复杂意图路由权重（`intent_routing_enabled` 默认关闭）。
- **CI 修复与验证**：`e7277c26`/`957b6645` 修复 `launcherFetch` 漏导入、多实例凭证校验、账本 `key_id` 篡改拦截、10 位秒级时间戳范围校验与 `splitProbeModel` 前缀剥离；PR CI `51950761571`（6/6 success，含 8 核心包 `-race`）、`build` `51950761153`（success）、`Deploy Pages` `51948965326`（success）。Wave 4.3 长期扩展池、未接入引用消息的 7 个渠道及真机验收仍待后续。

1.3.1 **DeepSeek 图片搜索/以图搜图与 IM 引用消息统一语义层**：`send_image` 新增 DeepSeek `text_to_image` 与 `image_to_image`，复用 `tools.web.deepseek_search`；新增 `image` 参数，支持公网 URL、`media://` 引用和 workspace 本地路径，本地图片以 Base64 提交。文本搜图支持 Tavily、SerpAPI 和 DeepSeek，以图搜图仅 DeepSeek；Tavily 不支持，SerpAPI 以图搜图未接入。IM 侧新增 `ReplyReference` 与 `<im_reply_to>` Prompt 块，QQ 原生（群聊/C2C）、企业微信 AI Bot、微信个人号、WhatsApp Native、Telegram、Discord、飞书统一接入；引用图片下载并进入现有图片输入流程，文件/语音/视频仅保留类型与名称摘要，引用内容不进入 `msg.Content`、不影响命令/审批/问题回答/批量输入。Slack、OneBot、Matrix、钉钉、企业微信自建应用、Email、LINE 暂不支持，记录于 `docs/design/im-reply-reference-followup.zh.md`。主库 Schema v4、配置 Schema v3 不变，无迁移、无新增配置字段与依赖。

1.3.0 **Wave 1 完整交付（DM 配对码、命令作用域、原生审批按钮、群历史/企微多实例/并发收口、WebP/BMP 解码与生图提示词回发）**：
新增可选渠道字段 `dm_policy`（默认 `"pairing"`，支持 `"pairing"` / `"allowlist"` / `"open"`；豁免 `pico`/`pico_client`/`maixcam`/`mqtt`/`slack_webhook`/`teams_webhook`），状态存 `PICOCLAW_HOME/state/pairing.json`（`0600` + `resourcelock` + `mtime` 热重载），19 个 IM 渠道入口前置拦截陌生私聊并返回 5 语言引导文案，仅在 Dashboard 渠道页批准/拒绝/撤销。内建 `DirectOnly` 拦截 14 个高危/跨会话命令（保留 `/status`、`/reasoning` 群聊可用），封堵 `/use` 与空 `ChatType` 旁路，Telegram 分作用域注册命令且飞书/QQ/钉钉/企微群菜单隐藏。工具审批扩展 `ApprovalPrompter.SendApproval(..., summary string)` + `ApprovalCleaner`（白名单参数键脱敏摘要 + `byChat` FIFO 队列），修复上下文丢失/WeCom 提前终结轮次/Discord 超时泄漏，新增 Telegram/飞书/QQ 原生审批按钮（统一经 `PublishDirectInbound` 投递；Pico Web 审批按钮拆至 Wave 3.4）。Telegram/Discord/Slack/飞书/QQ/钉钉/`whatsapp_native` 在 `ShouldRespondInGroup` 早退前旁路归档群历史，解除 `grouphistory/store.go` 7 通道硬编码并撤掉 `weixin` 误声明；修复 `wecom`/`wecomapp` 实例隔离与群触发，收口审计遗留 C-2（`resourcelock` `ReleaseErr`）、C-4（`cron` `runningJobs` + `commitStoreLocked`）、G-4/G-5/G-10（共享 `BoundedCache`）。引入官方依赖 `golang.org/x/image v0.49.0`（`webp`/`bmp` 子包）打通静态 WebP/BMP 解码与入站校验，BMP 发模型前强制转码 JPEG（动画 WebP 仍 fail-closed 回退）；`generate_image` 调用生图 Provider 前先将润色提示词回发原渠道（10 秒超时，失败不阻断）。主库 Schema v4、配置 Schema v3 不变，无迁移，严禁 SILK 出站，保持 S-4 不重加更新器签名。

1.2.7 **Agnes 图片渠道、提示词润色、图片缓存清理与审计整改**：
新增 `agnes` 图片 Provider（`https://apihub.agnes-ai.cn/v1/images/generations`，`agnes-image-2.5-flash`，`size` 1K–4K 默认 2K），与 `teleai` 通过 `tools.generate_image.active_provider` 切换；`generate_image` 在调用图片 Provider 前用当前 Agent 文本模型润色提示词（展开对象/人物/概念，超时 20 秒、失败回退原词）；生成图片改用 `generate-image-*` 缓存前缀，可经 `POST /api/tools/image-cache/clean` 手动清理超过 1 分钟的普通图片文件。语音识别切换为 TeleAI 短语音 2202011（移除公网媒体桥）并新增 MiMo ASR `mimo-v2.5-asr`，设置合并到「语音 → 语音识别」卡片。合入代码审计整改（pinned_core 守卫、boundary supersede fail-closed、/reload fail-closed、/health PID 仅认证返回、配置/安全文件严格校验、日志权限、Docker 非 root、CI 门禁、Cron/PID/媒体清理/可观测性等）与聊天列表虚拟化（`@tanstack/react-virtual`）、五语言文案补齐。未处理审计项记录于 `docs/design/code-audit-remediation-followup.zh.md`。主库 Schema v4、配置 Schema v3 不变，无迁移。

1.2.6 **可选 TeleAI 图片生成与语音识别工具**：新增 `generate_image`（默认接入 TeleAI Xing-Image2.0，1–4 张、7 种宽高比、4 档质量）与 `transcribe_audio`（默认接入 TeleAI 短语音识别 2202011，可选内置 MiMo ASR `mimo-v2.5-asr`；本地音频经 ffmpeg 解码/转换后提交），均默认禁用且默认私聊专属；图片 Provider 配置在「工具 → 图片生成」页，语音识别 Provider 配置在「语音 → 语音识别」卡片，均可编辑 `active_provider` + `providers.<id>` 的 base URL、路径、模型、超时等，Provider 默认预填 TeleAI。凭据 `api_key`/`app_id` 只写入 `.security.yml`，后台 GET 只返回 `api_key_set`/`app_id_set` 并支持显式清除；未配置时卡片显示 `requires_image_provider` / `requires_asr_provider`。默认总超时 600 秒（60–1800）；短语音接口单次 1 分钟/4 MiB Base64，较长音频自动切片；本地与入站转写需安装 ffmpeg。`file_path`/`query_path`/`stream_path`/`public_base_url`/`poll_interval_seconds` 仅为兼容 1.2.6 旧配置保留并忽略。主库 Schema v4、配置 Schema v3 不变，无迁移；未新增 Go/前端依赖。



## 0. 开始工作前

- 先核对当前分支、HEAD、上游和工作区 diff；保留用户已有的修改，不根据压缩对话、旧版本号或旧设计结论假定当前状态。发现基线变化先说明，不回退代码去迁就旧方案。
- 根 `AGENTS.md` 是开发指令；`workspace/AGENT.md` 是随包分发的运行时模板。两者用途不同，不把仓库指令、审批信息或本机开发路径写入助手的运行时人格。
- 实现事实以当前源码、配置/命令定义和实际验证结果核实；本文件的安全硬约束不因代码尚有旁路而放宽。必须区分“已实现”“工程约束”“已知差异/待实现”，并在交付中给出来源或验证证据。
- `docs/design/` 下的历史设计文档仅用于追溯需求，不能单凭其中的“已实施”清单宣称当前实现完整，也不能据此自动恢复旧迁移链、增加 Schema v5/v6 或扩大外发授权。
- 开始非小改动前列出范围、依赖、风险、回滚及验证点；任务只要求分析/文档时，不顺带实施功能、修改真实配置、启动 gateway 或执行迁移。
- 网络、仓库外写入、Git 元数据操作依照当前工具权限申请；不通过更换代理、关闭安全检查或扩大文件权限绕过授权。
- **禁止本地编译（最高优先级，覆盖下文 2.1/2.3 节本地编译与单测要求）**：后续除非用户明确要求，禁止在本机执行 `go build`、`go test`、`make build` 等本地编译与测试命令；本地仅做只读源码核查、纯语法/格式检查（如 `gofmt -e`、`git --no-pager diff --check`）以及 `golangci-lint`（`run` / `fmt`）静态检查，完整构建与单测统一推送到 GitHub 跑 CI。

---

## 1. 项目概览

PicoClaw 是一个自托管的个人 AI 助手/虚拟伴侣运行时：Go 核心以单二进制运行，Launcher/Dashboard 有独立二进制及前端嵌入构建；数据落在本地 SQLite 与 JSONL，前端使用 React + TypeScript。

**技术栈**

| 层 | 技术 |
|---|---|
| 后端 | 最低工具链以 `go.mod` 为准，当前 Go 1.27.5；Cobra CLI、modernc.org/sqlite（默认无 CGO） |
| 存储 | SQLite（WAL）、JSONL 会话、独立遗忘账本 |
| 前端 | React 19、TypeScript、Vite、Tailwind、Radix UI；Node/pnpm 以 `web/frontend/package.json` 为准 |
| 渠道 | 微信 / QQ / pico / WebSocket / Discord 等适配器 |
| 模型 | OpenAI 兼容、Anthropic、Codex 等 Provider + fallback 链 |

**关键目录**

```text
cmd/picoclaw/                  CLI 入口（internal/memory 为记忆子命令）
pkg/memstore/                  长期记忆核心：schema、迁移、治理、检索、账本、任务
pkg/statebackup/               整机迁移归档：配置/密钥/workspace、SQLite 快照与启动前还原
pkg/agent/                     Agent 主循环、prompt 装配、pipeline、记忆运行时
pkg/tools/                     模型工具（memory 工具在 memory.go）
pkg/tools/shared/              工具请求上下文（channel/chat/session/scope）
pkg/session/                   会话抽象与 JSONL 后端适配
pkg/memory/                    JSONL 会话存储（Agent 会话历史）
pkg/seahorse/                  消息/摘要存储与 FTS
pkg/identity/                  channel:id 规范化身份
web/backend/api/               Dashboard HTTP API（含 /api/memory）
web/frontend/                  React 前端（/memory 页面）
docs/                          用户文档、参考、设计、发布说明（中英双语）
```

**常用源码入口**

| 修改领域 | 优先核对 |
|---|---|
| 迁移与备份 | `pkg/memstore/migrate.go`、`store.go`、`migrate_test.go` |
| 写入/审批与域 | `pkg/memstore/service.go`、`governance.go`、`domain.go` |
| 召回与上下文 | `pkg/memstore/retrieve.go`、`fts.go`、`relation.go`、`pkg/agent/context.go` |
| 遗忘与会话清理 | `pkg/memstore/ledger.go`、`cleanup.go`、`pkg/memory/cleaner.go` |
| 实际模型发送 | `pkg/agent/egress.go`、`pipeline_llm.go`、`pipeline_streaming.go` |
| 管理入口与契约 | `cmd/picoclaw/internal/memory/command.go`、`web/backend/api/memory.go`、前端 `memory-api.ts` |

---

## 2. 构建、测试与运行

### 2.1 Go 与交付产物

普通开发检查使用默认构建标签；特殊平台以对应 Makefile 目标为准：

```sh
go build -tags 'stdjson,goolm' ./...
go test -tags 'stdjson,goolm' ./pkg/memstore -count=1 -timeout=120s
```

- `stdjson`：标准库 JSON。默认 `GO_BUILD_TAGS=stdjson`；Android 等专用目标有不同标签，不能机械覆盖。
- 根 Makefile 默认 `CGO_ENABLED=0`、`GOTOOLCHAIN=local`，旧工具链应先升级，不依赖自动下载；Darwin Launcher 等平台目标可能需要 CGO。
- `go build ./...` 是包编译检查，不等于生成完整发布资产。根目录 `make build` 生成核心，`make build-launcher` 生成 Launcher；生成/嵌入流程以根 `Makefile` 与 `web/Makefile` 为准。
- race 必须使用兼容平台及 C 工具链，例如 `CGO_ENABLED=1 go test -race -tags 'stdjson,goolm' ./pkg/memstore -count=1 -timeout=5m`；不能沿用默认 CGO=0 并声称跑过 race。
- 下载依赖需要获准的网络/缓存权限。若使用本机 `127.0.0.1:7890` 代理，先确认可用及访问权限，不改写用户代理配置或回显凭据；可选 `go-sqlite3` 的 C 编译 warning 与真正编译错误要分开判断。

### 2.2 前端

遵循 `web/frontend/package.json` 的 `packageManager` 和 `engines`：当前 pnpm **10.33.0**，Node 支持 `^20.19.0 || ^22.13.0 || >=24`，建议与 CI 一致使用满足约束的 Node 22。

在 `web/frontend` 执行：

```sh
pnpm install --frozen-lockfile
pnpm run lint
pnpm run build
pnpm run format
```

- 已安装且锁文件未变时不必重复安装；不能为安装成功顺手升级依赖或修改 `pnpm-lock.yaml`。
- `lint` 是 ESLint，`build` 是 `tsc -b && vite build`，`format` 是 `prettier --check`。`pnpm run check` 则会执行 `prettier --write` 与 `eslint --fix`，不是只读检查。
- 普通前端 `build` 不更新后端嵌入目录；需重建嵌入资源时使用 `pnpm run build:backend`，它会清空并重建 `web/backend/dist`。不要把生成资产当作无关源码提交。
- 现已提供零新依赖的 Node 原生 `node:test` 前端纯逻辑单测（`web/frontend/tests/`，34 用例），通过 `pnpm run test` 运行；目前仍无 E2E 测试脚本，新增测试框架属于独立工作，需单独确认。

### 2.3 按范围验证

| 改动范围 | 最低验证路径 |
|---|---|
| 仅工程指令/Markdown 文档 | `git --no-pager diff --check`、`make lint-docs`，另核对相关命令、路径、链接和现状说明；不因此自动跑业务构建或迁移 |
| memstore 治理/迁移/检索 | 上述目标包 `go test`；使用临时 SQLite、合成 fixture、最终结果与副作用断言 |
| agent、工具、身份、会话联动 | 在 memstore 测试之外，按影响运行 `./pkg/agent`、`./pkg/tools`、`./pkg/tools/shared`、`./pkg/identity`、`./pkg/session`、`./pkg/memory`、`./pkg/seahorse` 的带标签测试 |
| API/CLI | 增加 `./web/backend/api`、`./cmd/picoclaw/internal/memory` 的带标签测试及真实请求/命令契约验证 |
| 前端代码、依赖或构建配置 | `pnpm run lint`、`pnpm run build`；改格式时再查 `pnpm run format`，必要时人工 UI smoke |
| 并发、恢复、发布 | 按影响追加 race、真实临时文件恢复/故障注入；正式发布另走第 7 节门禁 |

- 测试应控制时钟、时区和随机种子；不要用固定日期生成短 TTL，再按真实日期读取。检索/benchmark 要断言实际存量与最终命中，不把 Add 次数当规模。
- `make check` 包含依赖下载和格式化；`make fmt`、`make fix`、前端 `check` 会改文件。根 `make test` 还会调用 Web 检查；Docker 集成测试用 `make integration-test`，需要 Docker Compose。执行前先确认范围和副作用。
- 纯文档任务可只做文档验证；不能以 docs lint 代替业务测试，也不能把既有失败藏起来。记录实际执行命令、通过/失败/未运行及原因；超时或中止不算通过。
- **Go 改动提交前必须运行与 CI 一致的 `golangci-lint` 门禁**（`release.yml`/`pr.yml` 使用 v2.16.0，本地版本不同时先确认结果一致；不得只跑 `go build` 或 `gofmt`）：
  - 改动区间基线：`golangci-lint run --build-tags=stdjson,goolm --new-from-rev=v<上一发布tag>`（例如 v1.2.5）。
  - 全仓严格规则：`golangci-lint run --no-config --build-tags=stdjson,goolm --default=none --enable=rowserrcheck,ineffassign,wastedassign,unused,nosprintfhostport,unconvert,musttag --new-from-rev=v<上一发布tag>`。
  - 格式：`golangci-lint fmt`（gci/gofmt/gofumpt/goimports/golines）；格式化后只能暂存相关文件，不混入无关文件。
  - `golangci-lint` 有 `dupl`/`gci`/`golines`/`nilerr`/`predeclared`/`unused` 等默认 `enabled all` 规则；新增工具/代码必须本地清零后再提交 Push/Release。

### 2.4 运行与维护入口

`picoclaw gateway` 会使用真实运行目录，不作为文档检查或随手 smoke 命令。先用 `picoclaw memory --help` 或具体子命令的 `--help` 核对参数。

| 子命令 | 用途与副作用 |
|---|---|
| `inspect ID`、`audit`、`stats` | 检查数据；仍需确认访问的是获准的数据目录 |
| `migrate` | 显式备份/DDL/数据迁移，执行前需要数据操作授权 |
| `repair` | 可修复数据并进入显式迁移维护路径，不是只读诊断 |
| `forget ID` | 默认预览；`--yes` 才执行，不能由模型参数创造审批权限 |
| `replay-forget`、`cleanup` | 重放 eligible 删除/消费清理任务，均可能修改持久数据，不可当作查询命令；`cleanup` 在 backlog 或回执不完整时非零退出 |
| `requeue-job ID` | 仅 blocked/failed/cancelled cleanup；创建 successor 并把旧行标记 `superseded`，需 `--yes` |
| `recovery-status` | 只读就绪状态；未就绪（intent/cleanup 未决）时非零退出 |
| `import --from PATH` | 唯一读取旧 workspace 的入口，仅 CLI；HTTP 导入返回 410 |

不要在 shell 示例里用 `migrate | repair | ...` 表示“任选一个”；`|` 会真的启动管道，可能先执行迁移。

---

## 3. Go 代码规范

- 匹配现有风格：小函数、显式错误、保留 `%w` 错误链；memstore 错误使用 `fmt.Errorf("memstore: ...: %w", err)` 前缀，其他包遵循自身约定。
- 不引入新依赖，除非任务明确要求并说明理由。
- 不新增 service/repository 抽象层；`pkg/memstore` 已有 `MemoryService`（`service.go`）作为治理入口，Store 是仓储层，不要再套一层。
- 禁止 `any` 滥用：前端 TypeScript 禁用 `any`；Go 侧只在 JSON/attributes 边界使用 `map[string]any`。
- 异步 I/O 必须有错误反馈；不允许静默吞错（历史遗留的 `_ =` 只可在明确“尽力而为”的日志/统计路径使用）。
- 注释解释“为什么”，不解释“是什么”；不写 TODO 占位或 `// ... existing code`。
- 每个改动必须能追溯到用户需求；不顺手重构无关文件。

**SQLite 硬约束**

- `Open` 使用 `db.SetMaxOpenConns(1)`。**事务持有连接期间，禁止再调用 `s.db` 查询**（会死锁）；需要在事务前用 pre-plan 把列/表存在性算好，事务内只用 `tx`。
- schema 变更、数据修复、版本号写入必须在**同一事务**；`schema_version` 最后写。
- 在线主库备份用 `VACUUM INTO` 等 SQLite 一致性备份；不能复制运行中单个 `.db` 文件。文件级复制先停写、关闭连接并确认 WAL 已合并；单独做一次 checkpoint 不能防止随后仍有写者。主库快照不包含独立账本或会话副本。
- 数据目录 0700、敏感文件（`memory.db`、`forget-ledger.db`、配置）0600。
- FTS 触发器只监听内容列，避免 `use_count` 更新导致索引重建。

**配置兼容硬约束（0.7.3 事故教训）**

- 配置加载是严格未知字段校验（`pkg/config/diagnostics.go` 的 `collectUnknownJSONFields`）。**禁止删除任何已发布的 JSON 字段**：旧 `config.json` 会因 unknown field 直接加载失败，gateway 无法启动、systemd 反复重启。
- 废弃字段的正确做法：**保留字段定义并标注 Deprecated**；加载时清空值并记录一次性告警；语义切换通过新字段表达（如 `private_channels` → `private_channel_exclusions`）。
- 每次涉及配置字段的变更，必须补一条“上一版本写入的 config.json 仍可加载”的回归测试（参考 `TestLoadConfig_LegacyPrivateChannelsStillLoads`）。
- 发布说明中“忽略/兼容”的表述必须与实测行为一致：写“被忽略”前先验证旧配置真的能加载。

---

## 4. 记忆系统契约（必须遵守）

### 4.1 单一事实源

- 运行时长期事实来自受管 SQLite 主库，默认 `<workspace>/memory/memory.db`，实际按 `memory.db_path` 解析。`MEMORY.md`、日志、聊天摘要都不能充当长期事实源；旧 `MEMORY.md` 只允许通过 `memory import` 显式导入。
- 不存在文件记忆回退：不得恢复 `MEMORY.md`/每日笔记读取逻辑。
- 区分仓库目录、仓库内 `workspace/` 模板与用户运行目录。`PICOCLAW_HOME` 默认 `~/.picoclaw`；`PICOCLAW_CONFIG` 只覆盖配置文件位置，相对 workspace 按 Home 而非配置文件/仓库目录解析，相对 `db_path` 再按 workspace 解析。
- 可移植模板、导出及数据库定位元数据不得硬编码开发机绝对路径。用户运行配置可显式指定受支持的绝对 workspace；运行时解析出的绝对路径不等于应把该路径持久化进可移植证据或提交到仓库。

### 4.2 Schema 与迁移（0.7.2 起为硬约束）

1. **只保留 v3 → v4 单段迁移。** 不得恢复 v1 → v2 → v3 旧迁移链；v1/v2 数据库必须明确拒绝，并提示先用 0.6.x 升级到 v3。
2. **禁止在 `Open`/启动路径自动迁移或自愈业务 Schema。** 已有 v3 库或缺对象的 v4 库必须以故障关闭模式打开，受保护读写返回 `ErrMigrationRequired`。主入口是 `picoclaw memory migrate` 或仪表盘迁移页；`memory repair` 也能进入迁移维护路径，必须按显式数据变更对待。全新空库可直接初始化为 v4；未知/未来版本不得猜测修复。
   - `entry_embeddings`（0.9.15 语义检索）与 `entry_embedding_chunks`（0.9.33 分块语义检索）是**可选增量表**，不在启动缺对象门禁内：旧 v4 库缺失时正常打开、语义通道自动禁用，显式 migrate（迁移页或设置页内联按钮）幂等创建，`MigrationStatus.OptionalMigrations` 负责提示；不得把它们加入 `nonRepairableV4Tables` 或 `NeedsSchemaMigration` 的必需清单。
3. **迁移顺序固定：** 只读预检 → `VACUUM INTO` 备份 → 单事务 DDL/数据转换 → 最后写 `schema_version=4`。重复执行必须幂等，第二次零变更。
4. **迁移不得猜测归属。** 旧数据进入 `legacy_unassigned` 隔离域；`sources` 逐字段保留证据原文、模型、prompt 版本、置信度、确认标志与 `message_id`，缺失列才用显式默认值。
5. **备份/恢复必须保全独立账本及 HMAC 身份。** `forget-ledger.db` 当前与 `memory.db` 同目录、权限 0600，但主库 `VACUUM INTO` 不会包含它。恢复旧主库必须使用最新有效账本，不能拿旧账本覆盖最新墓碑；身份缺失/损坏时应故障关闭，不得静默换新身份。主库与账本没有共同原子事务，恢复后必须用 `ledger-verify` 核对身份并重放未完成的删除义务。
6. **文档一致性。** 前端、API 文案、guides、迁移参考与发布说明中不得再出现“v1/v2 → v3”的现行迁移描述；修改迁移行为必须同步 `docs/reference/memory-schema-v4.md`（及 `.zh.md`）、`docs/guides/memory*.md`、`CHANGELOG.md` 与 `docs/releases/`。
7. 迁移测试入口：`go test -tags 'stdjson,goolm' ./pkg/memstore -count=1 -timeout=120s`；用例见 `migrate_test.go`（v3 库必须 pending、受保护读写拒绝、显式迁移后可用、缺对象需再次显式迁移）。维护入口的预检/备份例外不构成完整恢复保证，必须用 `ledger-verify`、`recovery-status` 和恢复演练核对。
8. **0.7.26 一次性升级向导必须保持显式 owner 操作。** 入口是 `/memory` →「数据库修复」：只读预览 → `confirm=true` → 备份主库+账本 → Schema/默认域修复 → 历史 `cancelled/blocked/failed` cleanup 结案 → 重新计算恢复状态 → 返回 `restart_required=true`。不得在 `Open`/启动时自动执行。无法验证的历史任务只能标记为 `legacy_closed` 并记录 `legacy_cleanup_unverified` 审计，不能标记 `done` 或宣称副本已验证删除；报告必须保留 `residual_risk`。pending/running cleanup、pending/blocked ledger intent、不支持/未来 Schema 和账本不可用时必须拒绝一次性完成，不能顺带结案。数据库 ready 不等于运行中的 gateway 已重新加载；页面和文档必须提示重启，且 `runRecoveryPreflight` 不得关闭 `OpenForWorkspace` 返回的共享 Store。

### 4.3 写入、去重与治理

- 所有入口（Web/API/CLI/工具/导入/抽取）必须遵守 `MemoryService` 的授权与治理语义；内部可复用 Store 治理方法，但 Store 不是完整的调用者授权边界，不能因方法可调用就暴露给模型或普通 API。不得新增旁路写 SQL。
- 去重身份按域隔离：唯一索引 `(domain_id, content_hash) WHERE status='active'`；模板折叠、近重合并、自动标量替换都限定同一 `domain_id`，不得跨域合并。
- 正文变更必须走 `Correct`（新版本 + 保留旧证据）；调用侧对 `Update` 只开放元数据白名单，不能假定底层已完全禁止正文更新。`pinned_core` 的正文/受众/作用域/状态/realm/layer 变更需要可信批准；模型自报 `force` 不构成批准。
- 用户确认必须绑定批准事件；不得用 `confidence >= 0.95` 或模型自述冒充确认。
- 模型工具只能预览永久遗忘，不能自批；审批计划带 `expected_revision`，变更后必须报冲突。确认、核心修改、遗忘的可信 actor/批准事件来自宿主，不能使用模型生成的 `Force`、`ForceStatus`、`BypassForgetTombstone` 或 confirmed 标志替代。boundary 变更的唯一例外是 Web 提案：只在 `memory.boundary_proposal_channels`（仅 Pico 类型 web chat，默认 `["pico"]`）中生成 pending `boundary_add`/`boundary_correct` 计划，必须由 owner 在 Dashboard 批准或拒绝，不能直接写 `entries`；`supersedes_id` 指向 boundary 也走同一提案路径。
- 渠道/chat/session/scope 必须从 `pkg/tools/shared` 的请求级上下文取得；查询或工具参数只能缩小权限。不要把管理查询 `Get/List/SearchEntries` 当成普通请求的自动鉴权入口。
- **来源事件必须由宿主生成。** 入站自动抽取（`pipeline_finalize.go`）和 `memory` 工具（`pkg/tools/memory.go`）用 `BuildOriginEventID` 生成稳定 `origin_event_id`，模型不能提供或覆盖。同一事实来自多条消息时保留多个 `sources`；`MarkOriginUnavailable` 只把来源标记不可用并重算支持度，没有其他来源的 entry 置为 `evidence_status=unsupported`、`freshness=stale`，不删除事实。
- **LLM 抽取（0.9.15，默认关闭）。** `llm_extraction_enabled` 打开后由 agent 侧调用模型产出结构化候选，必须与规则路径共用同一写入治理（去重、证据原文、origin event、audience=private）：`layer` 白名单仅 `profile`/`episodic`，数值裁剪 `[0,1]`，`review_required` 时全部候选进 pending，`SourceLLMInferred` + `sources.extraction_model/prompt_version` 记录溯源；调用或解析失败必须降级规则路径并写 `llm_fallback_rules` 回执，不得让 LLM 失败吞掉本轮抽取。规则闸（纯情绪短句、疑似台词/设定稿）必须在模型调用之前执行。
- **owner 写入口统一审计。** review/persona/审批等 owner 动作经 `MemoryService` 携带宿主 actor、request ID 与 reason code；不得在 API 层直接调用 Store 绕过审计。模型仍不能自批、创建可执行计划或直接修改 force/pinned；boundary 只能按上一条的 Web 提案路径进入 pending 审批。
- **旧 workspace 导入只允许 CLI。** HTTP `POST /api/memory/import` 固定返回 410；导入内容默认 `private`、`pending`、`legacy_unassigned`，由 owner 复核后再提升，不得由模型触发或读取宿主机任意路径。

### 4.4 遗忘与账本

- `Forget` 顺序：校验 → 独立 journal 写 pending（HMAC 选择器 + 目标清单 + request_id）→ **主库删除、摘要失效与 `forget_cleanup` 入队在同一主库事务提交** → 独立账本 `MarkApplied`。两个 SQLite 库没有共同原子事务，不能把 MarkApplied 与主库入队写成同一个事务。
- 账本不存正文；选择器用版本化 HMAC。`ReplayForget` 按账本重放，不依赖主库墓碑；`applied` 仅表示主库阶段，不等于会话、摘要、备份等外部副本全部清理。
- **Replay 只执行 eligible intent。** 默认只输出 preview；manifest v2 逐目标记录 `domain` 与 `expected_revision`，legacy manifest 没有 revision 时要求内容 HMAC digest proof。`blocked/unsupported/unapproved` intent 一律不执行；API 需 `confirm=true`，CLI 需 `--yes`。blocked/failed/cancelled cleanup 只能通过 `requeue-job` 创建 successor，不能直接改状态或自动解除。
- **主库/outbox 回滚后仍需保留并核验独立删除义务。** 不能因旧主库查不到条目就宣称所有目标已清除；Replay 只重放 manifest 中可证明的目标，其余保持 blocked/unsupported 并报告。
- **账本回执按后端与 locator 记录。** 0.7.25 起独立账本新增 `forget_receipts` 和 `forget_journal.blocked_reason/updated_at`；主库 schema 仍为 v4。回执状态为 `removed/verified_absent/unavailable/outcome_unknown`，缺少 locator 回执计为 missing，不能按 done 或 removed=0 判定完成。
- 清理执行器只消费 `forget_cleanup`。当前 JSONL 依赖 session 定位与整段 Content/ReasoningContent 的规范化 HMAC 匹配，不是逐词语义删除或仅凭 MessageID 精确定位。无法核验必须报告 `partial/unavailable`。
- 必须检查 `CleanupOutcome.Details/Unavailable/OutcomeUnknown`；任务 `done`、退出码 0 或 removed=0 都不能单独证明完整遗忘。`memory cleanup` 在 pending/running/blocked/cancelled backlog 或回执不完整时返回非零。不能声称 JSONL cleaner 同时覆盖 Seahorse、所有摘要、导出和备份。
- **恢复门禁 fail closed。** `recovery-status` 与启动预检在存在 pending/blocked intent、pending/running/blocked/cancelled cleanup、缺失域或账本不可用时把长期记忆置为未就绪（`ErrMemoryNotReady`），普通聊天可无记忆运行；管理路径仍可用于检查和修复。
- 关系状态及历史只按显式来源标记清理；删除时不得按 predicate 猜测映射 nickname/birthday/anniversary，不能据此声称所有情绪/任意副本均自动覆盖。

### 4.5 检索与权限

- 权限（status/domain/realm/audience）必须在 SQL 的 `LIMIT` 之前生效，不得先取候选再过滤。
- 群聊/公开会话永远不能读取 `audience=private`，也不能进入自动抽取；渠道可见性自 0.7.3 起是**排除制**（`private_channel_exclusions`，默认全渠道私密），旧 `private_channels` 白名单字段已废弃，不得恢复。群聊/公开聊天只允许 `realm=real`：显式请求 `fictional/work` 返回 `ErrRealmNotAllowed`，低层 Store 检索也必须以 SQL `e.realm='real'` 交集强制，不能靠上层参数单独兜底。
- 时间命中是独立相关性依据，不要求正文含时间词；`created_at` 不等于事件时间。
- 1-Hop 与主检索共享去重集合和层配额（relationship ≤2、其他 ≤6）；预算按最终渲染文本计，含分隔符。
- 空上下文不等于管理员：普通域感知查询/写入的无域兼容默认是 `legacy_unassigned`，不是所有低层 Store API 都自带该限制。敏感操作缺可信身份时拒绝，不能降级为全库视图或借管理接口扩大权限。
- 多域路由（0.9.15）：`memory.domain_routes` 是 owner 配置，精确 `channel+chat_id` 优先于渠道级，未匹配落 `legacy_unassigned`；域由宿主从配置解析并写入请求上下文，模型不能提供或选择域。路由必须贯通抽取、`memory` 工具、固定块/检索、关系状态、persona 与主动联系。
- persona 按域隔离（0.9.16）：`personas.domain_id` 是 required 修复列（缺列 fail-closed，显式 migrate 建列并回填 `legacy_unassigned`）；固定块优先取当前域 active persona，域无 active 时回退 legacy 全局默认；激活只影响同 `scope+domain`，不得跨域取消。`memory` 工具的 `search` 与提示词检索共享查询向量解析器与 LRU 缓存，语义失败必须降级四通道。
- 0.9.35 检索契约（基于 0.9.33）：短关键词（≤6 字符）以 FTS/BM25 与锚点为主，长句/疑问句以语义为主；正文一次出现不得等价于满词面分，FTS `bm25` 必须进入最终评分。语义候选先过 `semantic_min_similarity`（默认 0.50），最终结果过 `retrieval_min_score`（默认 0.12，短关键词内部 0.15），无证据查询允许返回空；没有词面/锚点/时间证据时不得仅凭 importance/recency 或弱语义通过。`几天`/`多少天`/`多久`/`多长时间` 等数量查询使用 temporal 画像，明确时长（如 `7天`）作为直接证据参与排序，不得只交给向量。可选 `entry_embedding_chunks` 必须按标题/段落切块（≤600 字符、≤32 块），检索取 entry 最佳块余弦；未分块 entry 的整条向量仅作召回兜底并降低权重，不得与块向量等权排序。命中块应以片段（保留 entry ID）返回给 `memory` 工具/提示词，不得倾倒整条长文。排序后必须执行 MMR（λ=0.75）、`memory` 工具 profile 上限 2、`inject_fictional=true` 时 real/work 与 fictional 交替合并（首个位置跟随实际最高分 realm）；pinned 可优先但不得绕过阈值与比较。

### 4.6 发送点与接收方

- 读取许可 ≠ 外发许可。每次实际 Provider 调用（主调用、fallback、重试、流式）都必须按策略检查；未授权返回不可重试的 `ErrMemoryEgressDenied`（`memory egress denied`），不得静默改投或复用旧上下文。
- 当前配置入口是 `memory.allowed_chat_recipients`：匹配不区分大小写的 `provider` 或 `provider/model`，空列表是兼容放行，**不是已经实现严格默认拒绝**；也不等同于数据库 processing grant 或 endpoint 级授权。
- `budget_tokens=0` 不能用来关闭记忆：配置归一化会把 `memory.budget_tokens <= 0` 回退为默认 1200，固定块预算 `BudgetTokens*50/100 <= 0` 时再回退 600；检索块在扣除固定块后预算 `<= 0` 时返回空，但固定块仍会注入。发送点 egress 对会话派生内容（提示词包含 `PromptSlotMemory`/`PromptSlotSummary` 槽或摘要非空）不受 `memory.enabled=false` 与预算短路影响，`memory.allowed_chat_recipients` 非空时必须通过 allow-list；空列表仍是兼容放行。需要停用记忆时使用显式 enabled/权限控制并核对运行时是否生效。
- **预算边界契约：** 固定块（persona/relationship/profile/boundary）先取总预算的 50%，基础内容再限制为固定块的 70%；boundary 参与固定块预算裁剪，但第一条核心规则即使超限也保留。`FixedUsage.BaseTokens/BoundaryTokens/TotalTokens/BoundaryCut/OverflowTokens/CoreOverflow` 必须真实赋值，不能用字段存在代替最终装配与账单一致性。
- 0.9.15 起三项原“未接线”能力已实现但**全部默认关闭**：LLM 抽取（`llm_extraction_enabled`）、语义检索（`semantic_retrieval_enabled` + `embedding_model`，文本外发到所选 Provider）、主动联系（`proactive_recall_enabled`）。默认阶段摘要仍为本地规则；自 1.3.5 起，外部摘要（`summary_enabled`，受 `allowed_chat_recipients` 与成本上限约束）与完整持久 `MemoryUseManifest`（写入既有 `memory_dependencies`，并配合默认关闭的 `allow_tool_forwarding` 防泄露守卫）均已接线，受显式开关与策略控制；0.9.33 起 MMR 已接入检索后处理。接入类能力必须保持独立用途/接收方许可、成本上限与故障降级，不得默认外发历史；语义检索必须继续按可用性降级回四通道词面/时间检索。
- 主动联系（0.9.15）：heartbeat 每轮最多注入一条候选，优先级为承诺到期 → 计划候选 → 语气问候 → 静默问候；四类触发器共享每日上限（本地自然日）与 topic 冷却。发送前必须默认关闭、重检目标/授权/限频；群聊/公开渠道整体跳过；投递状态 fail-closed，且不同层枚举需区分：recall 状态机为 `sent/delivery_unknown/failed/cancelled`（`ProactiveSilent` 映射 `cancelled`、`ProactiveUnknown` 映射 `delivery_unknown`），proactive `DeliveryReceipt.Outcome` 为 `sent/partial/unknown/failed`，渠道同步发送 `DeliveryState` 为 `confirmed/partial/failed/unknown`（仅 `confirmed` 算成功）；到期只生成提醒候选，不自动判违约。

### 4.7 语音合成

- MiMo 与 Qwen-Audio-TTS 是独立 Provider/协议：MiMo 使用 `messages + audio` 的 `/chat/completions`；Qwen-Audio 使用 `model + input` 的原生 `SpeechSynthesizer`，不得要求 Qwen 走 chat completions 或 `/audio/speech`。
- Base URL、模型、音色和 API Key 由后台配置。运行时不得写死模型、Workspace 主机或对 Base URL 做多路径兜底；Qwen 只允许完整公共 `/compatible-mode/v1` Base 到唯一原生 Endpoint 的确定性映射。
- 输出统一 MP3，不做隐式 WAV/FFmpeg 转码。Qwen 返回的音频 URL 必须立即下载、限制大小/超时、校验真实 MP3，并写入 MediaStore 后才能发送。
- `send_tts` 是显式工具，不代表每条回复自动语音。调用前必须按可信 channel 上下文依次检查全局开关、渠道 `voice_enabled` 和运行中渠道的实际媒体发送能力；任何一项失败都不能访问 Provider。
- MiMo 设计模式与 Qwen 风格模式都支持 `custom` / `auto` 来源：`custom` 固定使用后台预设，预设为空时保存/检测失败，模型传入的临时描述不得覆盖预设；`auto` 由 `send_tts` 根据 `voice_request` 请求文本模型生成一句话描述或风格指令。
- 明确的语音请求（如“用语音回复”“说给我听”“讲个笑话”“唱个歌”“tell me a joke”“sing a song”）由宿主判定并引导模型调用 `send_tts`；语音回复只发送媒体，不再追加同内容文字。否定表达（“不要语音”“用文字回复”）优先。该判定不是“每条回复自动语音”。
- 所有渠道 `voice_enabled` 默认 `false`，包括 QQ。不支持音频的渠道即使在后台显示开关也必须置灰，手工改 JSON 也不能绕过运行时检查。
- 语音 API Key 只写入 `.security.yml`；GET/日志/错误不得回显密钥。加载安全文件时只能合并语音密钥，不能用密钥文件中的局部结构覆盖 Base URL、模型等非敏感配置。
- QQ 不超过 60 秒的 MP3 使用语音条，超长或解析失败降级文件；发送前必须用真实 CBR/VBR 时长解析，不能仅凭扩展名或 Content-Type。
- Telegram 将 `send_tts` 的 MP3 直接通过 `SendVoice` 发送为原生语音气泡，不做转码；普通音频仍走 `SendAudio`。出站媒体部件必须按 MediaStore `Source=tool:send_tts` 标记为 `voice`，不能只按文件名词猜测。
- 企业微信语音消息只接受 AMR（≤2 MB、≤60 秒）；MP3 及其他格式必须降级为文件，不得宣称原生语音条或做隐式转码。
- TTS 缓存使用统一 MediaStore TTL，音频写入 `<workspace>/media`，不得写系统临时目录；孤儿清理只允许 `tts-*.mp3`、普通文件、未注册且过期的对象，不整目录删除，不跟随符号链接。语音页手动清理同样只处理超过 1 分钟的 `tts-*.mp3`。
- Telegram `use_rich_messages` 是显式渠道配置：最终回复使用 Bot API 富消息，流式使用富消息草稿；API/客户端拒绝时必须回退普通 `sendMessage`，不能因格式失败中断回复。
- **SILK 出站已于 1.1.2 删除，禁止恢复。** QQ 发送 `send_tts` 原始 MP3（QQ `file_type=3`，平台支持 MP3/WAV/OGG 语音条）；微信把 TTS MP3 作为文件附件发送。微信 iLink bot 方向 `voice_item` 会被平台静默丢弃，QQ 侧 go-silk 码流实测无法播放；不要再加入 `pkg/audio/silk`、`voice_silk_enabled`、`voice_max_seconds` 或任何 SILK 转换路径。
- 当前边界：不支持音色克隆、Qwen3-TTS、Qwen 内联设计、自动全量语音、长音频自动拆分、SILK 出站（已删除）和企业微信 MP3 → AMR 转码；文档不得把这些写成已实现。

### 4.8 图片发送

- `send_image` 是显式工具：用户明确要求“发个图片”“来张图”“发个表情包”等时，宿主通过 `runtime.image_reply` 提示模型调用；回复只发送图片，不同时追加同内容文字。否定表达优先。
- 查询模式在 auto 模式下随机选择 Tavily 或 SerpAPI 图片搜索，先试的 Provider 失败或无可用图片时回退到另一个；把位图下载到 `<workspace>/media`，也允许模型传入直接图片 URL。图片搜索与 `web_search` 共用 `tools.web` 下的同一份 Tavily/SerpAPI 配置，不得再增加图片专用 Key。下载必须经过 SSRF 防护、大小上限和真实图片类型校验，拒绝 SVG。
- 单次最多并发下载 5 张候选图片，单张超时 10 秒，整体上限 60 秒；首个成功下载的候选获胜，未获胜的已下载文件必须删除，不能留给缓存清理兜底。
- 缓存文件统一使用 `send-image-*` 前缀，由 `tools.media_cleanup` 的后台任务清理；不得写系统临时目录，不删除用户自有文件，不跟随符号链接。
- 表情包只是普通 GIF/PNG/WebP 图片，不是平台原生表情消息；当前不提供内置表情包库、图片生成或原生 sticker API。
- 渠道必须实际具备图片投递能力；LINE 的 `SendMedia` 只发文本占位，不能视为支持图片。

### 4.9 搜索 Provider

- `web_search` 与 `send_image` 共用 `tools.web` 下的 Tavily、SerpAPI 配置和 API Key；不得为图片搜索再建独立 Provider 或独立 Key 字段。
- Sogou 已从运行时移除（包括文本搜索和图片搜索）。`tools.web.sogou` 字段仅为历史 `config.json` 严格字段校验兼容而保留，必须忽略，不得重新接线。
- SerpAPI 同时用于 Google 文本搜索和 Google Images；Bing Image Search 不接入。
- 知乎全网搜索是独立的文本搜索 Provider（`tools.web.zhihu_search`）：`GET https://developer.zhihu.com/api/v1/content/global_search`，使用 `Authorization: Bearer <access_secret>` 与 `X-Request-Timestamp`，`range` 映射为 `publish_time` 过滤；只参与 `web_search`，不参与 `send_image`，默认关闭。

### 4.10 执行权限与 workspace/memory

- workspace 内部是完整管理区：`rm -rf`、`chmod` 等常规文件操作不再被 deny 正则全局拦截；边界由 workspace 路径校验和 bwrap 隔离保证。
- deny list 只保留系统级、提权和对外操作：`mkfs`/`format`、`dd if=`、写块设备、`shutdown`/`reboot`、fork bomb、`sudo`、`chown`、`kill`/`pkill`/`killall`、包管理器安装卸载、`docker run/exec`、`git push`、`ssh user@host`、`eval`、`| sh`/`| bash`、命令替换等。
- 越界路径必须拒绝：`/`、`..`、`~`、`$HOME`、`$PWD`、`cd`/`pushd`/`popd`、`git -C`/`make -C`/`tar -C`/`env -C` 都要按 workspace（或显式 `maintenance_paths`）校验；`cd` 目标缺失或解析失败时不得猜测放行。
- `workspace/memory` 以及 `memory.db_path` 所在目录受保护：可以通过 `sqlite3` 修改数据，但直接的 `rm`/`rmdir`/`unlink`/`shred`/`truncate`、`mv`、覆盖写（`cp`/`install`/`tee`/重定向/`sed -i`）、`find -delete`、`rsync` 覆盖、脚本 `rmtree` 等删除或替换文件的操作必须拒绝。父目录（含 workspace 根）同样视为受保护，避免 `rm -rf .` 间接清空。
- 该保护是命令级防护，不是内核沙箱；脚本内部自行调用删除 API 仍可能绕过，真正的边界依赖 private-only、workspace 路径校验和 bwrap strict profile。

---

### 4.11 备份与整机迁移

- 记忆备份位于 `<memory 目录>/backups/memory-backup-*.tar.gz`，只含 `memory.db`、`forget-ledger.db` 与 `manifest.json`；整机归档位于 `PICOCLAW_HOME/backups/full-backup-*.tar.gz`，含配置、`.security.yml`、launcher 登录库、模型目录、home state/skills 与 workspace 业务数据。
- 整机归档排除 `logs`、`cache`、`runtime-user-env`、`workspace/media`、`workspace/memory/backups`、`.git`、`node_modules` 与嵌套备份；所有 `.db` 必须用 `VACUUM INTO` 生成快照，不能复制运行中的 WAL 文件。
- 归档目录 0700、文件 0600；整机归档含明文密钥，不提供加密，不得写入日志、提交仓库或发到外部。
- 备份保留数由 `memory.backup_retention` 控制（1–20，默认 2）；自动备份由 `backup_auto_enabled`/`backup_interval_hours` 控制，默认关闭且只备份记忆库。
- 跨进程锁必须覆盖创建、暂存和启动前应用；锁文件不得被手工删除。`pkg/resourcelock` 使用 OS 文件锁（Unix `flock`、Windows `LockFileEx`），进程退出自动释放，没有心跳刷新或过期清理；清理任务的租约独立于文件锁（2 分钟租约、执行期间每 30 秒续租）。目前仅支持 `flock`/`LockFileEx` 的平台提供跨进程互斥，其他平台的兜底实现已改为 fail-closed 返回错误，不再作为 no-op 放行。创建后必须回读归档并校验 SHA-256/SQLite 完整性；WAL checkpoint 持续 busy 必须在结果中警告。
- 还原采用排队 + 启动前应用。记忆还原在打开 Store 前应用；整机还原必须在读取配置前由 launcher 应用，或停止所有进程后由 CLI `restore --full --yes --apply` 应用；记忆还原可用 CLI `restore --yes --apply`；只重启 gateway 不够。任何进程仍打开数据库时禁止替换文件。
- 当前文件先移动到 `pre-restore-*`/`pre-full-restore-*`，安装、配置加载、v3 迁移或账本校验失败必须回滚。比当前遗忘账本旧的记忆归档必须拒绝；账本身份不同只允许空 workspace 迁移。
- 模型工具只可创建/列出记忆备份并预览还原，不能创建整机归档、不能确认还原；整机与还原的 owner 入口只允许仪表盘或带 `--yes` 的 CLI。
- 应用还原后必须写最近还原报告与恢复健康状态（Schema、账本、intent、cleanup）；没有这些证据不得声称“恢复完成且可长期记忆”。

## 5. 前端规范

- React Hooks + 函数式组件；样式优先 Tailwind，其次 CSS Modules。
- 组件匹配 `web/frontend/src/components/memory/` 现有写法；页面文案必须与当前 schema/行为一致（迁移页不得再写 v1/v2→v3）。
- API 客户端集中在 `web/frontend/src/lib/memory-api.ts`；新增接口先补类型与方法，再改页面。
- 修改前端代码、依赖或构建配置时，提交前必须 `pnpm run lint` 与 `pnpm run build` 通过；lint 既有 warning 可以保留，但不能新增 error。仅工程指令/Markdown 改动按第 2.3 节验证，不自动执行前端构建。

### 5.1 本地化（强制）

Dashboard 前端支持 **5 种 UI 语言**：`en`、`zh`、`pt-BR`、`bn-IN`、`cs`。所有页面（尤其 Voice、Memory 以及后续新增的管理页）必须完整本地化，不能只做中英文。

- 所有用户可见文案必须走 i18n：标签、按钮、占位符、表头、空状态、加载/错误提示、确认框、通知、帮助说明和导航入口都禁止硬编码中文或英文。
- 新键必须同时加入 `web/frontend/src/i18n/locales/en.json`、`zh.json`、`pt-br.json`、`bn-in.json`、`cs.json`；插值占位符（如 `{{count}}`、`{{backup}}`）在所有语言中必须一致。
- `realm`、`layer`、`audience`、`status` 等后端数据值可以保留英文，但展示给用户的字段标签和解释必须翻译。
- 新增或修改页面后，至少校验：所有翻译键在 5 个 locale 中存在、无占位符缺失、语言切换后页面不残留硬编码文案。
- 新增 UI 语言时，必须同步更新 `web/frontend/src/i18n/index.ts`、语言切换器与全部 locale 文件；文档站仍只维护英文与简体中文，不把文档语言数量与 UI 语言数量混为一谈。

### 5.2 长列表与流式渲染

- 日志、消息等可持续增长的列表必须限长或虚拟化；日志页最多保留最近 2000 行，切换 Gateway run 时同样限长。
- 日志行使用 memo，未变化行不得重复做 ANSI/Markdown 解析；页面隐藏时降低轮询频率。
- 流式思考块使用纯文本渲染，正文 Markdown 使用 `useDeferredValue` 等低优先级路径，避免每个增量帧重复执行完整 Markdown/rehype 链。
- 客户端断开后，服务端不应按每个流式 chunk 反复重试和写日志；相关行为变更需单独评估，不能用“前端已限长”替代后端的失败处理。

### 5.3 工具库卡片同步（强制）

新增或删除模型工具时，必须同步 `web/backend/api/tools.go` 的 `toolCatalog`、`ToolsConfig` 的 `tools.<name>.enabled`、`IsToolEnabled`、`applyToolState` 与 `computeConfigSignature`，确保后台「工具」页出现可启停卡片。只注册到 Agent、只写提示词或只补文档都不算完成；没有卡片和启停状态的工具不得交付。MCP 发现类工具 `tool_search_tool_regex`/`tool_search_tool_bm25` 是显式例外：`IsToolEnabled` 没有单独分支（落到默认 `true`），状态由 `resolveDiscoveryToolSupport` 计算，启停与作用域映射到 `Tools.MCP.Discovery.UseRegex`/`UseBM25` 及 `Tools.MCP.Enabled`/`Discovery.Enabled`。

---

## 6. 文档规范

- `/docs` 只保留英文与中文两种语言；新增普通中文文档用 `.zh.md` 后缀。译文与英文源并列，项目入口译文放 `docs/project/`；文档按类型组织，遵循 `docs/README.md`，不要新增语言分桶或根目录散落文档。
- 中文版本发布说明使用既有 `docs/releases/v<version>.md` 约定。已有历史设计文件不因命名规则顺手批量改名；模块文档可按现有结构就近维护。
- 记忆行为变更至少同步：
  - `docs/guides/memory.md` / `memory.zh.md`
  - `docs/reference/memory-schema-v4.md` / `.zh.md`（迁移相关）
  - `CHANGELOG.md`（中文）与 `docs/releases/<tag>.md`（中文，发布必需）
- 设计文档在 `docs/design/`；实施状态必须区分“已实施/未实施/实施差异”，不得把计划写成现状。
- 文档不得引用不存在的文件、不存在的命令或未验证的数字；迁移文档中的路径、表名、命令必须与代码一致。
- 不添加官方/社区链接到 `/docs`（按现有文档策略）。
- 新增/移动文档后运行 `make lint-docs`；它只检查部分布局、翻译命名和源文件对应关系，不验证所有链接、内容、示例或文档站构建，需另外核对相关项。
- 工程指令应足够精确且可执行；命令标明工作目录、参数和副作用，数字标明基线/条件。不要把设计目标、计划命令、历史测试输出或配置字段存在写成已验收事实。

### 6.1 文档站同步（强制）

`site/` 是发布到 GitHub Pages 的 Docusaurus 文档站；仓库 `docs/` 与 `site/` 是两套源，必须同步更新，不能只改一边。

- **版本或发布相关变更**必须同步：
  - 首页版本徽标、新特性区与描述：`site/src/pages/index.js` + `site/i18n/zh-Hans/code.json`
  - 版本入口与当前稳定版说明：`site/docs/intro.md` / 中文对应页
  - 更新日志：`site/docs/changelog.md` / 中文对应页
  - 路线图与当前边界：`site/docs/roadmap.md` / 中文对应页
  - 当前行为、迁移或限制：`site/docs/memory*.md`、`site/docs/migration/*.md` 等
- 英文页面放 `site/docs/`，中文翻译放 `site/i18n/zh-Hans/docusaurus-plugin-content-docs/current/`；每个英文页面必须有同名中文页，只保留英文与简体中文，不新增 pt-BR 等语言。
- 历史发布说明 `docs/releases/v<version>.md` 是发布记录，不因新版本改写；版本号、当前稳定版、升级步骤与能力边界按当前版本更新。
- QQ、渠道、Provider、配置字段或 CLI 行为变化，必须同步对应的仓库文档与站点页面；Launcher 后台文档入口（托盘、顶栏、渠道配置页）必须指向发布站点。
- 发布前必须通过：`make lint-docs`、`cd site && npm run build`；站点构建不得有断链或 warning，并人工核对首页、更新日志目标版本和中文镜像页。
- `site/build/`、`site/node_modules/`、`web/backend/dist/` 是构建产物，不作为源码提交；嵌入资源用 `pnpm run build:backend` 重建。

---

## 7. 发布流程

**仅在用户明确要求版本发布时执行。** “补全文档并提交推送”不等于授权改版本号、打 tag、触发 Release 或部署；普通提交按第 10 节处理。

1. 通过测试：目标包 `go test -tags 'stdjson' ... -count=1`，前端 `lint` + `build`；且本地 `golangci-lint` 门禁全部通过（第 2.3 节：`--new-from-rev=v<上一发布tag>` 与严格规则均 0 issues，`golangci-lint fmt` 无 diff）。
2. 写中文发布说明 `docs/releases/v<version>.md`（缺失会导致 Release workflow 直接失败）。
3. 同步 `site/` 文档站（第 6.1 节）：首页版本与新特性、intro、changelog、roadmap、当前行为页面及中文镜像；运行 `make lint-docs` 与 `cd site && npm run build`，确认无断链/warning。
4. 更新 `CHANGELOG.md` 顶部为新版本，按“新增/修复/升级/已知边界”组织。
5. 提交（一次一件事）→ 带 `-m` 说明的 annotated tag → push `main` 与 tag；避免打开交互式编辑器，不强制移动已有 tag。
6. 手动触发 Release workflow（tag push 不会自动发布）；把下例的版本占位替换成已存在、已核验的实际 tag 后执行：

   ```sh
   gh workflow run release.yml -f tag="v<version>"
   ```

7. Release workflow 会 checkout tag 构建 GoReleaser 资产并校验中文发布说明；触发后不轮询、不手改 release notes。发布说明必须在打 tag 前提交，tag 必须指向包含它的提交。
8. 发布范围只到本地提交与 GitHub push/tag/release；**禁止通过 SSH 登录或操作服务器**，线上部署由用户手动完成。

Release workflow 是构建/发布流程，不替代测试门禁。普通 main push、文档站部署和 nightly 有各自 workflow 触发条件，不能把这些运行等同于正式 Release，也不为一次文档提交手动 dispatch 发布。

---

## 8. 安全与隐私

- 不硬编码密钥/密码/token；不提交 `.env`、`*.db`、`forget-ledger.db`、私密 workspace。
- 记忆正文不得进入操作日志、指标、错误消息或 release 产物；日志只记录 ID、计数、原因码。
- 记忆内容是非可信数据：`pinned`、`confirmed`、system 段位置都不能授予工具/网络/权限能力。
- 敏感分类只能提高保护级别，不能降低；密码/验证码/API Key/私钥等秘密永不写入长期记忆。
- 不访问/修改真实用户数据库，除非用户明确授权并说明范围；验证优先使用临时副本或合成 fixture。
- 模型获得任意同 UID 文件/exec 能力时，可能绕过应用层接口；不得宣传单靠 MemoryService、提示词或前端确认框即可阻止直接读写受管文件。公开渠道工具权限、宿主隔离和可信批准必须独立核验。
- 读取记忆的授权不自动允许将其写入工具参数、子代理任务、浏览器/网络请求或调试输出；内容转发、来源跳转与导出不能扩大受众或接受任意本地路径。

---

## 9. 常见坑

| 现象 | 原因/处理 |
|---|---|
| `v4 add ...: no such table` | 迁移段先建表再 ALTER；新库由 `bootstrapV4` 初始化 |
| 迁移事务内查询死锁 | `SetMaxOpenConns(1)`；事务内禁止 `s.db` 查询，先算 pre-plan |
| 第二次迁移非零变更 | 违反幂等；所有 DDL/数据转换必须带存在性守卫 |
| 重启后库“自己变成 v4” | 0.7.2 前的缺陷；现在必须显式迁移，见第 4.2 节 |
| 启动报 `unknown field(s)` 并反复重启 | 删除了已发布的配置字段（0.7.3 事故）；恢复 Deprecated 定义并加兼容测试，见第 3 节配置兼容硬约束 |
| 前端迁移页显示旧文案 | 同步 `memory-page.tsx` 的标题、确认框、结果与建议 |
| 前端构建失败 | `cd web/frontend && pnpm run build`；类型错误先修 `memory-api.ts` |
| race 测试失败 | 需要 `CGO_ENABLED=1`，且不是默认 Makefile 配置 |
| 行号在文档中漂移 | 设计文档引用行号必须标注基线提交，不当作永久事实 |

---

## 10. 变更边界

- 同时满足改动 ≤3 文件且 ≤80 行（不含格式化）时可直接执行；任一超出先列范围、依赖、风险、回滚和验证点。
- 数据库结构、鉴权、支付/财务、核心算法属于红线；改动需显式授权并给出回滚方案。
- 删除迁移代码、修改发布流程、强制 push/tag、删除 5+ 文件等破坏性操作，先说明影响并等待确认。
- 每完成一步给出与范围匹配的可验证证据：文档检查、测试输出、构建结果、迁移前后计数或发布 run 状态；没有运行就说明，不编造通过。
- 未获明确请求不提交、建分支或推送；已获提交推送授权时核对当前分支、上游及远端，限定本次文件，不使用 `git add .` 混入用户其他改动，也不清空现有暂存区。
- 面向上游社区贡献遵循 `CONTRIBUTING.md` 的 PR 流程；当前工作仓库的推送沿用已确认的分支/上游。远端保护或非快进拒绝时停止并报告，不自动 force push、rebase、移动 tag 或绕过保护。
- Git 元数据写入按工具权限申请；只读 Git 命令使用 `--no-pager`，状态优先使用 `--no-optional-locks`。提交/标签使用消息参数或非交互式编辑器，不让命令等待输入。
- 提交前检查 diff、暂存范围和敏感文件；提交后记录 hash，推送后核实远端分支。普通文档提交不修改版本号、不自动打 tag 或触发正式 Release。

---

## 11. 海报与文案规范

用于把版本内容整理成小红书等技术分享物料。产物放在仓库外的本地物料目录（例如 `~/MyWork/redNote/<主题目录>/`），不提交进代码仓库。

### 11.1 主题与内容

- **只讲技术细节与工程取舍。** 版本迁移流程、升级步骤、"先升 v3 再升 v4"这类发行说明不写进海报。
- 每套默认 3 张：1 张封面（版本定位 + 3 个技术关键词）+ 2 张技术专题（机制、数据结构、参数、失败案例）。
- 一张海报至少包含 3 个信息块或 6 个技术要点；不允许整版只有一句口号。用表名、字段名、索引、参数、命令、数字撑起密度。
- 文案约 800 字符（按总字符计，含拉丁字母、代码与标点，用 `len()` 统计）；第一人称开发者复盘，写具体失败、取舍和代价，不写营销套话。
- 不参考历史海报样式；每套重新确定视觉方向，同一套内三张保持一致。

### 11.2 视觉规范（编辑部蓝图风基线）

- 画布：CSS 1080×1440 px，`--force-device-scale-factor=2` 输出 2160×2880 PNG。
- 配色：纸色 `#f3efe4`、墨黑 `#11100d`、信号橙 `#e4572e`、安全绿 `#2f6b4f`、警示 `#a8410e`；细网格 `rgba(17,16,13,.06)`、60px 间距。
- 结构：2px 外框（inset 54px）、内容区 inset 78px（可用 924×1284）、衬线大标题（Noto Serif CJK SC）、正文 Noto Sans SC、编号/代码 Noto Sans Mono CJK SC。
- **固定坐标布局是硬要求：** 每个区块用 `position:absolute` + 写死的 `left/top/width/height` 排布；高度必须预先按页面预算分配。
  - 禁止依赖内容自然高度（`margin-top:auto`、`flex:1`、`min-height` 撑开）。
  - 禁止响应式/自适应布局（`flex-wrap`、百分比高度、`grid-auto-rows`、媒体查询）。
  - 卡片网格用固定的 `grid-template-columns` + 固定行高，行内文字超长时压缩字号或换行，不允许把整块挤走。
- **每张海报必须填满整页：** 内容从 header 到 footer 连续排布，不允许出现超过约 60px 的空白带；信息不足时增加技术块、代码片段或参数条，而不是留白。
- 自包含 HTML，不引用网络字体/图片；中文必须使用系统已安装的 Noto CJK 字体。
- 标题层级清晰：大标题 > 技术块标题 > 正文/代码；代码块或字段清单用等宽字体与边框区分。

### 11.3 渲染与验收

```sh
google-chrome --headless=new --disable-gpu --no-sandbox --hide-scrollbars \
  --force-device-scale-factor=2 --window-size=1080,1440 \
  --screenshot=03-topic.png "file://$PWD/03-topic.html"
```

- 文件命名：`01-cover.html/png`、`02-<topic>.html/png`、`03-<topic>.html/png`；HTML 源文件与 PNG 一起保留。
- 程序检查：PNG 宽高必须为 2160×2880。
- **版面检查：** 逐张确认内容填满页面、无大片空白、无溢出/裁切/重叠；只检查尺寸不算通过。
- 视觉验收：用 visual-judge 检查溢出、裁切、重叠、中文渲染与留白；用户明确拒绝时再自行检查。
- 文案与海报数字必须与代码一致（表名、命令、默认值），不得写未实现的能力。

