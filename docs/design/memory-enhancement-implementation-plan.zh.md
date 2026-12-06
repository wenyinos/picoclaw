# PicoClaw 记忆系统增强实施方案

> **状态：设计文档，四项方案已于 0.9.15 实施；D 的多 persona 边界见 §5。** 行号引用基线：`main` @ `550adcad`（0.9.6）。
> 需求来源：2026-12-06 用户提出的四项记忆能力缺口（语义检索、主动回忆、多域关系、LLM 抽取）。
> 本文档只描述计划，不代表当前行为；"已有"条目均附源码位置，"待做"条目在实施前不得写进用户文档或宣传为现状。

## 0. 需求与优先级

按对伴侣场景的杀伤力排序（用户原始排序）：

| 编号 | 需求 | 现状结论 | 工程评估 |
|---|---|---|---|
| P0-1 | 语义/向量检索 | 配置项存在但零消费方，检索仅四通道 + 1-Hop | 可补，改动面最大，含 schema 决策 |
| P0-2 | 主动回忆投递 | 候选/承诺表与状态机已建，投递调度未接线 | 可补，骨架最全，性价比最高 |
| P1-3 | 多域关系 | 存储层已支持域隔离，缺请求级路由 | 可补，横跨权限语义，建议单独立项 |
| P1-4 | LLM 抽取替换规则抽取 | 规则抽取 341 行正则，LLM 路径未接 | 可补，改动最小，建议最先做 |

工程执行顺序（已拍板 2026-12-06）：**B1. 静默冒泡（默认关闭）→ A. LLM 抽取 → B2. 主动回忆其余触发器 → C. 语义检索 → D. 多域路由**。

## 1. 现状核查结论（已核实）

### 1.1 代码现状

- `semantic_retrieval_enabled`、`proactive_recall_enabled` 仅在 `pkg/config/config.go:83-84` 定义，全仓库零消费方。
- 检索通道：`pkg/memstore/retrieve.go:56` `retrieveCandidates` 合并 anchor（:128）/ FTS5（:150）/ LIKE（:167）/ 时间重叠（:186）四通道，另有 1-Hop（`relation.go`）。注释自述 "merges the four retrieval channels"。
- 预留占位（零消费方）：job 队列已注册 `embedding` 优先级 9（`pkg/memstore/jobs.go:56`）；processing grant 已定义 `PurposeEmbedding`（`pkg/memstore/domain.go:28`）。
- `pkg/providers/openai_compat` 无任何 embedding 端点。
- 主动回忆骨架：`memory_recalls` 表状态机完整（candidate/prepared/sent/delivery_unknown/failed/cancelled，`pkg/memstore/commitment.go:170-177`），dedup_key 唯一索引防重；`memory_commitments` 表含 due_at/due_timezone；`CreateRecall`/`ListRecalls` 已实现（`commitment.go:196+`）。
- **heartbeat 已是完整的定时投递机制**（`pkg/heartbeat/service.go`）：默认 30 分钟循环、从 `HEARTBEAT.md` 组装 prompt、走完整 agent 回合、投递到最近活跃渠道、`HEARTBEAT_OK` 静默抑制。
- 抽取链：`Finalize`（`pkg/agent/pipeline_finalize.go:105`）→ `extractMemoryAsync`（`pkg/agent/memory_runtime.go:83`）→ durable job 队列 → worker `runExtractionJobs`（`pkg/agent/memory_extraction_worker.go:17`）→ 规则抽取 `ExtractTurnWithSource`（`pkg/memstore/extract.go:88`）。
- 规则抽取为 341 行正则分支（`pkg/memstore/extract.go`）：心情短句 → relationship TTL、角色扮演闸、命令式记住、昵称、偏好、生日、带日期事件。
- 写入治理：`extractTurnWithSource` 内 `add` 闭包（`extract.go:155-180`）统一填充默认值（Audience=private、EvidenceText、Confidence、Realm/Layer、pending 逻辑）后走 `s.Add`。
- 溯源字段现成：`AddInput`（`pkg/memstore/types.go:297`）已含 `ModelID`/`PromptVersion`/`EvidenceText`/`SourceType`/`ForceStatus`；sources 表已有 `extraction_model`、`prompt_version` 列（`pkg/memstore/migrate.go:682`）。
- worker 内已调用 `agentForSession`（`memory_extraction_worker.go:51`，实现 `pkg/agent/steering.go:340`），返回的 `*AgentInstance` 直接持有 `Provider`（`pkg/agent/instance.go:41`）与 `LightProvider`（`instance.go:61`）。
- 轻量模型按名解析的现成模式：`light_model` 引用 `model_list` 的 `model_name`（`pkg/config/config.go:437`），`pkg/agent/instance.go:332-353` 用 `resolveModelCandidates` 解析出独立 provider 实例。
- 多域存储层：`relationship_state` 已有 `domain_id` 列，`GetRelationshipForContext`（`pkg/memstore/relationship.go:33`）按 `(domain_id=? OR domain_id='')` 过滤；persona 已按 chat 绑定（`retrieve.go:394` `GetActivePersonaForChat`）。`pkg/tools/shared` 请求上下文无 domain 字段，运行时全部落 `legacy_unassigned`。

