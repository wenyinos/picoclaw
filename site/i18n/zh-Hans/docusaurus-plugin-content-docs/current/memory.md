---
id: memory
title: 长期记忆
sidebar_label: 概览
slug: /memory
---

# 长期记忆

PicoClaw 把长期事实保存在本地 SQLite 数据库，而不是自由格式的 `MEMORY.md`。数据库是唯一运行时来源。`MEMORY.md` 只是 `picoclaw memory render` 生成的可选导出，PicoClaw 运行时从不读取它，包括 `memory.enabled` 为 `false` 时。

当前 Schema 为 **v4**。从 0.7.25 到 1.3.5 都不改变主库 Schema，只给独立遗忘账本增加表。1.3.5 新增 `/incognito` 临时无记忆会话、持久化 `MemoryUseManifest` 依赖、LLM 与确定性事件时间抽取、B 阶段主题建议与时间线、沟通偏好提案、零迁移多域关系状态与 capsules，以及已生效的 `summary_enabled` / `allow_tool_forwarding` 守卫。

## 目录结构

```text
workspace/
├── memory/
│   ├── memory.db          # SQLite 数据库（WAL）
│   ├── forget-ledger.db   # 独立遗忘账本（HMAC 身份）
│   ├── backups/           # VACUUM INTO 快照（主库 + 账本）
│   ├── MEMORY.md          # 可选导出，运行时从不读取
│   └── import-report.md   # 一次性旧版导入报告
└── sessions/              # 追加式 JSONL 会话历史
```

可迁移 workspace 的要点：

- `agents.defaults.workspace` 可以是相对路径（`"workspace"`），按 `PICOCLAW_HOME` 解析，而不是按仓库或配置文件目录解析。
- 停止进程后，`memory.db` 与 `forget-ledger.db` 必须成对迁移。用旧库配旧账本恢复可能复活已遗忘内容。
- workspace 本身不包含机器相关绝对路径。

## 配置

```json
{
  "memory": {
    "enabled": true,
    "db_path": "memory/memory.db",
    "budget_tokens": 1200,
    "auto_extract": true,
    "private_channel_exclusions": [],
    "inject_fictional": false,
    "review_required": true,
    "boundary_proposal_channels": ["pico"],
    "episodic_retention_days": 365,
    "semantic_retrieval_enabled": false,
    "embedding_model": "",
    "semantic_min_similarity": 0.50,
    "retrieval_min_score": 0.12
  }
}
```

`memory` 段是可选的。0.4.0 之前的配置会以安全默认值加载。

