# 长期记忆（SQLite）

PicoClaw 使用 SQLite 保存长期记忆，替代旧的 `MEMORY.md` 自由文本模式。记忆库是唯一运行时事实源。`MEMORY.md` 只是可选的手动导出：运行时永远不会读取，即使 `memory.enabled` 为 `false` 也不会回退。

## 可移植性

- workspace 内部不保存本机绝对路径；记忆库、索引、导入报告和会话元数据都可随目录复制。
- 配置里的 `agents.defaults.workspace` 可以写成相对路径 `"workspace"`，运行时按 `PICOCLAW_HOME` 解析。
- 复制前停止进程并确保 WAL 已 checkpoint；需要保留 `memory/memory.db` 与 `memory/forget-ledger.db`（两者必须成对恢复）。
- 复制后按运行服务的用户执行 `chown -R <user>:<group> workspace`。

## 目录

```text
workspace/
├── memory/
│   ├── memory.db          # SQLite 主库（WAL）
│   ├── forget-ledger.db   # 独立遗忘账本（HMAC 身份）
│   ├── backups/           # VACUUM INTO 快照与 memory-backup-*.tar.gz 归档
│   ├── MEMORY.md          # 可选导出，运行时不会读取
│   └── import-report.md   # 一次性导入报告
└── sessions/              # 原始会话历史，不变
```

## 配置

```json
"memory": {
  "enabled": true,
  "db_path": "memory/memory.db",
  "budget_tokens": 1200,
  "auto_extract": true,
  "extract_model": "",
  "private_channel_exclusions": [],
  "inject_fictional": false,
  "review_required": true,
  "boundary_proposal_channels": ["pico"],
  "episodic_retention_days": 365,
  "proactive_recall_enabled": false,
  "proactive_silence_hours": 72,
  "proactive_daily_limit": 3,
  "proactive_topic_cooldown_days": 3,
  "semantic_retrieval_enabled": false,
  "embedding_model": "",
  "semantic_min_similarity": 0.50,
  "retrieval_min_score": 0.12,
  "companion_mood_enabled": false,
  "companion_mood_half_life_hours": 12,
  "relationship_stage_enabled": false,
  "narrative_enabled": false,
  "backup_retention": 2,
  "backup_auto_enabled": false,
  "backup_interval_hours": 24,
  "domain_routes": [
    { "channel": "telegram", "chat_id": "42", "domain_id": "dom_lover" },
    { "channel": "qq", "domain_id": "dom_friends" }
  ]
}
```

- `enabled`：为 `false` 时完全关闭长期记忆，不会回退到 Markdown。
- `budget_tokens`：固定块与检索块的总注入预算。固定块（persona/relationship/profile/boundary）先取总预算的 50%，基础内容再限制为固定块的 70%；`boundary` 参与固定块预算裁剪，但至少保留第一条核心规则，溢出通过 `FixedUsage.CoreOverflow/OverflowTokens` 报告。边界仍受 audience / 渠道可见性 / fictional 过滤。
- `auto_extract`：每轮结束后抽取候选记忆；群聊/公开会话不参与抽取。
- `llm_extraction_enabled`（默认关闭）：开启后用模型做抽取，失败自动降级规则抽取；`extract_model` 指定 `model_list` 中的模型名，留空时回退轻量模型（`routing.light_model`）再回退主模型。模型输出按非可信数据处理：`layer` 只允许 `profile`/`episodic`，数值裁剪到 `[0,1]`；`review_required` 开启时全部候选进入待审核。抽取 prompt 版本记录在 `sources.prompt_version`（`extraction_prompt_v1`），抽取模型记录在 `sources.extraction_model`。
- `review_required`：新抽取的未知领域记忆进入待审核队列，不进入提示词。
- `boundary_proposal_channels`：允许发起模型 boundary 提案的 Web 聊天渠道名，只接受 Pico 类型实例；字段缺失时默认 `["pico"]`，显式空列表禁用该能力。即使 IM 实例名称被列入，也会因渠道类型不是 Pico 而被忽略。提案在记忆后台批准前不会写入实际记忆，也不会进入提示词。
- `private_channel_exclusions`（0.7.3）：默认所有渠道都能读取 `audience=private` 的记忆；把不想读取的渠道加进排除列表即可，设置页提供默认全选的复选框。旧字段 `private_channels` 已废弃且不再读取。群聊/公开会话无论配置如何始终不可见（0.7.10 起提示词与工具路径同样强制执行）。
- `inject_fictional`：是否把角色扮演/虚构记忆注入真实对话，默认关闭。
- `allowed_chat_recipients`：非空时，每次实际 Provider 调用（主调用、fallback、重试、流式）都检查 `provider` 或 `provider/model`；未列入返回不可重试的 `memory egress denied`。空列表是兼容放行，不是严格默认拒绝。
- `proactive_recall_enabled`：主动联系总开关，**默认 `false`**。需要同时开启 heartbeat（`heartbeat.enabled`）；关闭时不读取静默时间、不创建候选。
- `proactive_silence_hours`：静默阈值，默认 72 小时。最近一条真实用户消息距今超过该阈值才会生成一次静默问候候选；内部渠道与 CLI 不计入活动时间。
- `proactive_daily_limit` / `proactive_topic_cooldown_days`：每日主动消息上限（默认 3）与同话题冷却（默认 3 天）；静默问候天然每渠道每日最多一次，这两个上限在后续触发器（承诺到期、语气问候）中生效。
- `domain_routes`：把渠道（`channel`）或单个会话（`channel` + `chat_id`）映射到记忆域。精确 `channel+chat_id` 优先于渠道级；未匹配的请求留在隔离的 `legacy_unassigned` 域。域必须先用 Dashboard 或 `POST /api/memory/domains` 创建（owner 操作）；模型不能提供或选择域。
- `semantic_retrieval_enabled`（默认关闭）：开启语义检索通道。需要同时配置 `embedding_model`（`model_list` 中的 OpenAI 兼容模型名，须支持 `/embeddings` 端点）。查询向量走 LRU 缓存（128 条、TTL 10 分钟），失败自动退回四通道词面/时间检索；条目向量由后台 worker 每 5 分钟分批回填。后台「创建索引」按钮可手动触发全量回填；`entry_embeddings` 或 `entry_embedding_chunks` 表不存在时不会执行并提示先迁移。文本会发送到该模型配置的 Provider（外部 API 即外发记忆正文），向量只存本地主库。
- `semantic_min_similarity`（默认 `0.50`）：语义候选余弦低于该值时直接丢弃；范围 0–1，填 0 使用内置默认。
- `retrieval_min_score`（默认 `0.12`）：最终得分低于该值的候选会被丢弃，因此没有真实答案的查询可以返回空结果，而不是强行给出 top-k。短关键词查询内部使用更高的 `0.15` 下限。范围 0–1，填 0 使用内置默认。
- 长条目使用可选表 `entry_embedding_chunks` 做分块索引：每块建议 400–800 字符（最长 600，短段合并，单条最多 32 块），并带上首行标题。检索时同一 entry 取最佳块的余弦；尚未回填分块的条目继续使用旧的整条向量，但整条向量只作为召回兜底、权重低于块证据。`memory` 工具返回命中的块片段（仍带 entry ID），提示词注入标记为 `layer/realm/chunk`，不再倾倒整条长文。
- 关键词查询（≤6 字符）以 FTS/BM25 与锚点为主，语义只占低权重；长句/疑问句以语义为主。短查询没有词面命中时才允许高阈值语义兜底，避免短画像条目淹没关键词查询。`几天`、`多少天`、`多久`、`多长时间` 这类数量/时长查询走 temporal 画像：明确写出时长的条目（如 `7天`）获得直接证据分，优先于只泛泛提到主题的条目。
- 排序后使用 MMR（λ=0.75）抑制近重复版本；`memory` 工具（`AllLayers`）最多保留 2 条 profile 结果；`inject_fictional=true` 时 real/work 与 fictional 交替合并，而不是在同一池里无序混排。
- `backup_retention` / `backup_auto_enabled` / `backup_interval_hours`：归档保留数（1–20，默认 2）、自动记忆备份开关（默认关闭）与间隔（1–720 小时，默认 24）。自动备份只覆盖记忆库，不自动创建整机归档。
- 伴侣状态（0.9.30，全部默认关闭）：`companion_mood_enabled` 助手情绪、`companion_mood_half_life_hours` 半衰期（1–72，默认 12）、`relationship_stage_enabled` 关系阶段与门控、`narrative_enabled` 关系里程碑。关闭时无派生写入、无固定块注入；详见下文「伴侣状态」。