### 1.3 配置与后台现状（2026-12-06 核查）

**Go 侧 `MemoryConfig`（`pkg/config/config.go:60-89`）已预留的开关字段**（注释明确 "all opt-in: a missing field keeps the safe default"）：

| 字段 | 位置 | 对应方案 | 消费方现状 |
|---|---|---|---|
| `llm_extraction_enabled` | config.go:82 | A 的开关 | 零消费方 |
| `extract_model` | config.go:65 | A 的独立轻量模型 | 传递链已到 `memstore.Config.ExtractModel`（`types.go:104`），memstore 内零消费 |
| `proactive_recall_enabled` | config.go:84 | B 的开关 | 零消费方 |
| `proactive_daily_limit` / `proactive_topic_cooldown_days` | config.go:85-86 | B 的限频参数 | 零消费方 |
| `semantic_retrieval_enabled` | config.go:83 | C 的开关 | 零消费方 |

**后台（Dashboard）现状**：
- /memory 页设置区（`web/frontend/src/components/memory/memory-page.tsx:1890-1990`）仅渲染 6 项：enabled、auto_extract、inject_fictional、review_required、budget_tokens、渠道可见性。**上表全部预留开关无 UI 控件**，目前只能手改 `config.json`。
- 设置读写端点 `GET/PUT /api/memory/settings`（`web/backend/api/memory.go:53-54,952,964`）：GET 返回全量 `MemoryConfig` + 计算的 `available_channels`；PUT 做 patch 合并后以 `DisallowUnknownFields` 严格解码——**新增配置字段必须先加进 Go 结构体，前端才能提交**，否则 400。
- 前端 `MemorySettings` 接口（`web/frontend/src/lib/memory-api.ts:324`）已镜像声明全部预留字段，TS 类型无需改动即可承载。
- 密钥脱敏有现成模式：`secret-placeholder.tsx` + voice 页的 `.security.yml` 处理（方案 C 的 api_key UI 参考此模式）。

### 1.2 生产库现状（`/home/zemi/下载/memory`，只读核查）

- v4 schema；135 active + 11 superseded，**全部在 `legacy_unassigned`**；`dom_main` 域已创建但 0 条数据——域机制从未被真正使用。
- `memory_recalls`、`memory_commitments` 均为 0 行（主动回忆从未运行）。
- `relationship_state` 6 行。
- 该目录非标准 workspace 布局（含 364KB `MEMORY.md` 与 Python 维护脚本），WAL 约 4MB 未合并；后续任何测试先 `VACUUM INTO` 快照，不直接在原库操作。

## 2. 方案 A：LLM 抽取（已拍板）

> **实施状态（2026-12-06）：已实施**。复用预留字段（`llm_extraction_enabled`/`extract_model`，零新增配置）；新增 `memstore.ExtractLLMTurnWithSource`（共享治理闭包）、`SourceLLMInferred`、`extract.go` 导出规则闸、agent 抽取 prompt/解析/降级、/memory 后台配置区与五语言文案；单测覆盖治理、降级与白名单。

### 2.1 决策记录