| 字段 | 默认值 | 说明 |
| --- | --- | --- |
| `enabled` | `true` | 为 `false` 时关闭记忆注入与写入。没有 Markdown 回退。 |
| `db_path` | `memory/memory.db` | 数据库路径，相对 workspace 或绝对路径。 |
| `budget_tokens` | `1200` | 总注入预算。固定块正常分配 50%；基础内容最多占固定块的 70%。首条核心 boundary 可以溢出固定分配。 |
| `auto_extract` | `true` | 每轮结束后运行规则抽取。群聊与公开会话跳过。 |
| `review_required` | `true` | 不确定的记忆进入 `pending_review`，复核前不注入。 |
| `boundary_proposal_channels` | `["pico"]` | 允许生成模型 boundary 提案的 Pico 类型 Web 聊天实例；显式 `[]` 禁用，IM 渠道类型会被忽略。提案在 owner 于记忆后台批准前保持 pending。 |
| `private_channel_exclusions` | `[]` | 默认所有渠道可读 `audience=private` 记忆；列出要排除的渠道。 |
| `inject_fictional` | `false` | 角色扮演记忆是否可进入真实对话。 |
| `episodic_retention_days` | `365` | episodic 条目的保留天数。`0` 表示保留。 |
| `companion_mood_enabled` | `false` | 助手情绪状态，由关系事件驱动，读取时衰减。仅私聊注入。 |
| `companion_mood_half_life_hours` | `12` | 情绪衰减半衰期，1–72。 |
| `relationship_stage_enabled` | `false` | 关系阶段候选、owner 确认与主动联系门控。 |
| `narrative_enabled` | `false` | 固定块中的关系里程碑（最多 3 条，仅 active）。 |
| `ledger_path` | `memory/forget-ledger.db` | 独立遗忘账本路径。 |
| `allowed_chat_recipients` | `[]` | 非空时，每次真实 Provider 调用都必须匹配 `provider` 或 `provider/model`。空列表是兼容模式，不是严格默认拒绝。 |
| `llm_extraction_enabled` | `false` | 用模型做抽取，失败自动降级规则。模型输出按非可信数据处理：层白名单、仍需审核。 |
| `extract_model` | `""` | `model_list` 中的抽取模型名；留空回退轻量模型再回退主模型。 |
| `proactive_recall_enabled` | `false` | 主动联系总开关（承诺到期、计划候选、语气问候、静默问候）。依赖 heartbeat 服务。 |
| `proactive_silence_hours` | `72` | 静默问候阈值（小时）。 |
| `proactive_daily_limit` | `3` | 所有主动触发器共享的每日上限（本地自然日）。 |
| `proactive_topic_cooldown_days` | `3` | 同话题冷却天数。 |
| `semantic_retrieval_enabled` | `false` | 开启可选语义通道；还需配置 `embedding_model`。后台「创建索引」按钮仅在 `entry_embeddings` 与 `entry_embedding_chunks` 表存在时执行手动回填。 |
| `embedding_model` | `""` | `model_list` 中支持 `/embeddings` 的 OpenAI 兼容模型名。向量存本地；文本发送给该 Provider。 |
| `semantic_min_similarity` | `0.50` | 低于该余弦值的语义候选被丢弃。范围 0–1；0 使用默认值。 |
| `retrieval_min_score` | `0.12` | 最终分低于该值的结果被丢弃，无答案查询可返回空。短关键词查询内部使用更高的 `0.15` 下限。范围 0–1；0 使用默认值。 |
| `domain_routes` | `[]` | 把 `channel`（可指定单个 `chat_id`）映射到记忆域。精确匹配优先；未映射请求留在 `legacy_unassigned`。域由 owner 通过 `POST /api/memory/domains` 创建；模型不能选择域。 |

已废弃的 `private_channels` 仍会被接受以保证旧配置可加载，但值会被忽略。请使用 `private_channel_exclusions`。

若干策略开关为 opt-in，默认关闭：`sensitivity_capture`、`summary_enabled`、`llm_extraction_enabled`、`semantic_retrieval_enabled`、`proactive_recall_enabled`、`allow_tool_forwarding`。缺失字段保持安全默认值；旧配置不会静默开启外发。规则抽取与本地摘要仍是默认路径；模型抽取、Embedding 与主动联系已实现但必须显式开启。

## 记忆模型

| 字段 | 取值 | 含义 |
| --- | --- | --- |
| `realm` | `real` / `fictional` / `work` / `unknown` | 真实用户事实 / 角色扮演 / 流程 / 待分类 |
| `layer` | `persona` / `profile` / `relationship` / `episodic` / `procedural` / `boundary` | 人设 / 档案 / 关系 / 事件 / 流程 / 边界 |
| `status` | `active` / `pending_review` / `superseded` / `archived` | 生命周期 |

`relationship_state` 以版本化当前值保存称呼、阶段、亲密度、纪念日和边界。`personas` 保存版本化角色定义。`predicate` 使用受控词表，`facet` 区分同一 predicate 的不同侧面；只有标量档案事实或显式 `supersedes_id` 会自动替换旧值。

Schema v4 增加归属域、actor binding、处理授权、来源事件、摘要证据、承诺、回忆、持久任务与变更计划。每条记忆都有 `domain_id`；去重、近似合并与标量替换都不跨域。