## 记忆分类

| 字段 | 取值 | 说明 |
|---|---|---|
| `realm` | real / fictional / work / unknown | 真实用户事实 / 角色扮演 / 工作流程 / 待审核 |
| `layer` | persona / profile / relationship / episodic / procedural / boundary | 人设 / 画像 / 关系 / 事件 / 流程 / 边界 |
| `status` | active / pending_review / superseded / archived | 生命周期 |

`relationship_state` 保存称呼、关系阶段、亲密度、纪念日等当前状态；`personas` 保存版本化人设。`predicate` 使用受控词表，`facet` 区分同一 predicate 下的不同侧面；只有 profile 的单值事实或显式 `supersedes_id` 会自动覆盖旧值。`boundary` 规则与基础内容共享固定块预算，但基础内容最多使用固定块的 70%，为边界保留独立额度；第一条核心规则不会被静默丢弃，超出部分记入 `FixedUsage.OverflowTokens` 并置 `CoreOverflow`。

schema v3 新增：

| 字段 | 说明 |
|---|---|
| `event_time_precision` | exact / date / approximate / range / narrative / planned / unknown |
| `event_timezone` / `event_time_source` | IANA 时区；user_stated / model_inferred / imported / corrected |
| `valid_from` / `valid_to` | 有效期区间，修正后旧值仍可回溯 |
| `pinned_core` | 受保护的核心规则，自动写入不能覆盖 |
| `sources.evidence_text` | 记忆对应的原句证据 |
| `memory_relations` | 类型化关系边（supersedes / contradicts / related_to / caused_by / influenced_by / fulfilled_by / next_scene / part_of） |
| `memory_operations` | 治理日志；forget 只存内容指纹，不存正文 |

## 自动抽取

每轮结束后只处理明确的用户陈述：句首的 `记住/记一下/别忘了`、称呼、偏好/过敏、生日/纪念日和带日期的事件。普通聊天、角色扮演关键词（`设定/扮演/剧情/人设/世界观/虚构/故事线`）以及助手回复都不会被自动保存。

写入防火墙在这些分支之前执行：

- 看起来像台词或设定稿的句子（引号或 `【...】` 占正文一定比例）整体跳过。
- `记住` 只在句首生效，所以角色扮演里的“记住，我所有的反抗……”不会变成用户画像。
- 称呼提取忽略引号内的内容和「你叫我什么？」这类疑问句。
- 情绪短句（`今天好累`、`抱抱`、`想你了`）只更新带 24 小时 TTL 的 `current_mood`，不落条目。

`auto_extract` 开启时，turn 结束会写入 `memory_jobs` 的 `extraction` 任务；payload 只含 session、origin event 和来源正文的 keyed digest，不保存聊天正文。worker 从已持久化会话中重新读取消息并校验 digest；成功（包括 0 条候选）写入不含正文的治理回执，载荷无效等永久失败进入 blocked，暂时失败按退避重试。进程退出后未完成任务仍可由后续 worker 处理。

开启 `llm_extraction_enabled` 后，worker 在规则闸之后调用抽取模型：纯情绪短句仍只更新关系状态，疑似台词/设定稿仍直接丢弃，模型不会被调用。模型返回结构化候选（`text/subject/predicate/facet/layer/importance/confidence`）与 `mood_concern`（供主动联系使用）；调用超时或解析失败时降级回规则抽取，治理回执 reason 记录 `llm_fallback_rules`，成功记录 `extraction_completed_llm`。两条路径共用同一套写入治理（去重、证据原文、来源事件、审核状态）。

## 主动联系

主动联系**默认关闭**，开启条件：`memory.proactive_recall_enabled=true` 且 heartbeat 服务已启用。heartbeat 每轮按以下优先级评估，**每轮最多注入一条候选**：

1. **承诺到期**：`memory_commitments` 中 `confirmed` 且 `due_at` 已过、尚未 fulfilled 的承诺；
2. **计划候选**：`memory_recalls` 中 `scheduled_at` 已到的 candidate（纪念日等）；
3. **语气问候**：LLM 抽取返回 `mood_concern=low/high` 时创建的候选（同一消息只创建一次）；
4. **静默问候**：最近真实入站消息超过 `proactive_silence_hours`（默认 72 小时）时，由模型决定发一条简短问候或 `HEARTBEAT_OK` 保持沉默。