- 抽取使用 LLM 替换/补充规则抽取，**新增独立轻量 provider 配置**（用户 2026-12-06 拍板），不与聊天主模型强绑定。
- 架构红线：**memstore 永远不调 LLM**。LLM 调用只在 agent 侧 worker；LLM 只产出候选事实，写入走 memstore 现有治理。

### 2.2 配置设计（复用现有预留字段，零新增）

Go 侧 `MemoryConfig` 已预留本方案全部字段（§1.3），**不新增任何配置字段**：

| 字段 | 语义 | 默认 |
|---|---|---|
| `llm_extraction_enabled`（已有） | `false` = 现状规则抽取；`true` = LLM 抽取（失败降级规则） | false |
| `extract_model`（已有） | `model_list` 中的 `model_name`，独立轻量抽取模型 | 空 |

短消息阈值不设配置项，常量 20 硬编码在 agent 包（简单优先；用户需要调节时再加字段）。

Provider 解析顺序（worker 每轮从当前 registry 解析，跟随热重载）：

1. `memory.extract_model` 配置了 → `resolveModelCandidates` 按名解析出**独立 provider 实例**（照抄 `instance.go:332-353` 的 light_model 模式）；
2. 未配置 → 回退 `agent.LightProvider`（若配置了 `light_model`）；
3. 都没有 → `agent.Provider`（session 主模型）。

### 2.3 数据流

```
worker 拿到 sourceText（已从 session 重载并校验 keyed digest）
  ├─ 前置规则闸（保留，LLM 不接管）：
  │    moodPattern 命中 → relationship_state 24h TTL，返回，不调 LLM（治理敏感路径）
  │    isRoleplayLike 命中 → 丢弃，返回（0.4.1 剧情污染事故防线，双保险）
  ├─ llm_extraction_enabled=true 且 len([]rune(sourceText)) >= 20：
  │    调独立轻量 provider.Chat(ctx, messages, nil, model, nil)  // 无工具、无流式
  │    ├─ 成功且解析通过 → store.ExtractLLMTurnWithSource(候选)
  │    ├─ 返回空数组 → 合法结果（判定无值得记），job 完成，不降级
  │    └─ 超时(15s 子超时)/解析失败 → 降级规则路径，receipt reason 标 llm_fallback_rules
  └─ llm_extraction_enabled=false（默认）：现状不动
```

实现细节（已按推荐定案）：LLM 候选 `realm` 固定 `real`（入站抽取已限定私聊，`Finalize` 跳过群聊/公开会话）；抽取 provider 每轮从当前 registry 解析（跟随 `ReloadProviderAndConfig` 热重载），不做启动期缓存。

### 2.4 改动清单

| 文件 | 改动 | 约计 |
|---|---|---|
| `pkg/memstore/types.go` | 新增 `SourceLLMInferred = "llm_inferred"` 常量 | 1 行 |
| `pkg/memstore/extract.go` | 新增 `ExtractLLMTurnWithSource`：复用 `RecordOriginEvent`（fail-closed 溯源）+ 把 `add` 闭包提取为共享方法，两条路径字节级同治理 | ~50 行 |
| `pkg/agent/memory_extraction_llm.go`（新） | prompt 构造、Chat 调用、JSON 解析、候选转 AddInput | ~120 行 |
| `pkg/agent/memory_extraction_worker.go` | `llm_extraction_enabled` 分支 + 降级路径 + receipt 标记 | ~30 行 |
| 后台 UI（§9） | /memory 设置区加 `llm_extraction_enabled` 开关 + `extract_model` 模型下拉（数据源 model_list），5 语言文案 | ~60 行 |
| 测试 | memstore 候选写入治理测试；agent fake provider 降级测试 | — |
| 文档 | `docs/guides/memory.md`(+zh)、CHANGELOG | — |

配置字段零新增（复用 §1.3 预留字段），`config.go` 不改动。

### 2.5 Prompt 设计（版本 `extraction_prompt_v1`）