## 自动抽取

每轮结束后只考虑显式用户陈述：句首的 `记住` / `记一下` / `别忘了`、偏好称呼、偏好与过敏、生日与纪念日、带日期的事件。普通聊天、角色扮演关键词（`设定` / `扮演` / `剧情` / `人设` / `世界观` / `虚构` / `故事线`）与助手回复都不会自动保存。

写入防火墙在进入这些分支前运行：

- 看起来像对话或设定文档的内容（引号或 `【...】` 占比较高）整体跳过。
- `记住` 只在句首生效，角色扮演中的“记住，我所有的反抗……”不会变成档案事实。
- 姓名抽取忽略引号与「你叫我什么？」这类疑问句。
- 情绪短句（`今天好累`、`抱抱`、`想你了`）只更新 `current_mood`，TTL 24 小时，不创建条目。

开启 `auto_extract` 后，轮末会把 durable 抽取任务写入 `memory_jobs`。payload 只保存 session、origin event 与源文本的 keyed digest，不保存聊天正文。worker 重新加载持久会话、校验 digest，并写入不含正文的治理回执。永久性非法输入进入 `blocked`；瞬时失败按退避重试。进程退出留下的任务由后续 worker 继续处理。

## 去重与冲突

写入按以下顺序处理：

1. 归一化并检查 SHA-256 精确哈希。
2. 折叠已知模板（例如重复的旧版抽取提示）。
3. 中文 bigram Jaccard ≥ 0.75 或 SimHash 汉明距离 ≤ 3 时合并近似重复。
4. 相同 `realm + subject + predicate` 的冲突值执行 supersede。
5. `unknown` 条目进入复核。

这些操作都限定在同一归属域内。唯一索引为 `(domain_id, content_hash) WHERE status = 'active'`。

## 检索与可见性

`memory` 工具的搜索默认覆盖所有层，支持 `realm`、`layer`、`predicate`、`facet`、`status` 过滤。它使用真实请求渠道和与注入相同的可见性规则：

- 未被 `private_channel_exclusions` 排除的渠道可以读取私密记忆；群聊与公开会话永远读不到。
- 群聊与公开会话只接受 `realm=real`。显式请求 `fictional` 或 `work` 返回 `ErrRealmNotAllowed`；低层 Store 在 SQL 中强制同样的交集。
- 状态、域、realm、受众与 TTL 过滤在候选 `LIMIT` 之前执行，包括 FTS 与 LIKE 路径。

Prompt 注入使用更窄的检索路径：active 的 relationship、episodic、procedural 条目，经相关性过滤，并继续应用受众、渠道与虚构隔离。每轮最多注入两条 relationship 条目。

混合检索共享同一候选集：

1. **Anchor**：`facet`、`predicate`、`subject` 或首行 `【...】` 标题的精确/包含匹配。
2. **FTS5**：三个及以上字符的短语匹配。
3. **LIKE**：一两个汉字查询，以及 FTS 命中不足时的回退。
4. **Temporal**：相对时间短语转为与 `event_at` 或 `valid_from` / `valid_to` 重叠的区间。
5. **1-Hop**：从顶层种子扩展 related、caused、fulfilled、next-scene 边；目标重新检查状态、realm、scope 与受众。
6. **语义通道**（可选）：查询与条目用 `embedding_model` 计算向量并按余弦相似度召回 top-20，再并入同一去重集合与层配额。分块表有数据时，entry 的语义分取最佳块余弦，而不是整篇平均；整条向量只作为无分块条目的召回兜底并降低权重。低于 `semantic_min_similarity` 的候选被丢弃，最终分低于 `retrieval_min_score` 的结果被丢弃。权限过滤与向量查询在 SQL 中联动；只使用与条目当前 `content_hash` 匹配的向量，其他模型的向量按 `model` 隔离。查询向量带 LRU 缓存（128 条、10 分钟），失败退回词面通道；提示词检索与 `memory` 工具的 search 都装配查询向量并共享同一份缓存，工具路径失败自动退回词面/时间通道。排序后通过 MMR 与 realm/profile 配额减少重复版本与短画像刷屏。命中的块以片段形式返回并保留 entry ID；提示词注入标记为 `layer/realm/chunk`，不再倾倒整条长文。