- **限频**：四类触发器共享每日上限 `proactive_daily_limit`（默认 3，本地自然日）与同 topic 冷却 `proactive_topic_cooldown_days`（默认 3 天）；静默问候另有"渠道+自然日"去重，同日不重复。
- **渠道防护**：最近活跃会话是群聊/公开渠道（`group`/`channel`/`room`/`public` 等）时全部触发器跳过，私密主动内容不会降级投递到共享会话。
- **防重与状态机**：承诺按承诺 ID 去重，语气按来源事件去重；状态机为 candidate → prepared → sent / cancelled / delivery_unknown / failed，超时或异步投递不会被当作成功。
- **投递**：走 heartbeat 现有消息总线与 `allowed_chat_recipients` 检查；`send_tts`/`send_image` 等显式工具不自动触发。
- **不判违约**：到期只生成提醒候选，不生成指责性文案；承诺不会因到期自动判"失约"。
- **语气分流**：`mood_concern=low` 生成温和关心，`high` 生成“给空间”的低压力提示；两者都不会提及情绪检测或追问细节。

## 伴侣状态（默认关闭）

0.9.30 新增三项可选能力，全部默认关闭；关闭时不写任何派生状态、不注入新提示词，行为与 0.9.21 一致。

| 配置 | 默认 | 作用 |
|---|---|---|
| `companion_mood_enabled` | `false` | 助手侧情绪状态，由关系事件驱动并随时间衰减 |
| `companion_mood_half_life_hours` | `12` | 情绪衰减半衰期，范围 1–72 |
| `relationship_stage_enabled` | `false` | 关系阶段、证据评估与主动联系门控 |
| `narrative_enabled` | `false` | 关系里程碑（共同经历） |

### 助手情绪

- 状态保存在 `relationship_state` 的内部键 `ai_mood`，只记录 `valence`/`energy`/原因码与基线时间，**不保存用户原文**。
- 事件来源：用户分享好消息、语气变冷、久未联系后回归、感谢/关心、主动联系是否被回应、阶段确认。纯情绪短句仍走规则路径，疑似台词/设定稿不调用模型。
- 读取时按半衰期衰减，没有后台衰减任务；重启后按基线时间继续衰减。
- 只在私聊固定块渲染一行状态与语气提示，且明确要求模型不要提及该状态、不要因此索取回应或制造愧疚。群聊/公开渠道不注入。
- 不自动触发语音；用户明确要求语音时，情绪只影响 `send_tts` 的 `style`/`voice_request` 描述，provider 自定义预设会忽略该描述。不动态修改全局温度。

### 关系阶段与保护模式

- 阶段为 `acquaintance`（初识）、`familiar`（熟悉）、`close`（亲密）、`dependent_risk`（保护模式）。
- **系统只写候选**：每日首次私聊入站或 owner 打开关系页时评估一次，写入 `relationship_stage_candidate`；阶段本身必须由 owner 在关系页确认。确认时校验候选时间戳，并发变化返回 409。
- 证据包括活跃天数、消息数、共享记忆深度、里程碑数与感谢/提及计数；只统计 `realm=real`、私聊内容，不使用角色扮演数据。
- 门控只收紧不放松：阶段可以降低主动联系上限、延长静默阈值与冷却，但不能突破 owner 配置变得更频繁。
- `dependent_risk` 是保护态，不是更高亲密度：降低主动联系、禁用独占/排他话术、提示现实支持、不推进亲密话题。owner 可在关系页退出保护模式。
- **危机边界**：自伤/自杀等表达不进入关系状态机，也不作为依赖信号；现有敏感分级仍会提高保护级别，危机干预不在本能力范围内。

### 关系里程碑

- 复用 `entries`：`layer=episodic`、`facet=关系里程碑`、`attributes.milestone_kind`，可选类型为 `first_meet`、`first_deep_talk`、`first_help`、`first_conflict_repair`、`anniversary`、`manual`。
- 模型/规则生成的里程碑候选**强制 pending**，owner 在 review 中确认后才 active；owner 手动通过 `POST /api/memory/entries` 添加里程碑时自动补 `milestone_kind=manual`，默认为 active。
- 固定块只注入最多 3 条 active 里程碑，并在基础预算内预留最多 60 tokens；pending 不出现。遗忘条目后自然消失。
- 第一版不自动检测“争吵后和好”，该类型只允许 owner 手动记录。

### 管理入口与限制

- 设置页可开关三项能力并调整半衰期；关系页可查看当前阶段、候选、证据与助手状态，执行确认/拒绝/退出保护模式/重新评估/清除状态。
- 新增 `POST /api/memory/relationship/stage` 与 `DELETE /api/memory/relationship`；删除只允许派生键（`ai_mood`/`relationship_evidence`/`relationship_stage*`），用户事实键不可删。
- 关系状态在 schema v4 中主键为全局 `key`，默认且当前只支持 `legacy_unassigned` 单域。启用 `domain_routes` 的用户，关系状态/情绪/阶段仍只写 legacy，非 legacy 域不可见；真正多域需要重建主键，单独立项，不在当前能力范围。

## 多域路由

store 层按 `domain_id` 隔离条目与 persona；关系状态当前只支持 `legacy_unassigned` 单域（见上一节）。`domain_routes` 补上请求级路由：每条入站消息按渠道/会话解析一次域，写入（自动抽取、`memory` 工具）、检索（固定块 + 查询相关块）与主动联系都使用同一个域。未配置路由时行为与之前完全一致（`legacy_unassigned`）。

- **域创建是 owner 操作**：`POST /api/memory/domains`（或 Dashboard「记忆域」区块）。路由引用的域不存在时仍按该域隔离（不会回退到全库视图），owner 可在 Dashboard 修复。
- **persona 按域隔离（0.9.16）**：`personas` 表新增 `domain_id`；固定块优先取当前域的 active persona，该域没有时回退 `legacy_unassigned` 的全局默认 persona。不同域各自维护 active persona，激活一个域不会取消另一个域。群聊/公开会话的抽取跳过与 audience 规则不因域路由改变。
- **兼容**：旧 `config.json` 无需改动；`domain_routes` 缺失即全员 legacy，与 0.9.6 行为一致。

## 来源事件与撤回

0.7.25 起，入站自动抽取和 `memory` 工具写路径都由宿主生成稳定的 `origin_event_id`（`"oe_" + content hash`），模型不能提供或覆盖；来源行指向对应 origin event。同一条事实来自多条消息时会合并为一个条目，但保留多个 `sources`，每个来源各自指向一个 origin event。