- system：记忆抽取器角色；严格 JSON 数组输出；字段 `{text, subject, predicate, facet, layer, importance, confidence, mood_concern}`；硬规则：只抽用户明确陈述的持久事实；不抽闲聊、剧情、临时情绪；`layer` 白名单 `profile`/`episodic`（不允许模型写 boundary/pinned）；importance/confidence ∈ [0,1]；**每轮最多 5 条**防灌水。`mood_concern` 为方案 B 语气触发器的数据源（none|low|high + 简述，默认 none），随抽取响应一并返回，不单独调用。
- user：sourceText 原文。
- 解析：剥 markdown 代码围栏 → JSON 反序列化 → 字段校验（layer 白名单、条数上限、数值钳制）；失败返回错误触发降级。

### 2.6 治理红线落实

| 红线（AGENTS §4.3） | 落实 |
|---|---|
| LLM 输出是非可信数据 | 全部走 `s.Add` 治理；`ReviewRequired=true` 时照样 pending，不因 LLM 置信度高跳过审批 |
| origin_event_id 由宿主生成 | worker 的 `payload.OriginEventID` 不变，LLM 只是抽取器不是来源 |
| sources 保留证据/模型/prompt 版本 | `EvidenceText`=用户原文、`ModelID`=抽取模型名、`PromptVersion`=`extraction_prompt_v1` |
| 模型不能自批 | 候选仅 `ForceStatus=pending` 一条路，无 force 通道 |

### 2.7 验证

- fake provider 返回固定 JSON → 断言候选进 pending、`source_type=llm_inferred`、sources 落 `extraction_model`/`prompt_version`、origin_event_id 正确。
- fake 返回垃圾 JSON / 超时 → 降级规则路径、job 完成、receipt 标 fallback。
- 剧情文本 → `isRoleplayLike` 闸拦截，LLM 不被调用。
- `mode=rules` 回归 → 与现状行为完全一致。
- 短消息 → 不调 LLM。
- `go test -tags 'stdjson' ./pkg/memstore ./pkg/agent -count=1`。

灰度建议：生产开启 `mode=llm` 后，若 `ReviewRequired=true`，先在 `/memory` 页观察一周 pending 队列的抽取质量，再考虑放宽。

## 3. 方案 B：主动回忆通电

> **实施状态（2026-12-06）：B1 静默冒泡与 B2 其余触发器均已实施**。四类触发器统一由 `ProactiveRecallProvider` 按优先级评估（每轮最多一条），共享每日上限与 topic 冷却；承诺按 ID 去重，语气候选由 LLM 抽取 worker 创建；/memory 后台配置区与五语言文案、单测均已落地。

### 3.1 设计（挂 heartbeat，不新建调度器）

统一管线：触发器 → `CreateRecall`（dedup 防重）→ 注入 heartbeat prompt → 投递 → 状态推进 → 限频。

**触发器（已拍板 2026-12-06：全部做，四类）**：

1. **承诺到期**：heartbeat 每轮查 `memory_commitments`（confirmed 且 `due_at` 到期未 fulfilled）→ `CreateRecall`（dedup_key = commitment ID，唯一索引防重已有）。承诺由 owner 经 Dashboard 创建（`POST /api/memory/commitments` 已存在，`web/backend/api/memory.go:37`），模型侧不提供创建动作（§4.3 模型不自批）。
2. **scheduled_at 到期候选**：捞 `memory_recalls` 中 `scheduled_at` 到期的 candidate（纪念日类候选走此路径）。
3. **静默检测**：复用 `state.Timestamp`——`SetLastChannel`/`SetLastChatID` 在每条真实入站消息时刷新（`state.go:94,111`，上游 `agent.go:554` 跳过内部渠道/CLI），`GetTimestamp()` 已存在，**无需改 state 包**。heartbeat 每轮对比 `now - Timestamp > proactive_silence_hours`（新配置字段，平铺风格，默认 72）→ `CreateRecall`（trigger_kind=silence，dedup_key=渠道+自然日，防同日重复冒泡）。
4. **语气检测**：复用方案 A 抽取 worker——抽取 prompt 增加输出字段 `mood_concern`（none|low|high + 简述），异步判定零主路径延迟；非 none → `CreateRecall`（trigger_kind=mood_check，dedup_key=origin_event_id），下一轮 heartbeat 决定是否主动问候。语气信号是推断（非可信数据），措辞由模型在 heartbeat 回合组织，egress 照常检查。**依赖方案 A 先落地。**