`几天`、`多少天`、`多久`、`多长时间` 等数量/时长查询走 temporal 画像：明确写出时长（如 `7天`）的条目获得直接证据分，优先于只泛泛提到主题的条目。

语义通道依赖可选表 `entry_embeddings` 与 `entry_embedding_chunks`：新库自动创建；旧 v4 库需显式 `picoclaw memory migrate`（幂等、先备份），在此之前开关无效且其余通道不受影响。尚无分块行的条目在渐进回填期间继续使用整条向量；忘记录入通过删除触发器与条目同事务清除向量。仪表盘迁移页通过 `optional_migrations` 提示待创建的可选对象，不阻塞启动；设置页「语义检索」区块缺表时直接显示「执行迁移」按钮，「创建索引」返回 `chunks_processed`/`chunks_remaining`。

固定块（基础内容 + boundary）正常获得总预算的 50%，基础内容最多占固定块的 70%。Boundary 参与固定块预算，但首条核心规则即使自身超限也会保留；此时固定块可能超出分配，检索预算变为 0。裁剪与溢出通过 `FixedUsage.BoundaryCut`、`OverflowTokens`、`CoreOverflow` 暴露。

## 主动联系

主动联系默认关闭，需同时开启 `proactive_recall_enabled` 与 heartbeat 服务。每轮 heartbeat 按优先级评估并最多注入一条候选：

1. confirmed 且 `due_at` 已过的承诺；
2. `scheduled_at` 到期的计划候选；
3. LLM 抽取标记的语气候选（`mood_concern=low/high`）；
4. 静默问候（`proactive_silence_hours`）。

所有触发器共享每日上限与同话题冷却；群聊/公开渠道整体跳过。决策写入 `memory_recalls`（candidate → prepared → sent / cancelled / delivery_unknown / failed），重启不会重复发送，超时不会被当作成功。承诺到期只生成提醒候选，不判违约。

## 伴侣状态（默认关闭）

三项可选能力默认关闭；关闭时不写派生状态，固定提示块与之前一致。

| 配置 | 默认 | 作用 |
|---|---|---|
| `companion_mood_enabled` | `false` | 助手侧情绪，由关系事件驱动并随时间衰减 |
| `companion_mood_half_life_hours` | `12` | 情绪衰减半衰期，范围 1–72 |
| `relationship_stage_enabled` | `false` | 关系阶段、证据评估与主动联系门控 |
| `narrative_enabled` | `false` | 关系里程碑 |

- 情绪保存在 `relationship_state` 内部键 `ai_mood`，只记录愉悦度、活跃度、原因码和基线时间，不保存消息正文；读取时按半衰期衰减，没有后台衰减任务。
- 只在私聊固定块注入一行状态与语气提示，并明确禁止提及该状态或借此索取回复；群聊/公开渠道不注入。情绪不会自动触发语音，只在用户明确要求语音时影响 `style` 描述。
- 关系阶段为初识、熟悉、亲密与 `dependent_risk`（保护模式）。系统只写候选，必须由 owner 在后台确认；阶段只能收紧主动联系上限、静默阈值与冷却。
- `dependent_risk` 是保护态，不是更高亲密度：降低主动联系、禁用独占话术、鼓励现实支持。自伤/危机表达不进入该状态机。
- 里程碑复用 `entries`（`layer=episodic`、`facet=关系里程碑`、`attributes.milestone_kind`）。模型/规则候选保持 pending，owner 复核后才 active；固定块最多注入 3 条，预留最多 60 tokens。
- 设置页可开关四项能力；关系页展示阶段/候选/证据/情绪，并提供确认、拒绝、退出保护模式、重新评估与清除状态。新增 `POST /api/memory/relationship/stage` 与 `DELETE /api/memory/relationship`。
- schema v4 的 `relationship_state` 主键仍是全局 `key`，当前只支持单 `legacy_unassigned` 域；启用 `domain_routes` 时伴侣状态仍写 legacy，非 legacy 域不可见。