`POST /api/memory/origins/{id}/unavailable`（必须 `confirm=true`）记录可信编辑或撤回：只把该 origin event 标记为不可用，然后重新评估条目支持度。仍有其他可用来源时保持 `supported`；没有任何可用来源时把条目置为 `evidence_status=unsupported`、`freshness=stale`，事实本身不删除，留给 owner 复核。

## 去重与冲突

写入时按顺序执行：

1. 归一化 + `sha256` 精确去重。
2. 已知模板折叠（例如旧版“判断是否值得长期记住”的重复任务）。
3. 中文 bigram Jaccard ≥ 0.75 或 SimHash Hamming ≤ 3 近似合并。
4. 同 `realm+subject+predicate` 不同值触发 supersede，旧值保留为历史。
5. `unknown` 默认进入待审核。

## 搜索语义

`memory` 工具的 search 默认查全部 layer，支持 `realm` / `layer` / `predicate` / `facet` / `status` 过滤与 `limit`（1–50，默认 20，越界钳制）。0.7 起它使用真实请求渠道，与注入共用同一套可见性规则：`audience=private` 的记忆对所有未排除的渠道可见（`private_channel_exclusions`），群聊/公开会话永远不可见。群聊/公开会话还只允许 `realm=real`：显式请求 `fictional/work` 返回 `ErrRealmNotAllowed`，低层 Store 也在 SQL 中以 `e.realm='real'` 交集强制。提示词注入使用更窄的检索路径：只取 active 的 relationship / episodic / procedural，按相关性过滤，并继续执行 audience / 渠道 / fictional 隔离。relationship 条目单次最多注入 2 条，避免长关系设定挤掉事件和流程。

0.7.20 起，模型只保留 `add / search / inspect / 非核心 correct / legacy capsule / forget 预览` 白名单，全部经过 `MemoryService` 并携带可信 domain / channel / channel type / chat kind。`confirm`、归档/恢复、所有关系状态写入，以及任何 force/pinned 变更都只能由 owner 在 dashboard 或 CLI 执行；模型不能创建可执行计划。boundary 是唯一例外：来自 `memory.boundary_proposal_channels`（仅 Pico 类型 web chat，默认 `["pico"]`）的模型请求可以生成 pending `boundary_add` / `boundary_correct` 计划；计划在 owner 于记忆后台批准前不会写入实际记忆，也不会进入提示词。IM 渠道不能创建这类提案，模型、IM 和 CLI 都不能批准。密码、验证码、API Key、私钥在 `Store.Add` 层直接拒绝，工具、API、自动抽取和导入都不能绕过；英文 `password/passwd/bearer/常见 token 格式` 同样拦截。

FTS/LIKE 的 status/domain/realm/audience 过滤进入 SQL 后再应用候选上限；不可见记录不会先占满 100 条候选、再把合法记忆挤掉。

两条路径共用混合候选集：

1. **Anchor**：`facet`、`predicate`、`subject` 或首行 `【...】` 标题的精确/包含命中；pinned 条目命中锚点后无条件置顶。
2. **FTS5**：三个字及以上的短语匹配；没有 trigram 分词器时降级为 `unicode61`。
3. **LIKE**：一到两个汉字的短查询，以及 FTS 命中少于 5 条时的召回兜底。
4. **时间通道**：相对时间短语转成区间，与 `event_at` 或 `valid_from/valid_to` 求重叠。
5. **1-Hop**：从 Top 种子沿 related/caused/fulfilled/next_scene 扩展，目标节点重新做 status / realm / scope / audience 校验。
6. **语义通道**（可选，`semantic_retrieval_enabled`）：查询与条目分别用 `embedding_model` 计算向量后按余弦相似度召回 top-20，再并入同一去重集合与层配额（relationship ≤2、其他 ≤6）。可选分块表有数据时，entry 的语义分取最佳块余弦，而不是整篇平均；低于 `semantic_min_similarity` 的候选被丢弃，最终分低于 `retrieval_min_score` 的结果被丢弃，因此无答案查询可返回空。权限过滤（status/realm/audience/domain/layer）在 SQL 中与向量查询联动，先过滤后打分；只使用与条目当前正文 `content_hash` 匹配的向量，换模型后旧模型的向量按 `model` 列隔离、不参与检索，由回填 worker 逐批补齐新模型向量。提示词检索与 `memory` 工具的 search 都装配查询向量，并共享同一份 LRU 缓存（128 条、TTL 10 分钟）；工具路径的任何失败（无模型、超时、维度错误）自动退回四通道词面/时间检索。排序后通过 MMR 与 realm/profile 配额减少重复版本与短画像刷屏。

语义通道依赖可选表 `entry_embeddings` 与 `entry_embedding_chunks`：全新数据库自动创建；旧 v4 库需要显式运行 `picoclaw memory migrate` 才会建表（幂等、先备份），在此之前语义开关自动无效（其余检索不受影响）。语义检索**默认关闭**，未开启时不生成向量、不扫描；开启后检索为全向量扫描 + 余弦计算，万级条目内无感，十万级需评估主机内存（当前不做量化或近似索引）。忘记录入会通过删除触发器与条目同事务清除向量。仪表盘迁移页的 `optional_migrations` 会列出待创建的可选对象（`entry_embeddings`、`entry_embedding_chunks`）；可选迁移不阻塞启动，也不计入 `needs_schema_migration`。/memory 设置页的「语义检索」区块在缺表时直接显示提示与「执行迁移」按钮，无需切换页面；「创建索引」会同时回填整条与分块向量，并返回 `chunks_processed`/`chunks_remaining`。

固定块（基础内容 + boundary）最多使用总预算的 50%，其中基础内容再限制为固定块的 70%；`budget_tokens` 的剩余额度给检索。boundary 参与固定块预算，但第一条核心规则始终保留，即使它单独超限；裁剪与溢出通过 `FixedUsage.BoundaryCut/OverflowTokens/CoreOverflow` 暴露且为真实赋值。固定块耗尽预算时检索为 0，不再强制注入最低 200 token。过期条目在 Search、FTS/LIKE、时间、1-hop 和 capsule 中都在 SQL 过滤阶段排除。

## 一次性升级向导（0.7.26）

从 0.7.20 升到 0.7.25 时，如果出现 `default_domain_missing`、`entries_without_domain` 或历史 `cancelled_cleanup_jobs`，打开 `/memory` →「数据库维护 → 修复」→「一次性升级向导」。该向导是显式 owner 操作，不在启动时自动修改数据库。

执行顺序：