**注入**：到期候选的 `entry_ids` 引用（表设计只存引用不存正文）注入 heartbeat prompt："以下承诺/记忆到期，判断是否值得主动提起，无事则 HEARTBEAT_OK"。

**投递与渠道防护（已拍板 2026-12-06）**：走现有 heartbeat handler 完整回合——模型自己组织措辞；egress 检查照常过 `memory.allowed_chat_recipients`；**投递前检查渠道可见性：最近活跃渠道为群聊/公开会话时跳过本轮候选（silent），不降级为公开内容、不换渠道**；投递后 recall 状态推进 candidate→prepared→sent，超时未确认→`delivery_unknown`（fail-closed，常量已定义，只是无人调用）。

**限频（已拍板 2026-12-06）**：四类触发器共享每日上限 ≤3 条（**本地时区自然日**，meta 表按日 key 计数）+ 同 topic 冷却 3 天（topic = 承诺/候选文本前 32 字符做冷却键）。

**默认关闭不变**：`proactive_recall_enabled` 保持 false（字段已有，§1.3）；开启需 heartbeat enabled + 渠道授权。到期只生成候选，不自动判违约（§4.6）。新增配置字段仅 `proactive_silence_hours`（平铺风格，默认 72）；`proactive_daily_limit`/`proactive_topic_cooldown_days` 复用已有字段（§1.3），B1 阶段 UI 先行可配，消费逻辑 B2 接入（B1 静默触发器天然每渠道每日 ≤1 条，dedup 已足够）。

### 3.2 改动清单与验证

**B1（静默冒泡，最先实施，默认关闭）**，约 4–5 文件：

| 文件 | 改动 |
|---|---|
| `pkg/config/config.go` | `MemoryConfig` 加 `proactive_silence_hours`（平铺，默认 72） |
| `pkg/heartbeat/service.go` | 静默检测（读 `state.GetTimestamp()`）+ prompt 注入 + recall 状态推进（`CreateRecall`/`MarkRecallStatus` 均已存在，`commitment.go:196,268`）；配置每轮从当前 config 读，跟随热重载 |
| `pkg/gateway/gateway.go` | 两处装配点（:433,:694）传入 proactive 配置 |
| 后台 UI（§9） | /memory 设置区加 `proactive_recall_enabled` 开关 + `proactive_silence_hours`/`proactive_daily_limit`/`proactive_topic_cooldown_days` 数字输入，5 语言文案 |
| 测试 + docs | 静默触发/未触发/同日 dedup/禁用路径四类用例 |

**B2（承诺到期 + scheduled_at + 语气检测）**，约 5–6 文件：heartbeat 注入查询、memstore 到期查询、方案 A 抽取 prompt 的 mood_concern 扩展（依赖 A 先落地）、meta 计数（本地时区自然日）、docs。

验证：合成承诺到期 → recall 生成 → prompt 注入 → 投递 → sent 断言；进程重启 dedup 不重复；每日上限截断（本地时区自然日）；群聊渠道跳过投递；静默 72h 触发且同日 dedup；语气信号 → mood_check 候选 → 下一轮 heartbeat 问候；`delivery_unknown` 不被当成功。

## 4. 方案 C：语义检索

> **实施状态（2026-12-06）：已实施**。`entry_embeddings` 可选表（v4 内增量、显式 migrate 建表、删除触发器同事务清理）；openai_compat 新增 `/embeddings` 与 `EmbeddingProvider`；查询向量 LRU 缓存与四通道降级；后台 worker 每 5 分钟批量回填（16/批）；检索第六通道含 SQL 权限过滤与模型隔离；/memory 后台配置区与五语言文案；CLI 无需显式回填命令。配置落为平铺字段 `semantic_retrieval_enabled` + `embedding_model`（沿用 `extract_model` 先例，不新增子结构）。迁移发现性：`MigrationStatus.OptionalMigrations` 列出待创建的可选对象，仪表盘迁移页提示并复用已有迁移按钮；设置页「语义检索」区块缺表时直接显示提示与「执行迁移」按钮；缺表场景不阻塞 Open、不计入 `needs_schema_migration`。

### 4.1 关键约束