## 记忆域

条目与 persona 按 `domain_id` 隔离；关系状态当前只支持单 `legacy_unassigned` 域。`domain_routes` 为每条入站请求按渠道/会话解析一个域；自动抽取、`memory` 工具、固定块与查询相关检索、主动联系都使用同一个域。没有配置路由时全部留在隔离的 `legacy_unassigned`，旧配置行为与之前完全一致。

- 域创建是 owner 操作（`POST /api/memory/domains` 或 Dashboard）；模型不能提供或选择域。
- persona 按记忆域隔离（`personas.domain_id`，0.9.16）：固定块优先取当前域 active persona，域无 active 时回退 `legacy_unassigned` 全局默认。
- 群聊/公开抽取跳过与 audience 规则不因路由改变。

## 复核与治理

- 人工复核队列在 `/memory` → Review。不确定的记忆停在 `pending_review`，不注入。
- 治理动作包括 `inspect`、`confirm`、`correct`、`archive`、`restore`、`forget`。正文变更创建新版本并保留旧证据。
- 模型只保留受控白名单：`add`、`search`、`inspect`、非核心 `correct`、legacy capsule、`forget` 预览。确认、归档/恢复、关系更新以及任何 force、pinned 变更都是 owner-only。boundary 变更是例外：来自 `boundary_proposal_channels` 中允许的 Pico 类型 Web 聊天时，模型可以生成 pending `boundary_add` / `boundary_correct` 计划；计划在 owner 于记忆后台批准前不会影响实际记忆或提示词，IM 渠道不能创建提案，模型、IM 与 CLI 都不能批准。
- 密码、验证码、API Key、私钥与常见凭证格式在 `Store.Add` 层拒绝，而不是只在一个调用方拒绝。
- 每次 owner 写入记录宿主 actor、request ID、reason code 与 policy revision。模型提供的 `force` 或 `confirmed` 标志不构成批准。

## 备份与还原

记忆设置页支持两种归档范围：

- **记忆备份**：`memory/backups/memory-backup-<时间>.tar.gz`，包含 `memory.db`、`forget-ledger.db` 与 manifest。先合并 WAL，再在共享写屏障下用 `VACUUM INTO` 生成两个一致快照；manifest 记录配对证明（`pairing_version: 1`、主库 revision、账本 UUID/key ID/水位/义务计数与摘要）和校验和。归档写入后回读校验，只保留 `memory.backup_retention` 份（默认 2）。
- **整机迁移**：`PICOCLAW_HOME/backups/full-backup-<时间>.tar.gz`，包含 `config.json`、`.security.yml`、launcher 登录库、模型目录、home 的 state/skills 与 workspace（会话、人格文件、cron 和一致的 SQLite 快照）。manifest 同样携带记忆配对证明；解包限制条目数、累计展开字节与路径长度，并双向核对 manifest 与实际文件。logs、cache、media、`runtime-user-env`、`.git`、`node_modules` 与嵌套记忆备份会被排除。归档含明文密钥，不加密。整机迁移要求 `memory.db_path` 解析后位于 workspace 内；外部记忆库请先移入或改用记忆备份。

还原采用排队 + 启动前应用。记忆还原由 launcher 或 gateway 在打开 Store 前应用；整机还原由 launcher 在读取配置前应用，必须完全重启 PicoClaw。完全停止进程后也可用 CLI 立即应用整机还原。当前文件会移动到 `backups/pre-*-restore-*`，回滚 manifest 记录每项原路径与回滚路径；安装、迁移或结构校验失败时会按原路径恢复原文件。