1. 预览 Schema、默认域、orphan entries、历史 cleanup job 和所有剩余阻塞；
2. 强制备份主库与独立账本；
3. 执行 v3 → v4（如需要）并恢复已知的 `legacy_unassigned` 默认域，不猜 owner；
4. 把无法验证的历史 `cancelled/blocked/failed` cleanup 任务结案为 `legacy_closed`，记录 `legacy_cleanup_unverified` 审计；
5. 重算恢复门禁，并返回 `restart_required`。

向导完成后必须重启 gateway/launcher，页面才会提示长期记忆重新加载。**数据库 ready 不等于运行中的进程已恢复**；0.7.26 修复了启动预检错误关闭共享 Store 的问题，仍建议按提示重启后复查 `recovery-status`。

`legacy_closed` 表示“不再阻塞长期记忆”，**不表示原始会话副本已经验证删除**。报告中会保留 `residual_risk` 和备份路径。向导不会结案 pending/running cleanup、pending/blocked ledger intent 或不支持的 Schema；这些情况仍需要人工处理。

## 数据库迁移（schema v4）

0.7.2 起不再在启动时自动迁移：已有 v3 数据库（或缺对象的 v4 库）会以故障关闭模式打开，普通读写返回 `schema migration required`，需要在 `/memory` → “数据库维护 → 迁移”或 `picoclaw memory migrate` 显式执行。全新数据库直接初始化为 v4。

本版本只提供 `v3 → v4` 一段升级；旧的 v1 → v2 → v3 迁移链已删除。v1/v2 数据库会被明确拒绝，必须先用 0.6.x 打开一次升到 v3。v4 增加归属域与渠道绑定、处理用途许可、来源事件、依赖/任务/计划表、摘要证据、承诺与回忆，以及独立遗忘账本。

迁移是一段带守卫的升级：

1. 创建 v4 新表（`CREATE TABLE IF NOT EXISTS`）。
2. 按事务外算好的列存在性计划补齐 v4 列。
3. 逐字段重建 `sources`：保留证据原文、模型、prompt 版本、置信度、确认标志与 `message_id`；旧表缺失的列才用显式默认值。
4. 建立隔离域 `legacy_unassigned`，把精确指纹索引改为 `(domain_id, content_hash)`。
5. 整段成功后才在同一事务里写入 `schema_version=4`。

其他保证：

- 先写 `VACUUM INTO` 备份到 `memory/backups/`：主库与 `forget-ledger.db` 各生成一份快照，各自只保留最新 2 份。
- 重复执行安全；当前版本的库第二次运行报告零变更。
- FTS5 在事务前探测；缺失的投影会重建，完全没有 FTS5 时记录 `none`，不会导致数据库打不开。
- 可重建的索引、触发器和 FTS 由同一段幂等逻辑修复；`entries/sources/memory_operations/memory_jobs/memory_change_plans` 等业务、义务或审计表丢失时返回 `non_repairable`，必须恢复备份，不能创建空表冒充修复。
- 0.7.20 起全新空库的 base+v4 建表、默认域、revision 与 `schema_version` 在同一事务完成；部分初始化不会留下“假 v4”。
- 已删除的 v3 数据修复（硬编码改判、生日恢复）不会重放；仍需这些修复的库请先运行 0.6.x。

`forget-ledger.db` 与 `memory.db` 同目录、使用独立 HMAC 密钥。0.7.20 起：

- 迁移/修复备份会同时保存主库与账本快照；恢复时必须成对使用。
- 已有 v4 库的账本缺失、key 损坏或身份字段不完整时，读取仍可用，但 `forget` / `replay-forget` 故障关闭，不会静默创建新账本或重置身份。
- 全新数据库和 v3 → v4 迁移允许创建第一份账本；并发首次打开通过 `_txlock=immediate` 保证只产生一个身份。
- 0.7.25 起账本新增 `forget_receipts`（按 `backend + locator_key` 记录状态）和 `forget_journal.blocked_reason/updated_at`；这些是独立账本的增量，主库 schema 仍为 v4。
- `replay-forget` 默认只输出 preview；只重放 eligible intent，`blocked/unsupported/unapproved` 一律不执行。manifest v2 逐目标记录 domain 与 `expected_revision`；legacy manifest 没有 revision 时要求内容 HMAC digest proof。API 需 `confirm=true`，CLI 需 `--yes`；blocked/failed/cancelled cleanup 通过 `requeue-job` 创建 successor。
- `memory forget-audit` 只读报告历史 forget 操作，不自动补账本或删除；历史 `content_hash` 没有 domain，不能用于自动清理。
- 恢复后用 `picoclaw memory ledger-verify --backup <账本快照>` 校验 UUID/key_id 与 seq/pending 水位；身份不一致返回非零退出码，不能继续用它重放遗忘。

可以在 `/memory` 的“数据库维护 → 迁移”页一键执行，也可以运行：

```bash
picoclaw memory migrate
```

完整步骤见 [Memory Schema v4](../reference/memory-schema-v4.zh.md)。

## 数据库备份与还原

记忆设置页的「备份与还原」卡片有两个范围。

### 记忆备份

记忆备份先重试合并 WAL，再在 `memory/backups/` 生成 `memory-backup-<时间>.tar.gz`，内含 `memory.db`、`forget-ledger.db` 与 `manifest.json`。两个数据库在同一个逻辑时点快照：PicoClaw 在整个快照期间对主库和账本分别持有 SQLite `BEGIN IMMEDIATE` 写事务，再用 `VACUUM INTO` 导出。manifest 记录 `pairing_version`、Schema 与主库 revision、账本 UUID/key ID、最高 seq、pending/blocked/applied 数量、义务摘要、SHA-256 与大小。新归档写入后会回读并按 manifest 与配对证明校验，通过后才列出；checkpoint 持续 busy 时会在结果中警告。只保留配置的数量（`memory.backup_retention`，默认 2）。

还原校验是严格的。活动账本缺失、损坏、不可读或查询失败时，常规还原会被拒绝，不会当作“没有账本”放行。同身份归档必须包含活动账本的全部义务，且 request/selector/manifest 身份一致、状态相同或更新；旧账本、key ID 不同，或水位相同但义务不齐的归档都会被拒绝。只有目标确实未初始化（没有条目、没有处理历史、没有账本义务，例如真正空白的 workspace）时才允许异身份迁入。校验在排队还原时和移动任何文件之前各执行一次。

### 整机迁移

整机归档位于 `PICOCLAW_HOME/backups/full-backup-<时间>.tar.gz`，包含 `config.json`、`.security.yml`、`launcher-auth.db`、`model_catalogs.json`、home 下的 `skills/` 与 `state/`，以及 workspace 中的会话历史、人格文件、cron 状态和一致的 SQLite 快照。`workspace/memory/backups`、`workspace/media`、logs、cache、`runtime-user-env`、`.git`、`node_modules` 和嵌套备份会被排除。每个文件都有校验和，内嵌 SQLite 都会做完整性检查。