1. modernc.org/sqlite 纯 Go 无 CGO，**不能加载 sqlite-vec 扩展**。生产库 135 条 active、个人助手千级规模，Go 内存暴力余弦扫描 <1ms——不需要向量索引。
2. **向量是记忆正文的衍生物，必须与 entry 同生命周期**：Forget 删除 entry 时向量同事务清除，否则违反账本契约（"不能因旧主库查不到条目就宣称所有目标已清除"）。因此向量必须存主库新表，**不上外部向量库**。
3. §4.6 硬约束：embedding 外发需独立用途许可（`PurposeEmbedding` grant 已预留）+ 成本上限 + 故障降级 + 默认关闭。

### 4.2 设计

- **新表 `entry_embeddings`**（`entry_id` PK、`model`、`dim`、`vector BLOB`、`content_hash`、`created_at`）。独立表不动 entries 的 41 列；`model` 必须存——换 embedding 模型时全量重算需识别旧向量。
- **写入链**：entry 写入/激活 → `EnqueueJob(kind="embedding")`（复用 durable 队列，优先级 9 已注册）→ worker 调 OpenAI 兼容 `/v1/embeddings`（`pkg/providers/openai_compat` 新增端点）→ 写向量（输入 = `entry.text` 全文）。**失败降级：无向量 entry 自动退回四通道，检索永不因 embedding 失败而失败。** 换 embedding 模型后旧向量按 `model` 列隔离（检索 SQL 加 `WHERE model=?`），不删除，回填 job 逐批替换。
- **检索链**：`retrieveCandidates` 加 Channel 5：query embedding → `SELECT ... FROM entry_embeddings JOIN entries WHERE <权限过滤>`（权限必须在 SQL 的 LIMIT 之前，§4.5）→ 余弦 top-K 进现有 `dedupeScored` 合并，共享去重集合与层配额（其他 ≤6），不新增预算类别。**query 向量加 LRU 缓存（128 条、TTL 10 分钟，已拍板 2026-12-06）**：同 query 短期复用，未命中才调 API，失败降级四通道——避免每轮主聊天路径多付 100–300ms。
- **配置**（实施落定）：复用 `semantic_retrieval_enabled`（已有开关，默认 false）+ 新增平铺字段 `embedding_model`（`model_list` 中的 OpenAI 兼容模型名，沿用 `extract_model` 先例；模型自带 base_url/api_key，不新增密钥字段、不引入 `.security.yml` 分支）。**已拍板（2026-12-06）：走外部 API，作为可选功能，默认不开启**；失败降级回四通道、后台 worker 批量限速（16/批、5 分钟周期）为硬要求；`PurposeEmbedding` grant 字段保留为未来用途级授权扩展点。后台 UI（§9）：开关 + 模型下拉。
- **Schema 处理已拍板（2026-12-06）：v4 内加表，不升 v5**。旧二进制开新库不报错、新二进制开旧库自动禁用语义通道；经生产库核查，7 张零行表全部有活跃代码消费方（其中 recalls/commitments/processing_grants 正是方案 B/C 的载体），零填充列也均在检索/去重 SQL 中消费——v5 无可精简对象。走显式 `picoclaw memory migrate`（VACUUM INTO 备份 + 单事务 + 幂等 + `schema_version` 最后写），存量 135 条回填走 job 队列限速。

### 4.3 改动清单与验证

约 6–8 文件：memstore（新表+迁移+job worker+检索通道）、`pkg/providers/openai_compat`（embeddings 端点）、config、agent 接线、docs。

验证：合成 fixture 断言"去年聊到凌晨三点你说你怕黑"能被"你怕黑"语义命中；权限过滤在 SQL 层断言；Forget 后向量同事务消失；无向量时降级零报错；第二次迁移零变更（幂等）。

## 5. 方案 D：多域关系路由

> **实施状态（2026-12-06）：已实施（记忆条目 + 关系状态范围）**。`memory.domain_routes` 路由解析（精确 channel+chat_id > 渠道级 > legacy）、`processOptions.DomainID` 贯通自动抽取/`memory` 工具/固定块与检索/关系状态/主动联系；修复抽取闭包未继承来源域；新增 `POST /api/memory/domains` 与 /memory「记忆域」编辑区（五语言）。persona 仍按聊天绑定（`personas` 无域列），完整多 persona 随域切换未实施。