常规还原不会跳过账本校验。替换任何文件之前会先比较归档账本与活动账本：UUID 与 key ID 必须一致，归档必须包含活动账本的全部义务且身份一致、状态相同或更新；活动账本缺失、损坏、无法读取，水位落后，或缺少/降级义务时一律拒绝。只有目标确实是未初始化安装（没有 entries、memory_operations 或账本义务，且不存在冲突的活动账本）时才允许不同账本身份迁入。整机还原按归档自身配置解析归档账本，并在替换文件前校验身份与义务。安装完成后必须通过 v4 结构校验（必需表/列/索引、默认域与账本身份）；结构失败会回滚。结构有效但仍带 pending cleanup/intent 的归档可以安装，但返回 `health.ready=false` 并保持恢复门禁关闭。

常规 Dashboard/CLI 还原不接受无法核验的账本。库内灾备替换路径要求精确的 owner 确认短语：记忆数据库/账本使用 `REPLACE-UNVERIFIED-MEMORY-LEDGER`，整机安装使用 `REPLACE-UNVERIFIED-FULL-INSTALL`；它们仍会校验归档本身，并把旧文件移入隔离的 pre-restore 回滚目录。当前版本的 Dashboard 与 CLI 没有暴露这两个灾备入口。

`memory.backup_auto_enabled` 与 `memory.backup_interval_hours` 可开启自动记忆备份（默认关闭）。待还原可取消，仪表盘显示最近还原与恢复后健康状态（Schema、账本、intent、cleanup）。跨进程锁串行化备份与还原（包括移动安装目录），gateway/资源租约通过共享锁目录协调。

CLI：`picoclaw memory backup [--full]`、`list-backups [--full]`、`restore --archive NAME [--full] [--migrate] [--yes] [--apply]`、`cancel-restore [--full]`。

## 控制台

Launcher 的 `/memory` 页面提供：

- **总览**：条目数、数据库大小、关系状态与待复核数量。
- **数据库维护**：迁移、修复与一次性升级向导合并为一个入口。迁移展示 Schema 版本、待处理对象、关系数、FTS 行数、tokenizer 与一键备份/迁移；修复提供预览与批量重分类；向导预览 0.7.26 恢复步骤。
- **记忆库**：服务端分页、搜索、过滤、编辑、归档与恢复。
- **复核**：确认真实、标记虚构、标记工作、忽略。
- **关系与人设**：称呼、阶段、纪念日、边界与人设版本。
- **设置**：预算、自动抽取、私密渠道排除与保留策略。

## CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> --yes --expected-revision <r>
picoclaw memory forget-audit --limit 1000
picoclaw memory replay-forget [--yes]
picoclaw memory cleanup
picoclaw memory requeue-job <job-id> --yes
picoclaw memory recovery-status
picoclaw memory ledger-verify --backup <ledger snapshot>
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render
```

`memory forget` 不带 `--yes` 是 dry run。`memory replay-forget` 默认也是预览。`memory import` 是唯一读取旧 `MEMORY.md` 的命令，且仅限 CLI；HTTP `POST /api/memory/import` 返回 `410`。

完整流程见 [Schema v4 与迁移](/docs/memory-schema-v4) 和 [记忆运维](/docs/memory-operations)。

## 明确边界

仍未接线：完整持久化 `MemoryUseManifest`、临时无记忆会话与超出确定性相对时间解析器的事件时间抽取（本构建）。MMR 与分块检索已接入。模型抽取、Embedding/向量检索、主动联系与域路由（含按域 persona）已实现，但均为 opt-in、默认关闭；字段存在不代表能力已启用。语义检索开启后扫描整条与分块向量：万级条目无感，十万级需评估主机内存。

长期记忆本身不是安全边界：同 UID 且可访问文件系统的进程可以绕过应用层。宿主隔离与可信批准必须独立于 prompt 层控制。