归档包含 `.security.yml` 的明文密钥；文件权限 0600、目录 0700，**不提供加密**。请按敏感数据保管。整机迁移要求 `memory.db_path` 解析后位于 workspace 内；外部绝对路径的记忆库请先移入 workspace，或改用记忆备份。

整机还原会替换配置、密钥、home 状态和 workspace。它由 launcher 在**读取配置之前**应用，因此必须完全重启 PicoClaw；只重启网关不会生效。CLI 用户可在完全停止 gateway 后执行：

```sh
picoclaw memory restore --full --archive full-backup-....tar.gz --yes --apply
```

还原前会把当前配置、密钥和 workspace 移到 `backups/pre-full-restore-*`。配置加载、记忆校验、v3 迁移、账本比较或恢复后结构校验失败时自动回滚；如果回滚本身无法完成，错误会明确给出保全原件所在的回滚目录，不会虚报成功。替换前会记录回滚清单，按逆序把所有已移动路径恢复到原位置，因此自定义的绝对 workspace 或配置路径也会回到原位。路径重叠和跨文件系统移动会在移动任何文件前被拒绝。若记忆归档的遗忘账本比当前账本旧，会被拒绝，避免已遗忘内容复活。

整机归档解压有累计预算：最多 50,000 个条目、展开总计 16 GiB、单条目路径 4,096 字节且深度不超过 64 级、`home/config.json` 最大 32 MiB、manifest 最大 2 MiB，gzip 尾部最多 1 MiB。manifest 与实际条目清单双向核对，并逐个校验文件摘要与大小。解压先在暂存目录进行；失败会清理暂存产物，不会触碰旧安装。

### 计划、取消与校验

`memory.backup_auto_enabled`（默认关闭）与 `memory.backup_interval_hours`（默认 24）让 gateway 自动创建**记忆库**备份；`memory.backup_retention` 同时控制记忆与整机归档保留数（1-20，默认 2）。

待还原会显示归档名、大小、SHA-256 与申请时间，并可在重启前取消。还原完成后，仪表盘显示最近还原报告与恢复后健康状态（Schema、账本、待处理 intent 与 cleanup backlog）。如果某个 `applied` 账本义务在恢复后的主库中找不到对应的删除/重放操作记录（`applied_unverified` / `applied_forget_unverified`），即使账本本身可读，恢复健康仍保持未就绪。

常规还原命令和仪表盘不会替换无法比较的账本。显式灾备路径只允许 owner 执行，并且必须提交精确短语：记忆归档用 `REPLACE-UNVERIFIED-MEMORY-LEDGER`，整机归档用 `REPLACE-UNVERIFIED-FULL-INSTALL`；归档本身仍会校验，旧安装会被隔离进回滚目录。当前构建未把该灾备路径暴露为常规 CLI 参数或仪表盘按钮；标准 `memory restore`/`cancel-restore` 命令保持原有预览与 `--yes`/`--apply` 行为。

CLI 等价命令：

```text
picoclaw memory backup [--full]
picoclaw memory list-backups [--full]
picoclaw memory restore --archive NAME [--full] [--migrate] [--yes] [--apply]
picoclaw memory cancel-restore [--full]
```

不带 `--yes` 时只做校验预览；`--apply` 可立即应用记忆或整机还原，但必须先停止所有 PicoClaw 进程（包括 gateway）。

`PICOCLAW_HOME/.locks` 下的跨进程锁使用操作系统建议锁，按规范化资源路径（home、workspace、数据库与备份目录）建立锁键。Gateway 启动、快照创建、暂存、取消以及记忆/整机还原共用同一组锁：共享锁允许备份与运行中的 gateway 并存，替换操作使用独占锁。锁文件在持锁期间不会被删除，不要手工删除 `.locks` 下的条目。配置写入在配置文件同目录的 `.locks`（默认 `PICOCLAW_HOME/.locks`）中使用独立 `config-write` 命名空间，`LoadConfig` 获取共享读锁；Cron 对 `<workspace>/cron/jobs.json` 的修改使用 `<workspace>/cron/.locks` 下的跨进程锁串行化。

整机备份/还原的锁语义：创建整机备份（`CreateFullBackup`）与排队还原（`RequestFullRestore`、归档暂存）对 home 数据路径持**共享**锁，同时对备份目录持独占锁；应用已排队整机还原（`ApplyPendingFullRestore`）则对 home、备份目录、配置、workspace 与记忆库目录全部持**独占**锁。因此当整机备份仍持有共享锁时，重启应用还原会等待 `restoreLockWait`（30 秒）后返回明确的“another full backup or restore is running”错误，不会死锁。运维上请等运行中的整机备份完成（或停止它）后再重启应用还原。

### 清理租约与修复预览

清理任务使用带 fencing 的租约：每次领取写入唯一 `lease_owner` 令牌，worker 在清理期间续租，最终回执、失败、阻塞和完成更新只有在令牌仍归属本次领取时才能成功。租约过期的 worker 不能续租、完成，也不能覆盖新一次尝试写入的回执。在删除前中断的 `running` 尝试不会被自动提升为 `verified_absent`：仅凭 `root_no_match` 不能证明副本已不存在，必须等每个 locator 都有 `removed` 或显式缺失证明后任务才能完成，否则保持 blocked。

批量**修复**（按 realm / layer / audience 重新分类）是两步操作。`POST /api/memory/repair/preview` 返回 `count`、`filter_fingerprint` 与 `revision`；`POST /api/memory/repair/apply` 要求携带相同筛选条件同时提交 `filter_fingerprint`、`expected_count` 与 `expected_revision`。如果预览后条目发生变化，apply 返回 HTTP 409 且不写入任何内容。备份与还原仍是独立的 owner 确认操作。

## 后台页面

启动 launcher 后打开 `/memory`：