现状修正：**存储层已支持域隔离**（`relationship_state.domain_id` + 域过滤查询 + persona 按 chat 绑定），生产库 `dom_main` 建了没用。真正缺的是**路由层**：请求上下文 → domain_id 的映射。

要补：`pkg/tools/shared` 请求上下文扩展 domain 字段 + "渠道 X 的 chat 属于域 Y"的配置入口（如 `memory.domain_routes`）+ 前端管理页。横跨 shared/tools/memstore/config/前端，涉及请求级权限语义（§4.5：普通域感知查询/写入的无域兼容默认是 `legacy_unassigned`，敏感操作缺可信身份时拒绝），是四项中改动面最大的一项，建议前三项落地后单独立项，实施前先做一次 domain 路由现状专项核对。

## 6. 执行顺序与依赖

```
B1. 静默冒泡（方案 B 第一阶段）     ← 已拍板 2026-12-06 最先实施；默认关闭，无依赖
A.  LLM 抽取（独立轻量 provider）   ← 无依赖
B2. 主动回忆其余触发器              ← 语气触发器依赖 A 的抽取 prompt 扩展（mood_concern），A 落地后接
C.  语义检索                        ← 决策已全部落定（见 §7），可独立开发
D.  多域路由                        ← 依赖专项核对，建议最后/单独立项
```

每项独立提交、独立验证；B1/A/B2 不动 schema，C 动 schema（显式迁移），D 动权限语义。**每项落地必须同步 §9 后台配置矩阵**（新增配置项无后台 UI 不算交付）。

每项独立提交、独立验证；A/B 不动 schema，C 动 schema（显式迁移），D 动权限语义。

## 7. 决策记录（全部已落定，2026-12-06）

| # | 决策 | 结论 |
|---|---|---|
| 1 | C：embedding 来源 | **已拍板（2026-12-06）：走外部 API，作为可选功能，默认不开启**；`PurposeEmbedding` grant + 每日成本上限 + 失败降级回四通道为硬要求 |
| 2 | C：schema 处理 | **已拍板（2026-12-06）：v4 内加表，不升 v5**；生产库核查确认零行表全部有活跃消费方，v5 无可精简对象 |
| 3 | B：每日上限/冷却参数 | **已拍板（2026-12-06）：每日 ≤3 条、同 topic 冷却 3 天**（在建议值基础上适当放宽） |
| 4 | B：群聊渠道投递防护 | **已拍板（2026-12-06）：投递前检查渠道可见性，群聊/公开渠道跳过本轮候选（silent），不降级为公开内容、不换渠道** |
| 5 | B：每日上限计数窗口 | **已拍板（2026-12-06）：本地时区自然日**，meta 表按日 key 计数 |
| 6 | B：第一版触发范围 | **已拍板（2026-12-06）：全部做**——承诺到期、scheduled_at 到期、静默检测（默认 72h，`state.last_seen_at`）、语气检测（复用 A 抽取 worker 的 mood_concern 输出）四类触发器 |
| 7 | C：query embedding 缓存 | **已拍板（2026-12-06）：LRU 128 条、TTL 10 分钟**，未命中才调 API，失败降级四通道 |
| 8 | 实施优先级 | **已拍板（2026-12-06）：静默冒泡（B1）最先实施**，作为可选项默认关闭；复用 `state.Timestamp`，不改 state 包 |
| 9 | 后台配置同步 | **已拍板（2026-12-06）：所有新增/预留配置项必须同步 Dashboard UI**（§9 矩阵），无后台控件不算交付；方案 A/B 复用 §1.3 预留字段，仅新增 `proactive_silence_hours` 与 `memory.embedding.*` |

## 8. 治理红线对照（四方案汇总）

| 红线 | A | B | C | D |
|---|---|---|---|---|
| 模型不能自批/自报 force | 候选仅 pending | 投递由宿主 heartbeat 驱动 | embedding worker 是宿主任务 | 路由由宿主配置 |
| origin_event_id 宿主生成 | 不变 | recall 只存引用 | 向量随 entry 溯源 | — |
| 外发需独立许可 | 抽取模型可独立配置 | egress 照常检查 | `PurposeEmbedding` grant + 默认关闭 | — |
| 遗忘完整性 | — | — | 向量与 entry 同事务删除 | — |
| 权限在 SQL LIMIT 前 | — | — | 语义通道同套过滤 | 路由映射不得扩大可见性 |
| 配置字段只增不删 | 新增子结构 | 消费现有字段 | 新增子结构 | 新增字段 |