- 概览：条目统计、数据库大小、关系状态、归档操作。
- 数据库维护 → 迁移：查看 schema 版本、空 predicate、relationship 数量、pinned 核心、关系边、FTS 行数与 tokenizer，并一键备份迁移；当前按钮执行 v3 → v4。
- 记忆库：服务端分页（每页 100 条）、搜索、筛选、编辑、归档、恢复；表格固定列宽，详情面板独立滚动。
- 审核：确认真实记忆 / 标记虚构 / 标记工作 / 忽略。
- 治理：查看来自允许 Web 聊天的 `boundary_add` / `boundary_correct` 待审批提案，核对正文、realm、importance 后批准或拒绝；提案不会提前进入提示词。
- 关系与人格：称呼、阶段、纪念日、边界、人设版本；人设可设置 realm / audience / scope。
- 设置：预算、自动抽取、私有渠道；旧 workspace 导入只提供 CLI 命令说明，不在页面读取宿主机路径。
- 数据库维护 → 修复：按 realm / layer / status / audience / 关键词预览并批量迁移。预览返回筛选指纹、数量和 revision；apply 必须携带这三个值，预览过期时返回 409。执行前自动用 SQLite `VACUUM INTO` 备份。

## CLI

```bash
picoclaw memory migrate
picoclaw memory repair --dry-run
picoclaw memory inspect <id>
picoclaw memory rebuild-fts
picoclaw memory forget <id> [--yes --expected-revision <r>]
picoclaw memory forget-audit --limit 1000
picoclaw memory replay-forget [--yes]
picoclaw memory cleanup          # 消费 forget_cleanup；gateway 启动时也会自动运行
picoclaw memory requeue-job <job-id> --yes   # 为 blocked/failed/cancelled cleanup 创建 successor
picoclaw memory recovery-status             # 输出长期记忆就绪状态；未就绪时非零退出
picoclaw memory ledger-verify --backup <账本快照>
picoclaw memory rotate-ledger-key [--yes]
picoclaw memory backfill-embeddings [--max-batches <n>]
picoclaw memory search <query> [--limit 20 --domain <id>]
picoclaw memory capsule --preset t0_compact
picoclaw memory import --from /path/to/old-workspace
picoclaw memory audit
picoclaw memory stats
picoclaw memory compact --retention-days 365
picoclaw memory export --out memories.jsonl
picoclaw memory render   # 可选 Markdown 导出，不会被运行时读回
```

`memory import` 是唯一会读取旧 `MEMORY.md` 的命令，且只允许 CLI；HTTP `POST /api/memory/import` 返回 410。导入内容默认 `private`、`pending`、`legacy_unassigned`。`memory forget` 不带 `--yes` 时只预览；真实删除必须同时提供预览中的 `--expected-revision`，修订变化会冲突。`memory replay-forget` 默认 dry-run，`--yes` 才按 manifest 重放。`memory cleanup` 必须离线运行（检测到 gateway PID 会拒绝），同时清理 JSONL 与 Seahorse；存在 `unavailable/outcome_unknown`、missing locator 回执或 pending/running/blocked/cancelled backlog 时返回非零。`memory requeue-job` 为 blocked/failed/cancelled cleanup 创建 successor，旧行标记 `superseded`。`memory recovery-status` 输出就绪状态，未就绪时非零退出。`memory forget-audit` 只报告历史操作，不修改数据。

## 1.3.5 新增能力

- **`/incognito` 无痕模式**：切换当前会话为无痕模式，期间不写入长期记忆条目、不触发自动抽取，也不持久化该会话的 Seahorse/Evolution 产物。
- **多域 `relationship_state` 与 `capsule`**：关系状态与胶囊（`capsule`）按记忆域隔离，零迁移实现（主库仍为 v4）。
- **账本 HMAC 密钥轮换（`ledger_keys`）**：`picoclaw memory rotate-ledger-key` 默认预览当前活动与历史密钥 ID；加 `--yes` 后将旧活动密钥退役并生成新的 32 字节 HMAC 密钥，历史密钥保留在 `ledger_keys` 表中以确保旧账本选择器仍可校验。
- **跨备份来源撤回（`origin_retractions`）**：来源事件撤回记录保存在独立 `forget-ledger.db` 的 `origin_retractions` 表中，并跨备份/还原同步，防止回滚后已撤回来源复活。
- **持久 `MemoryUseManifest`**：轮次与摘要将其引用的条目、簇与关系键持久化到 `memory_dependencies`（`dependency_type='used_in'`）；遗忘操作在删除前统计依赖并在原因中记录 `used_in_deps=<n>`。
- **事件时间抽取**：LLM 与确定性事件时间抽取会对时间戳、时区与精度做严格校验后写入 `event_start`/`event_end`。
- **B 段自动主题建议与共同经历时间线**：支持自动主题簇建议与按时间排序的共同经历时间线视图。
- **摘要开关与工具转发防泄露守卫**：`memory.summary_enabled` 控制是否启用 LLM 摘要（关闭时回退）；`memory.allow_tool_forwarding`（默认 `false`）阻止将私密记忆转发给外部工具，除非显式放行。
- **承诺与沟通偏好提案**：工具新增 `propose_commitment` / `list_commitments` 动作，以及需 owner 审批后才写入 `entries` 的沟通偏好提案（`memory_change_plans` 中的 `preference_add` / `preference_correct`）。
- **备份上传/下载与筛选导出**：新增 `GET /api/memory/backups/{name}/download` 与 `POST /api/memory/backups/upload`，并为 `GET /api/memory/export` 增加 `q`、`realm`、`layer`、`status`、`audience`、`scope` 查询筛选参数。
- **新增 CLI 子命令**：`picoclaw memory backfill-embeddings [--max-batches <n>]` 与 `picoclaw memory search <query> [--limit 20 --domain <id>]`。

## 0.7.25 完整性与恢复修复

- **预算**：boundary 纳入固定块预算；基础内容最多占固定块 70%，第一条核心边界即使超限也保留；`FixedUsage` 的 `BaseTokens/BoundaryTokens/TotalTokens/BoundaryCut/OverflowTokens/CoreOverflow` 均为真实赋值，并有回归测试覆盖。
- **Replay**：`replay-forget` 默认只输出 preview；manifest v2 逐目标记录 domain 与 `expected_revision`，legacy manifest 用 HMAC digest proof；`blocked`、`unsupported`、`unapproved` intent 一律不执行。API 需 `confirm=true`，CLI 需 `--yes`；blocked/failed/cancelled cleanup 通过 `requeue-job` 创建 successor。
- **账本与清理回执**：独立 `forget-ledger.db` 新增 `forget_receipts`（按 backend + locator_key 记录状态）和 `forget_journal.blocked_reason/updated_at`；主库 schema 仍是 v4。回执区分 `removed/verified_absent/unavailable/outcome_unknown`，缺少 locator 回执计为 missing，不能按 done 或 removed=0 判定完成。
- **恢复门禁**：`recovery-status` 与启动预检汇总 pending/blocked intent、pending/running/blocked/cancelled cleanup、缺失域等；任一存在时长期记忆 fail closed（`ErrMemoryNotReady`），普通聊天可以无记忆继续运行。`memory cleanup` 在 backlog、blocked、cancelled 或回执不完整时返回非零。
- **requeue**：`memory requeue-job <job-id> --yes` 只接受 blocked/failed/cancelled cleanup，创建 successor 并把旧行标记 `superseded`，保留原审计行与账本批准不变。
- **来源事件**：入站自动抽取与 `memory` 工具写路径由宿主生成稳定 `origin_event_id`；同一事实来自多条消息时保留多个 `sources`。`POST /api/memory/origins/{id}/unavailable` 使没有其他可用来源的条目变为 `unsupported/stale`，不删除事实。
- **导入**：只允许 `picoclaw memory import --from`；HTTP `POST /api/memory/import` 返回 410。导入内容默认 `private`、`pending`、`legacy_unassigned`。
- **群聊/公开聊天**：只允许 `realm=real`；显式 `fictional/work` 返回 `ErrRealmNotAllowed`，低层 Store 的 SQL 同样强制交集。
- **审计**：owner 的 review/persona/审批写入口统一经 `MemoryService` 与宿主审计上下文；模型仍不能自批或创建执行计划。
- **接口**：CLI 新增 `requeue-job`、`recovery-status`；API 新增 `GET /api/memory/recovery`、`POST /api/memory/origins/{id}/unavailable`、`POST /api/memory/jobs/{id}/requeue`；契约见 `docs/reference/memory-v4.openapi.yaml`。
- **历史说明**：以下 0.7.20 记录按当时发布原文保留。后续复测发现 0.7.20 的 Seahorse race 门禁与 Replay 声明并不成立，0.7.25 修复后重新验证；不回写 0.7.20 为当时已知。

## 0.7.20 安全与清理修复

- 已遗忘正文不能经 `Correct` 或公开 API 内部字段复活；`Update` 不再允许改正文、状态或提升 pinned。
- 模型敏感动作改为 owner-only；owner 计划参数过滤内部字段，批准时校验 payload digest/domain/revision，claim 时即保存批准人，`blocked` 只能经新预览显式重新排队。
- 所有 API 写入使用严格 JSON 解码；记忆条目 DTO 不接受 Force/Bypass/domain/来源根等宿主导出字段。
- Seahorse `grep/expand` 只读取可信 Agent+session 对应的 conversation；模型 `all_conversations` 被拒绝，未知 ChatKind fail-closed。
- egress 覆盖 `/btw`、legacy/Seahorse 摘要和 subagent tool loop；策略拒绝不 retry/fallback。`memory.enabled=false` 不再停止已接受的 forget cleanup。
- 来源证据改为宿主生成、按 `origin_event_id` 隔离的版本化根；JSONL 清理在活跃 store 的单 session 锁内原子改写，覆盖重复消息和工具调用文本；Seahorse 清理同事务删除消息、parts、context items 与依赖摘要。
- 设置更新按字段存在性合并，不再因部分请求清空 recipients 或 V4 开关；`memory:null` 和只有 `db_path` 的部分配置保持安全默认。
- 历史 forget 只读审计；Replay 按 manifest domain 修复。全新库初始化原子化，v4 修复先备份，义务/审计表缺失故障关闭。

## 0.7.10 安全修复

- 群聊/公开会话在提示词、检索块和 `memory` 工具中都不再读取 `audience=private`；关系状态与 persona 同样过滤。
- 模型工具统一经过 `MemoryService`；群聊写入、秘密写入和模型自批永久遗忘都被拒绝。
- 单 Provider 非流式主调用补齐发送点门禁；每次真实 Provider 调用都检查 `allowed_chat_recipients`。
- 账本缺失/损坏不再静默新建；迁移/修复备份同时保存账本，并提供 `ledger-verify`。
- `Correct` 单事务并继承 domain/sensitivity/pinned；摘要发布校验 generation/成员并在写入时失效依赖摘要。
- cleanup 的 partial 任务标记 `blocked`；gateway 启动与每 5 分钟自动消费。
- 数据目录 0700、主库/备份 0600，debug 日志不再输出记忆正文。

## 迁移到 0.7.0

0.3.x → 0.4.x 用一次 `memory import` 把旧 `MEMORY.md` 导入 SQLite。0.4.x → 0.5.x 在首次打开时升级到 schema v3；0.7.0 只做 v3 → v4。v1/v2 数据库必须先经过一次 0.6.x，因为旧迁移链已不再随包发布。

1. 停止 gateway 与 launcher。
2. 备份旧 `workspace/memory`（账本 `forget-ledger.db` 一旦存在也必须一起备份）。
3. 启动 0.7.0，打开 `/memory` → “数据库维护 → 迁移”执行迁移；0.3.x 旧 workspace 先运行一次 `memory import`，v3 之前的库先运行一次 0.6.x。
4. 用 `PRAGMA integrity_check`、`picoclaw memory audit` 和条目数验证；检查公开渠道看不到 `fictional/private` 伴侣人设。

## API

```text
GET    /api/memory/overview
GET    /api/memory/entries
POST   /api/memory/entries
GET    /api/memory/entries/{id}
PUT    /api/memory/entries/{id}
POST   /api/memory/entries/{id}/archive
POST   /api/memory/entries/{id}/restore
GET    /api/memory/review
POST   /api/memory/review/{id}/resolve
GET    /api/memory/relationship
PUT    /api/memory/relationship
GET    /api/memory/persona
PUT    /api/memory/persona
GET    /api/memory/settings
PUT    /api/memory/settings
GET    /api/memory/backups
POST   /api/memory/backups
GET    /api/memory/backups/{name}/download
POST   /api/memory/backups/upload
POST   /api/memory/backups/restore
DELETE /api/memory/backups/restore
POST   /api/memory/compact
POST   /api/memory/repair/preview
POST   /api/memory/repair/apply
GET    /api/memory/upgrade/preview
POST   /api/memory/upgrade/apply
GET    /api/memory/migration/status
POST   /api/memory/migration/apply
GET    /api/memory/ops
GET    /api/memory/capsule/{id}
POST   /api/memory/import          # 410：仅允许 CLI
GET    /api/memory/export
GET    /api/memory/stats
GET    /api/memory/recovery
POST   /api/memory/origins/{id}/unavailable
POST   /api/memory/jobs/{id}/requeue
```

完整的 owner API 契约见 [memory-v4.openapi.yaml](../reference/memory-v4.openapi.yaml)。