## 9. 后台配置同步矩阵（强制）

新增配置项必须在 Dashboard /memory 设置区提供控件，否则用户只能手改 `config.json`——预留开关字段（§1.3）长期无 UI 即为死配置。每个方案落地时按下表同步；控件文案必须完整本地化 5 语言（AGENTS §5.1：en/zh/pt-br/bn-in/cs），提交前 `pnpm run lint` + `pnpm run build` 通过。

| 方案 | 配置项 | Go 字段 | UI 控件 | 备注 |
|---|---|---|---|---|
| A | LLM 抽取开关 | `llm_extraction_enabled`（已有） | checkbox | false=规则（默认） |
| A | 抽取模型 | `extract_model`（已有） | 下拉，数据源 model_list | 空则回退 LightProvider→主模型 |
| B1 | 主动回忆总开关 | `proactive_recall_enabled`（已有） | checkbox | 默认关；开启需 heartbeat enabled |
| B1 | 静默阈值 | `proactive_silence_hours`（**新增**） | 数字输入 | 默认 72 小时 |
| B1 | 每日上限 | `proactive_daily_limit`（已有） | 数字输入 | B1 可配，B2 消费 |
| B1 | 主题冷却 | `proactive_topic_cooldown_days`（已有） | 数字输入 | B1 可配，B2 消费 |
| C | 语义检索开关 | `semantic_retrieval_enabled`（已有） | checkbox | 默认关 |
| C | Embedding 模型 | `embedding_model`（**新增**） | 下拉，数据源 model_list | 空则语义通道不启用；模型 Provider 自带密钥 |

实现约束：

- **字段顺序**：新增字段先进 Go `MemoryConfig` 结构体，再上前端控件——PUT `/api/memory/settings` 走 `DisallowUnknownFields` 严格解码（§1.3），顺序颠倒会 400。
- **热重载**：worker/heartbeat 每轮从当前 config 读（不缓存启动期快照）；若某控件改动需重启 gateway 才生效，控件旁必须标注（参考 0.7.26 settings 事故教训）。
- **TS 类型**：`MemorySettings` 接口（`memory-api.ts:324`）已镜像全部预留字段，仅需为新增字段（`proactive_silence_hours`、`memory.embedding.*`）补声明。
- **回归**：每次配置字段变更补一条"上一版本写入的 config.json 仍可加载"测试（AGENTS §3 配置兼容硬约束）。

## 10. 验证矩阵

| 方案 | 最低验证路径 |
|---|---|
| B1 | `go test -tags 'stdjson' ./pkg/heartbeat ./pkg/config -count=1`；静默触发/未触发/同日 dedup/禁用路径/群聊跳过五类用例；后台 UI 控件 + 5 语言键 |
| A | `go test -tags 'stdjson' ./pkg/memstore ./pkg/agent -count=1`；fake provider 正常/降级/闸拦截/回归四类用例；后台 UI 控件 + 5 语言键 |
| B2 | memstore + agent 带标签测试；到期→生成→投递→状态断言；重启 dedup；限频截断（本地时区自然日）；语气候选链路 |
| C | memstore 迁移幂等/权限 SQL/Forget 同事务/降级；openai_compat 契约测试；语义命中 fixture；后台 UI 含密钥脱敏 |
| D | shared/tools/memstore/identity/session 联动带标签测试；空上下文不等于管理员 |
| 全部 | 前端改动 `pnpm run lint` + `pnpm run build`；配置字段变更补旧 config.json 加载回归（§9）；5 locale 键完整性人工核对 |

发布相关变更（任一方案落地）另需同步：`docs/guides/memory.md`(+zh)、`docs/reference/memory-schema-v4.md`(+zh)（仅 C）、`CHANGELOG.md`、`docs/releases/<tag>.md`、`site/` 镜像页（§6.1）。
