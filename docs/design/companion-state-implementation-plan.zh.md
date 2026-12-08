# PicoClaw 伴侣状态与关系阶段实施计划

> **状态：已于 2026-12-08 本地实施并分批提交（未推送、未发布）。** 基线：`main` @ `f955ab76`（0.9.21）。本文不授权改版本号、迁移、推送或发布。
> 范围：助手情绪状态机、关系阶段与门控、关系里程碑；全部默认关闭，主库 Schema 仍为 v4，不新增表。
> 前置结论：`mood_concern` 已接主动联系（非“仅调试日志”）；`relationship_state` 在 v4 下只能单域；关系阶段不能自动推断升级。
> 实施验证：`go build ./...`、`go test ./pkg/memstore ./pkg/agent ./pkg/config ./web/backend/api ./pkg/tools`、前端 `pnpm run lint` + `pnpm run build` 均通过（详见 §16）。

## 0. 已定决策

| # | 决策 | 落地方式 |
|---|---|---|
| 1 | 默认未启用多域 | 不新增多域开关；domain 参数保持贯通，存储层受 v4 主键限制，默认单 `legacy_unassigned` |
| 2 | 阶段推进 owner 确认 | 系统只写 `candidate`，owner 在 `/memory` 关系页确认后才写 `stage` |
| 3 | 依赖预警做第四阶段 | 阶段枚举 `dependent_risk`，定义为**保护态**，门控只收紧，不做正向奖励 |
| 4 | 语音只影响已请求语音的 style | 情绪不触发 `send_tts`；只在用户明确要求语音时影响 `style`/`voice_request` 描述 |
| 5 | 阶段阈值初始值 | `3/7/21` 活跃日、`30/60/200` 消息、里程碑 `1/3`，灰度期校准 |
| 6 | 里程碑第一批类型 | `first_deep_talk`、`first_help`、`first_meet`、`anniversary`；冲突修复只允许 owner 手动记录 |

## 1. 目标与非目标

### 1.1 目标

1. 助手拥有可持久化、事件驱动、带衰减的自身情绪状态，真实影响回复温度、长度与主动联系语气。
2. 关系阶段显式建模，用双向证据计算候选，由 owner 确认后门控称呼、玩笑尺度、话题范围与主动联系频率。
3. 第四阶段只作为依赖保护态：降低打扰、减少独占措辞、提示现实支持。
4. 关系里程碑以“共同经历”形式进入固定块，而不是只存事实型记忆。
5. 所有能力默认关闭；关闭时行为与 0.9.21 完全一致。

### 1.2 非目标

- 不自动触发语音；不新增 TTS 语速/rate 参数；不动态修改全局温度。
- 不由模型或系统自动认定关系阶段升级。
- 不自动检测“第一次争吵后和好”等高误判事件。
- 不实现完整叙事线（`memory_clusters` 摘要），该部分仍属既有 P2 的后续独立项。
- 不实现危机干预；自伤/危机表达不进入关系状态机，交由后续独立安全立项。
- 不实现真正的多域关系状态（需要 Schema 变更，见 §9）。

## 2. 现状核实（代码证据）

### 2.1 已存在能力

| 能力 | 现状 | 证据 |
|---|---|---|
| `mood_concern` | LLM 抽取返回 none/low/high；非 none 且主动联系开启时创建 `mood_check` recall | `pkg/agent/memory_extraction_llm.go:120,175-183`；`pkg/agent/memory_extraction_worker.go:100-114` |
| 语气问候 | `moodProactive` 对所有 `mood_check` 注入同一段 gentle check-in | `pkg/agent/proactive_recall.go:171-201` |
| 用户情绪 | 规则路径把纯情绪短句写入 `current_mood`（24h TTL）；LLM 路径不写 | `pkg/memstore/extract.go:339-343` |
| 关系状态 | `relationship_state` 保存 `user_name`/`ai_name`/`birthday`/`anniversary`/`current_mood` | `pkg/memstore/extract.go:342-408` |
| owner 关系 API | `GET/PUT /api/memory/relationship`，dashboard 上下文固定 legacy | `web/backend/api/memory.go:51,867-899,218-224` |
| 主动联系反馈 | 表和写入方法存在，但无调用者 | `pkg/memstore/migrate.go:953-958`；`pkg/memstore/commitment.go:295-304` |
| 固定块 | persona → relationship → profile → boundary；固定预算 600 tokens，基础内容 420 | `pkg/memstore/retrieve.go:429-499`；`pkg/agent/context.go:1015-1023` |
| 条目 attributes | Add 构造并持久化 `Attributes` | `pkg/memstore/store.go:866,890-904` |
| 里程碑过滤 | `List` 支持 Layer/Facet/Status/DomainID/audience，返回 attributes | `pkg/memstore/store.go:1090-1171`；`types.go:366-403` |
| 预算裁剪 | 按 parts 顺序累计，第一个超大块截断，分隔符计入预算 | `pkg/memstore/retrieve.go:703-727` |

### 2.2 缺口

| 缺口 | 影响 |
|---|---|
| 无助手侧情绪状态、无衰减、无正负向信号 | 只能表达“检测到用户情绪”，不能形成稳定、克制的关系反应 |
| `mood_concern` 不分 low/high，没有正向值 | 好消息与低落共用同一 check-in，容易答错氛围 |
| 无 `relationship_stage`、无门控 | 聊三天就可能用老友语气，或者始终客套 |
| 无里程碑结构 | “共同经历”只能散落在 episodic，固定块不注入 |
| `memory_recall_feedback` 未接线 | 主动联系是否被回应无法参与关系判断 |
| 无删除单个关系键的公开方法 | 派生状态缺少可回滚入口 |
| 无阶段确认原子事务 | 两次 `SetRelationshipFull` 会在并发下产生候选/阶段不一致 |

### 2.3 本轮审查修正（相对上一版方案）

1. **多域不能靠开关实现。** `relationship_state` 主键是全局 `key`（`store.go:163-175`），历史表主键 `(key,valid_from)`（`store.go:176-188`）。同一 key 无法按域共存。取消 `multi_domain_relationship_enabled` 配置；只保留 domain 参数与文档限制。真正多域需重建主键，单独立项并显式授权。
2. **配置构造点有 7 处。** 新增字段必须同步：`pkg/agent/memory_runtime.go:14`、`pkg/agent/instance.go:200`、`web/backend/api/memory.go:75`、同文件 `:796`、`cmd/picoclaw/internal/memory/command.go:313`、`pkg/tools/memory.go:158`、同文件 `:178`。漏一处，能力在对应入口静默失效。
3. **LLM 新字段需要容错解析。** 现有 `json.Unmarshal` 直接解析 `float64`（`memory_extraction_llm.go:149`）；模型返回字符串会让整包失败并降级规则路径。新增数值字段必须使用容错类型，单字段解析失败归零，不影响候选。
4. **固定块预留需要改预算分配。** `trimToBudget` 顺序截断（`retrieve.go:703-727`）；里程碑不能简单追加。先按 `baseBudget - milestoneReserve` 裁剪关系状态与画像，再追加里程碑。
5. **`FixedUsage` 账单不能新增独立分量。** 现有断言要求 `TotalTokens=BaseTokens+BoundaryTokens`（`retrieve_v3_test.go:77`）。`MilestoneTokens` 只作为 `BaseTokens` 的分解值，`MilestoneCut` 为计数。
6. **情绪/证据写入必须原子。** agent 侧“读-改-写”会与 heartbeat、抽取 worker 并发丢更新；统一改为 Store 事务方法。
7. **入站间隔要在更新时间戳前读取。** `ProcessMessage` 先记录 last channel 并刷新 `state.Timestamp`（`pkg/agent/agent.go:554-578`；`pkg/state/state.go:110-140`）。失联判断必须在此之前保存 `previousSeen`，否则永远读到“刚刚”。
8. **`mood_check` 未保存等级。** recall 表没有 level 列；用 topic 后缀编码（`mood_check:low` / `mood_check:high`），兼容旧 `mood_check` 按 low 处理。
9. **模型写边界要精确。** 模型不能写 `relationship_state`（无工具动作，`update_state` 直接拒绝，`pkg/tools/memory.go:411-412`）；但 `memory add` 仍可写任意 `layer`（含 relationship）的普通条目，这是既有行为，本方案不扩大、也不宣称已阻止。
10. **后台接口补全。** 上一版只写了关系页与阶段端点，遗漏了：设置页 4 个开关（后端 `GET/PUT /api/memory/settings` 用整份 `MemoryConfig` 严格解码，字段加进 struct 即自动支持，但前端 TS 类型与表单必须同步）、里程碑 owner 手动入口（复用 `POST /api/memory/entries`，其请求已支持 `layer/facet/attributes`，`web/backend/api/memory.go:175-199`）、保护态退出与立即重评动作。均补入 §10。

## 3. 总体设计

### 3.1 状态分层

| 层 | 存储 | 写入者 | 是否进固定块 |
|---|---|---|---|
| 原始记忆 | `entries`（profile/episodic/boundary） | 抽取、工具、owner | profile/boundary 进；episodic 走检索 |
| 用户当前情绪 | `relationship_state.current_mood` | 规则抽取 | 进关系状态块（既有） |
| 助手情绪 | `relationship_state.ai_mood`（JSON） | 宿主事件 | 进关系状态块 |
| 关系证据 | `relationship_state.relationship_evidence`（JSON） | 宿主，节流 | 不进；仅供阶段评估 |
| 关系阶段 | `relationship_state.relationship_stage`（JSON） | owner 确认 | 进关系状态块 + 门控 |
| 阶段候选 | `relationship_state.relationship_stage_candidate`（JSON） | 系统评估 | 不进；仅 API/UI |
| 关系里程碑 | `entries`（episodic + facet） | 抽取候选 + owner 确认 | 进“共同经历”块 |

### 3.2 写入边界

- 新增 `MemoryService` 方法仅供宿主调用，不注册到 `memory` 工具动作：
  - `RecordCompanionMood(ctx, mc, event)`：`authorizeWrite` + `WithAudit`，不调用 `requireOwner`。
  - `BumpRelationshipEvidence(ctx, mc, delta)`：同上。
  - `ConfirmRelationshipStage(ctx, mc, expectedAt, action, targetStage)`：owner-only，`ChatKindAdmin`，action 为 `confirm|reject|exit_guard`。
  - `EvaluateRelationshipStage(ctx, mc)`：owner-only；立即重算候选并返回，不写 stage。
  - `RemoveRelationshipKey(ctx, mc, key)`：owner-only，只接受派生键白名单。
- 模型仍可读写普通记忆条目；不得把“模型不能写 stage/mood”表述为“模型不能写任何关系内容”。
- 群聊/公开聊天：不做关系证据计数、不写情绪、不注入关系状态与里程碑。

## 4. 助手情绪状态机

### 4.1 数据模型

`relationship_state` 新增键 `ai_mood`，值为 JSON：

```json
{"valence":0.4,"energy":0.6,"reason":"user_good_news","base_at":1765000000000,
 "last_event_day":"2026-12-08","last_silence_day":"2026-12-07"}
```

- `valence`：`[-1,1]`；`energy`：`[0,1]`。
- `reason`：枚举码，不存用户原文。
- `base_at`：基线时间（毫秒）。
- `last_event_day`/`last_silence_day`：本地自然日节流键。
- 写入统一 `Realm=real`、`Audience=private`、`SourceEventID=""`。
- 不使用 `expires_at`：衰减在读取时计算，避免 TTL 删除导致状态突然消失。

### 4.2 事件

| 事件 | 触发点 | 条件 | 变化 | 节流 |
|---|---|---|---|---|
| `user_good_news` | 入站 + 抽取结果 | `user_valence > 0.3` | valence +0.3~0.6，energy +0.1 | 每轮最多一次 |
| `user_cold` | 入站 + 抽取结果 | `user_valence < -0.3`，或 `mood_concern=low` 且消息短 | valence −0.3，energy −0.1 | 每 6 小时一次 |
| `user_absent` | heartbeat / 入站补记 | 距上次入站超过静默阈值 | valence −0.3（累计封顶 −0.5），energy −0.2 | 每自然日一次 |
| `user_thanks` | 入站规则词表 | 感谢、关心、昵称变化 | valence +0.2，energy +0.1 | 每 6 小时一次 |
| `recall_answered` | 下一条入站消息 | 48h 内 sent recall 无反馈 | valence +0.1 | 每次 recall 一次 |
| `recall_ignored` | 下一条入站消息 / heartbeat | sent 超过 48h 无反馈 | valence −0.1 | 每次 recall 一次 |
| `stage_confirmed` | 阶段确认成功 | owner 确认 | valence +0.2 | 每次确认一次 |

实现位置：

- 入站：`ProcessMessage` 在记录 last channel **之前**保存 `previousSeen := al.LastSeenAt()`；随后同步调用 `RecordCompanionMood`（200ms 超时），失败只记 debug 日志，不阻塞回复。
- 抽取 worker：在 LLM/规则抽取完成后，按结果异步写情绪事件。
- heartbeat：`ProactiveRecallProvider` 内，主动联系开启时按日写 `user_absent`；主动联系关闭时该事件不生效（文档写明）。
- 入站补记失联：若 `previousSeen` 非零且间隔超过阈值，且当日未记过 `user_absent`，写一次；这样主动联系关闭时也能在“久别重逢”体现。
- recall 反馈：新增 `ListSentRecallsWithoutFeedback(ctx, domainID, since, limit)`，在入站时检查最近 5 条。

### 4.3 衰减

```text
factor    = 0.5 ^ (elapsedHours / halfLifeHours)
valence'  = clamp(valence * factor, -1, 1)
energy'   = clamp(0.5 + (energy-0.5)*factor, 0, 1)
强度       = max(|valence'|, |energy'-0.5|*2)
强度 < 0.1 → neutral
```

- 半衰期默认 12h，范围 1–72，非法值回退 12。
- 读取只计算，不写回。
- 写入时先在事务内对旧值做衰减，再叠加事件，最后写 `base_at=now`；避免连续事件忽略衰减。

### 4.4 LLM 字段与容错

抽取响应新增：

```json
{"candidates":[...],"mood_concern":"low","user_valence":0.6,"user_arousal":0.7}
```

- `user_valence` `[-1,1]`，`user_arousal` `[0,1]`；缺失为 0，越界裁剪。
- `mood_concern` 保留“负面关切”语义（none/low/high），不改成正负值；正向信号只来自 `user_valence`。
- 新增 `flexFloat`/`flexInt` 解析类型：接受 JSON number 与数字字符串，单字段失败归零，不让整包失败。
- prompt 明确：只描述用户当前表达的情绪，不评价人格；不确定给 0；不输出解释。
- 规则闸不变：纯情绪短句不调模型；疑似台词/设定稿不调模型。

### 4.5 注入与风格影响

关系状态块内新增一行，约 20–40 tokens：

```text
- 助手状态：安静、低落。回复更短更轻，不追问；不要提及此状态，也不要因此索取回应。
```

- 状态文本按 §4.6 映射；内部键不直接渲染为裸 JSON。
- **原因码不进入提示词**：`user_absent`/`user_cold` 等只用于调试与后台展示，避免模型把“用户没回”转成催回或愧疚话术。
- 群聊/公开永不注入（复用 `includeRelationship` 门禁，`retrieve.go:433-449`）。
- 句子长度：energy 低时提示“更短、少感叹号、不追问”。
- 主动联系：`low` → 温和关心；`high` → 给空间，甚至放弃本轮；`user_absent` 只降低打扰，不催回。
- 语音：不做自动触发；用户明确要求语音时，允许在 `style`/`voice_request` 描述当前语气。provider 自定义预设会忽略该描述（`tts_send.go:37-38`；`mimo_tts.go:201-203`），因此这是提示词级尽力而为，不保证生效。
- 温度：不改 `agents.defaults.temperature`。

### 4.6 情绪文本映射

| 条件 | 文本 |
|---|---|
| valence ≥ 0.3 且 energy ≥ 0.6 | 轻快 |
| valence ≥ 0.2 且 energy < 0.6 | 温和 |
| \|valence\| ≤ 0.2 | 平静 |
| valence ≤ −0.2 且 energy < 0.4 | 安静、低落 |
| valence ≤ −0.3 且 energy ≥ 0.6 | 有点在意、不安 |

## 5. 关系阶段

### 5.1 阶段与保护态

| 值 | 含义 | 基调 |
|---|---|---|
| `acquaintance` | 初识 | 客套、低侵入、不调侃 |
| `familiar` | 熟悉 | 轻松、可提共同经历 |
| `close` | 亲密 | 更私密话题、自然关心 |
| `dependent_risk` | 保护态 | 不推进亲密、降频、减少独占措辞、提示现实支持 |

`dependent_risk` 不是“最高亲密度”。所有文案和提示词不得出现“我们更亲密了”之类正向暗示。

### 5.2 数据模型

`relationship_stage`：

```json
{"stage":"familiar","since":1765000000000,"confidence":62,"confirmed_by":"owner"}
```

`relationship_stage_candidate`：

```json
{"stage":"close","score":74,"reasons":["active_days","message_count","milestones"],
 "evaluated_at":1765000000000}
```

拒绝候选后写：

```json
{"rejected_at":1765000000000}
```

读取：

- `GetRelationshipStage` 解析失败或缺失 → `acquaintance`（fail-closed，最保守）。
- 不自动降级；owner 可手动改回。

### 5.3 证据

`relationship_evidence`：

```json
{"active_days":12,"message_count":143,"night_messages":37,"thanks":5,
 "ai_mentions":3,"last_day":"2026-12-08","last_eval_day":"2026-12-08"}
```

计数规则：

- 只统计私聊入站；群聊/公开不计。
- `active_days`：按本地自然日去重。
- `message_count`：私聊入站每轮异步写一次（本地单用户量级），不做批量丢计数；阶段评估每日最多一次。
- `night_messages`：本地时间 00:00–05:00。
- `thanks`/`ai_mentions`：规则词表命中；只计数，不存原文。
- 评估用共享深度：`entries` 中 `status=active`、`realm=real`、`audience IN ('private','')`、`layer IN ('profile','episodic')` 的条数与 importance 总和。排除 fictional，避免角色扮演推进真实阶段。

评分（初始值，灰度校准）：

```text
score = 30 * min(active_days/21, 1)
      + 25 * min(message_count/200, 1)
      + 20 * depth_norm
      + 15 * min(milestones/3, 1)
      + 10 * min((thanks + ai_mentions)/10, 1)
```

阶段条件：

| 阶段 | 条件 |
|---|---|
| `acquaintance` | 默认 |
| `familiar` | active_days ≥ 7、message_count ≥ 60、milestones ≥ 1、score ≥ 35 |
| `close` | active_days ≥ 21、message_count ≥ 200、milestones ≥ 3、score ≥ 70 |
| `dependent_risk` 候选 | 见 §5.5 |

### 5.4 评估与 owner 确认

1. 每日首次私聊入站，或 owner 打开关系页时触发一次评估；后台 goroutine，5s 超时，不阻塞聊天。
2. 只写 candidate，不写 stage。
3. 距上次 stage 变更不足 7 天不产生候选；拒绝后 7 天内不重复提示。
4. `POST /api/memory/relationship/stage`：
   - `action=confirm|reject|exit_guard|evaluate`
   - confirm/reject 的 `expected_evaluated_at` 必须与当前候选一致，否则 409。
   - confirm：新增 Store 方法在**同一事务**内归档旧 stage、写新 stage、清 candidate、`logOperation`、`bumpRevision`。
   - reject：写 `{"rejected_at":...}`，清候选。
   - exit_guard：仅在当前 `stage=dependent_risk` 时允许，必须带 `target_stage`（`acquaintance|familiar|close`），同一事务写 stage 并留历史。
   - evaluate：立即重算候选并返回；只写 candidate，不写 stage，供 owner 打开页面或点击“重新评估”使用。
5. 模型只能读阶段；`memory` 工具不暴露确认动作。

### 5.5 第四阶段（依赖保护态）

候选条件（任一）：

- 连续 14 天每日消息数 > 60，且夜间消息占比 > 50%；
- 独占措辞 ≥ 3 次：`只有你懂我`、`离不开你`、`不想跟别人说`、`你别去陪别人`、`你是我唯一`、`别离开我`。

约束：

- 只在私聊统计；只存计数与枚举 reason，不存原文。
- 进入必须 owner 确认，不能自动。
- 退出只由 owner 手动确认；不自动退出，避免反复进出。
- 自伤/危机表达（自杀、自残、不想活、结束生命等）**不进入**本状态机。现有 `SensitivityForText` 仍会提高保护级别（`pkg/memstore/domain.go:138`）；危机干预属于独立安全立项，本方案不实现、不宣称已覆盖。

### 5.6 门控矩阵

| 门控 | acquaintance | familiar | close | dependent_risk |
|---|---|---|---|---|
| 称呼 | 仅 `user_name`/AI 名 | 允许昵称 | 允许更亲昵称呼（仍需 owner 在 persona 配置） | 不新增亲昵称呼 |
| 玩笑/调侃 | 禁止 | 允许轻度 | 允许自然调侃 | 禁止暧昧/占有欲玩笑 |
| 私密话题 | 禁止 | 谨慎、不主动 | 可主动，boundary 优先 | 不主动 |
| 主动联系每日上限 | `min(cfg,1)` | `min(cfg,2)` | `min(cfg,3)` | `min(cfg,1)` |
| 静默阈值 | `max(cfg,168h)` | `max(cfg,72h)` | `max(cfg,24h)` | `max(cfg,168h)` |
| topic 冷却 | `max(cfg,7d)` | `max(cfg,3d)` | `max(cfg,1d)` | `max(cfg,7d)` |
| 可提记忆范围 | 当前话题/公共兴趣 | + 共同经历 | + 关系里程碑 | 仅轻量内容，禁止情绪勒索 |

原则：阶段只能收紧，不能突破 owner 配置。默认 `proactive_daily_limit=1`，所以即使到 close 也不会自动变成每天 3 条（`pkg/config/defaults.go:548-549`）。

实现位置：`proactive_recall.go` 读取 stage 后计算上限/阈值；固定块渲染阶段提示行。`stage` 解析失败按 `acquaintance` 处理。

## 6. 关系里程碑

### 6.1 存储

复用 `entries`：

- `layer=episodic`
- `facet=关系里程碑`
- `predicate=事件·第一次`（白名单已有，`pkg/memstore/predicate.go:21`）
- `attributes={"milestone_kind":"first_deep_talk","milestone_at":...}`
- `importance=0.9`、`audience=private`、`realm=real`
- 受控枚举：`first_meet`、`first_deep_talk`、`first_help`、`first_conflict_repair`、`anniversary`、`manual`

### 6.2 生成

- LLM 抽取新增 `milestone_kind`（枚举）与 `milestone_at`（可选毫秒）；非法值丢弃。
- 所有里程碑候选强制 `ForceStatus=StatusPending`，无论 `review_required` 是否开启；owner 在 review 流程确认后才 active。
- 规则路径只匹配明确“第一次 + 事件词”，且仅在 `narrative_enabled` 时生成 pending 候选。
- `first_conflict_repair` 第一版只允许 owner 手动记录，不做自动检测。
- owner 手动入口复用 `POST /api/memory/entries`（`memoryEntryRequest` 已支持 `layer/facet/attributes`，`web/backend/api/memory.go:175-199`）：提交 `layer=episodic`、`facet=关系里程碑`、`attributes.milestone_kind=manual`。dashboard 写入口在 `milestone_kind` 缺失时自动补 `manual`，避免固定块渲染未知类型。手动添加默认 active，不经过 review；LLM/规则候选仍强制 pending。

### 6.3 注入

固定块新增：

```text
## 共同经历
- 2026-11-20 第一次深夜长谈：...
- 2026-12-01 第一次求助：...
```

- 只读 `status=active`，`Realm=real`，按 importance/updated_at 排序，最多 3 条。
- 日期优先 `event_at`，缺失用 `created_at`。
- 只在私聊注入；群聊/公开整体跳过。
- 遗忘条目后自然消失，不需要额外引用清理。

## 7. 固定块与预算

顺序：

```text
角色设定 → 关系状态（含阶段/情绪） → 用户画像 → 共同经历 → 边界
```

预算实现：

- `fixedBudget = budget_tokens * 50%`（默认 600）。
- `baseBudget = fixedBudget * 70%`（默认 420）。
- 先构建关系状态与画像，按 `baseBudget - milestoneReserve` 裁剪；`milestoneReserve = min(60, baseBudget/6)`。
- 再追加最多 3 条里程碑，实际成本不超过 reserve。
- 最后按剩余预算渲染 boundary；boundary 仍优先保留第一条核心规则。
- `FixedUsage` 新增 `MilestoneTokens`、`MilestoneCut`（`omitempty`）；`MilestoneTokens` 计入 `BaseTokens`，保持 `TotalTokens=BaseTokens+BoundaryTokens`。
- 所有能力关闭时，固定块内容与 0.9.21 完全一致。

## 8. 配置与兼容

`MemoryConfig` 新增 4 个字段，全部 `omitempty`，默认值在 `pkg/config/defaults.go`：

| 字段 | 默认 | 说明 |
|---|---|---|
| `companion_mood_enabled` | `false` | 助手情绪状态机 |
| `companion_mood_half_life_hours` | `12` | 衰减半衰期，1–72 |
| `relationship_stage_enabled` | `false` | 关系阶段 + 门控 + 依赖保护态 |
| `narrative_enabled` | `false` | 关系里程碑 |

同步 7 处 `memstore.Config` 构造点（§2.3），漏一处即入口失效。

兼容要求：

- 不删除、不改名任何已发布字段。
- 旧 `config.json` 不含新字段必须能加载；补 `TestLoadConfig_LegacyWithoutCompanionFields`。
- 能力关闭时：不产生额外 SQL、不写 `relationship_state`、不注入新提示词、不改变主动联系频率。

## 9. 多域限制与预留

- v4 的 `relationship_state` 主键为全局 `key`，历史表为 `(key,valid_from)`；同一 key 无法按域共存。
- 本方案默认且唯一支持模式是单 `legacy_unassigned` 域；`MemoryContext.DomainID` 与 `RelationshipUpdate.DomainID` 已贯通，未来可复用。
- 启用 `memory.domain_routes` 的用户，关系状态/情绪/阶段仍只写 legacy；非 legacy 域读取不回退（现状 `domain_id=? OR domain_id=''`，`relationship.go:36-41`），因此在这些域不可见。文档必须写明，不能宣称已按域隔离。
- 真正多域支持需要重建两张表的主键为 `(domain_id,key)` / `(domain_id,key,valid_from)`，属于 Schema 变更，须单独立项、显式迁移、备份与恢复演练。本文不包含该迁移，也不新增“开了就能用”的开关。

## 10. API / 前端 / 本地化

### 10.1 API

| 接口 | 改动 |
|---|---|
| `GET /api/memory/settings` | 复用；`MemoryConfig` 新增 4 字段后自动返回。前端 `MemorySettings` TS 类型与设置表单必须同步 |
| `PUT /api/memory/settings` | 复用；严格解码整份 `MemoryConfig`。后端字段必须先落地，否则前端提交新字段会 400 |
| `GET /api/memory/review` / `POST /api/memory/review/{id}/resolve` | 复用；里程碑 pending 走现有确认流程。review 卡片需展示 `facet` 与 `milestone_kind` |
| `POST /api/memory/entries` / `PUT /api/memory/entries/{id}` | 复用；owner 手动里程碑（`layer=episodic`、`facet=关系里程碑`）。dashboard 写入口缺失 `milestone_kind` 时补 `manual` |
| `GET /api/memory/relationship` | 继续返回全部键；内部键原样返回，由前端过滤/专门解析 |
| `PUT /api/memory/relationship` | 保留 owner 逃生口。直接改 `relationship_stage` 视为 owner 覆盖，服务端同时清 candidate |
| `POST /api/memory/relationship/stage` | 新增：`confirm`/`reject`/`exit_guard`/`evaluate`。confirm/reject 校验 `expected_evaluated_at`，冲突 409；exit_guard 需 `target_stage`（仅 `acquaintance|familiar|close`）；evaluate 立即重算候选 |
| `DELETE /api/memory/relationship` | 新增：body `{key}`，仅允许派生键白名单（`ai_mood`/`relationship_evidence`/`relationship_stage`/`relationship_stage_candidate`），不允许删 `user_name`/`ai_name`/`birthday`/`anniversary` 等用户事实 |

写入口统一经 `MemoryService`，带 owner actor 与 reason code；模型工具不可调用。设置页开关与关系页动作都只影响宿主观测/治理，不进入模型工具链。

### 10.2 前端

- 设置页（`SettingsTab`）：新增 3 个开关（助手情绪、关系阶段、关系里程碑）与 1 个数字输入（情绪半衰期），调用现有 `PUT /api/memory/settings`；关闭时其余伴侣控件置灰。
- 关系页（`RelationshipTab`）：新增“关系阶段”卡片，展示当前阶段、候选阶段、证据摘要，提供确认/拒绝/退出保护态/立即重新评估四个动作；“助手状态”卡片展示衰减后的状态、原因码、强度，并提供清除按钮（走 `DELETE`）。
- 关系状态列表：过滤 `ai_mood`/`relationship_evidence`/`relationship_stage`/`relationship_stage_candidate` 的原始 JSON，只保留用户可读事实键（`user_name`/`ai_name`/`birthday`/`anniversary`/`current_mood`）。
- review 页：pending 条目展示 `facet` 与 `milestone_kind`，让 owner 能区分普通待审记忆与关系里程碑。
- entries 页：现有 `facet` 字段可直接用于手动里程碑；`milestone_kind` 由 dashboard 后端补 `manual`，前端不新增必填项。
- 类型：`MemorySettings` 增加 4 字段；新增 `RelationshipStageValue`、`CompanionMoodState`、`RelationshipEvidence` 类型；`memoryApi` 增加 `confirmStage`/`rejectStage`/`exitGuard`/`evaluateStage`/`deleteRelationshipKey`。
- 新增文案同步 5 个 locale：`en.json`、`zh.json`、`pt-br.json`、`bn-in.json`、`cs.json`，占位符一致。
- 文案不得把 `dependent_risk` 描述为“更深的关系”；应描述为“保护模式”。

## 11. 实施拆分

| # | 提交 | 主要文件 | 验证 |
|---|---|---|---|
| 1 | 配置字段 + 构造点同步 | `pkg/config/config.go`、`defaults.go`、7 处构造点 | 旧配置加载；关闭时行为不变 |
| 2 | Store 状态方法 | `pkg/memstore/relationship.go`、`service.go`、`store.go` | 原子叠加、衰减、节流、删除键 |
| 3 | 固定块渲染与预算 | `pkg/memstore/retrieve.go`、`types.go`、预算测试 | 内部键过滤、里程碑预留、账单一致 |
| 4 | 入站事件 + 反馈接线 | `pkg/agent/agent.go`、`memory_runtime.go`、`memory_extraction_worker.go` | previousSeen、事件写入、recall feedback |
| 5 | 主动联系门控 | `pkg/agent/proactive_recall.go` | low/high 分流、阶段阈值只收紧、失联节流 |
| 6 | 阶段评估 + owner API | `pkg/memstore/relationship.go`、`web/backend/api/memory.go` | candidate 不自动生效、confirm/reject/exit_guard/evaluate、409、DELETE 白名单 |
| 7 | 里程碑 | `pkg/memstore/extract.go`、`pkg/agent/memory_extraction_llm.go`、`retrieve.go`、`web/backend/api/memory.go` | pending 强制、手动入口补 manual、review 展示、固定块 3 条、遗忘消失 |
| 8 | 前端 + 五语言 + 文档/站点 | `web/frontend/*`、`docs/*`、`site/*` | 设置页 4 控件、阶段/情绪卡片、四动作、lint/build/lint-docs/site build |

量级估算（不含评审与前端联调）：Go 侧 8–12 文件、约 700–900 行（含测试）；前端 3–5 文件 + 5 locale。按当前风格分 8 次提交，不做一次性大改。

## 12. 验收

```sh
go build -tags 'stdjson' ./...
go test -tags 'stdjson' ./pkg/memstore ./pkg/agent ./pkg/config ./web/backend/api -count=1 -timeout=180s
cd web/frontend && pnpm run lint && pnpm run build
make lint-docs
cd site && npm run build
```

关键用例：

- 情绪衰减：固定时钟、半衰期边界、重启一致。
- 事件原子叠加：连续两个事件不丢衰减。
- 节流：`user_absent` 每自然日一次；`user_cold` 每 6 小时一次。
- `mood_concern` low/high 主动联系文本不同；旧 `mood_check` topic 按 low 兼容。
- 情绪不触发 `send_tts` overlay；用户明确要求语音时才出现。
- 阶段 candidate 不自动生效；确认后生效；拒绝后 7 天不重复提示；并发确认返回 409。
- 保护态只收紧频率，不出现“更亲密”文案；危机词不进入该状态。
- 里程碑 pending 不进固定块；active 最多 3 条；遗忘后消失。
- 固定块不超预算；`TotalTokens=BaseTokens+BoundaryTokens`；关闭时输出与 0.9.21 一致。
- 旧 config 加载成功；7 处构造点均传递新字段。
- 设置页：GET 返回 4 个新字段；PUT 保存后网关重载生效；旧配置无字段时可加载。
- 阶段端点：confirm/reject/exit_guard/evaluate 四动作；并发确认 409；DELETE 拒绝删除 `user_name` 等用户事实键。
- 手动里程碑：`POST /api/memory/entries` 写入 `facet=关系里程碑` 时自动补 `milestone_kind=manual`，并出现在固定块。
- review 页展示 `facet`/`milestone_kind`，里程碑确认后进入 active。
- 所有开关关闭时：设置页相关控件置灰，后端不写派生状态，关系页不显示阶段/情绪卡片。

## 13. 风险 / 回滚 / 灰度

| 风险 | 对策 |
|---|---|
| 情绪误判、表演感 | 默认关闭；仅事件驱动；半衰期 12h；小幅度；状态行禁止提及与索取 |
| 依赖保护态被当成升级奖励 | `dependent_risk` 保护态命名；只收紧；模型不可推进；文案禁止正向暗示 |
| 自伤/危机误判 | 不纳入状态机；现有敏感分级保留；危机干预独立立项 |
| 固定块挤占画像/边界 | 里程碑预留 ≤60 tokens；边界优先；预算测试 |
| 写放大与并发丢更新 | 单 key JSON 原子事务；情绪按事件节流；证据每轮异步写入；阶段评估每日一次 |
| 多域误用 | 不提供开关；文档明确 v4 限制；未来单独立项 |
| 配置漂移 | 7 处构造点清单 + 旧配置测试 |
| 阶段确认并发 | 单事务读取 candidate 并比较 `evaluated_at`；冲突 409 |

回滚：

- 关开关立即停用全部新行为；固定块恢复原样。
- 删除 `ai_mood`/`relationship_evidence`/`relationship_stage*` 键即可清除；`relationship_state_history` 保留旧值。
- 无 Schema 变更，不需要数据库回滚；代码按提交逐个 revert。
- owner 已确认的阶段不会自动回退；用关系页 PUT 改回或 DELETE 删除。

## 14. 文档同步

- `docs/guides/memory.md` / `memory.zh.md`：新增“伴侣状态（默认关闭）”章节，说明情绪、阶段、保护态、门控与隐私边界。
- `docs/reference/memory-schema-v4.md` / `.zh.md`：无表变更；补充 `relationship_state` 内部键与多域限制。
- `CHANGELOG.md` + `docs/releases/v<version>.md`：按实际发版补；本文不授权发版。
- `site/` 中英同步：memory 页面、changelog、roadmap（P2 状态按实际实施更新）。
- 前端 5 语言同步。
- 修正 CHANGELOG 0.9.15 第 77 行“当前仅记录调试日志”与同文件第 83 行/代码不一致的表述。

## 15. 未决与后续

1. 阶段阈值和评分权重需灰度期用真实数据校准；本文数值是初始值，不是产品承诺。第一版不在设置页暴露阈值配置，灰度期用代码常量调整，稳定后再考虑 UI；owner 可通过“立即重新评估”和直接改 stage 覆盖结果。
2. 危机干预（自伤/自杀表达的安全响应）需独立立项，不在本方案内。
3. 真正多域关系状态需 Schema 变更（主键重建），单独立项。
4. 完整叙事线（`memory_clusters` 摘要、章节化共同经历）仍属既有 P2 后续项；本方案只做 episode 级里程碑。
5. 依赖保护态的独占措辞词表需要在灰度期复核误判率。

## 16. 实施记录（本地已提交，未推送、未发布）

### 16.1 已完成

- 配置：`MemoryConfig` 新增 4 字段与 `EffectiveCompanionMoodHalfLifeHours`；7 处 `memstore.Config` 构造点同步；旧配置兼容测试。
- memstore：`companion.go` 状态读写/衰减/节流/阶段确认/删除键；`service.go` 宿主与 owner 方法；recall feedback 查询与幂等写入；LLM 里程碑归一化；规则里程碑 pending；固定块过滤/注入/预算；`FixedUsage` 扩展。
- agent：入站 `previousSeen` 与关系事件；LLM `user_valence`/`user_arousal`/`milestone_*` 容错解析；worker 情绪事件；主动联系 low/high 分流；阶段门控；recall feedback 接线。
- API：`POST /api/memory/relationship/stage`（confirm/reject/exit_guard/evaluate）、`DELETE /api/memory/relationship`、设置接口自动暴露新字段、手动里程碑自动补 `manual`。
- 前端：`MemorySettings` 与新类型；阶段/情绪卡片与四动作；设置页 4 控件；5 语言文案。
- 文档：本计划、`docs/guides/memory.md` / `.zh.md`、schema 参考中英、`site/docs/memory.md` / `memory-schema-v4.md` 及中文镜像。

### 16.2 实施差异（相对设计）

1. 证据计数按私聊入站每轮异步写入，不做每 10 条批量落盘；本地单用户量级下优先保证计数准确。
2. 情绪原因码只用于调试/后台，不进入提示词；固定块只渲染状态与语气，避免“用户没回”被转成催回。
3. `mood_check` 的等级编码在 topic（`mood_check:low|high`）；旧 `mood_check` 按 low 兼容。
4. owner 手动里程碑通过现有 `POST /api/memory/entries`，后端自动补 `milestone_kind=manual`，默认 active；模型/规则候选仍强制 pending。
5. `user_valence` 由抽取 worker 消费；可选数值使用 `flexibleFloat`，单字段异常归零，不导致整包降级。
6. 多域关系状态仍未实现；未新增运行期开关，避免“开了也不生效”。默认与唯一支持模式为单 `legacy_unassigned`。
7. `FixedUsage.MilestoneTokens` 计入 `BaseTokens` 分解，`TotalTokens=BaseTokens+BoundaryTokens` 不变。

### 16.3 验证结果

| 命令 | 结果 |
|---|---|
| `go build -tags 'stdjson' ./...` | 通过 |
| `go test -tags 'stdjson' ./pkg/memstore ./pkg/config ./web/backend/api ./pkg/agent ./pkg/tools -count=1 -timeout=300s` | 全部通过（memstore 4.6s、config 0.2s、api 9.2s、agent 67.6s、tools 10.4s） |
| `cd web/frontend && pnpm run lint` | 0 errors；8 条既有 `react-hooks/exhaustive-deps` warning |
| `cd web/frontend && pnpm run build` | 通过 |
| `make lint-docs` | 通过 |
| `cd site && npm run build` | 通过（en + zh-Hans） |

未运行：race、真实 gateway/UI smoke。已分 6 个提交，未推送、未打 tag、未触发 Release。

### 16.5 本地提交

| 提交 | 内容 |
|---|---|
| `9c73d18c` | `feat(memory): 增加伴侣状态配置与存储核心` |
| `80eae777` | `feat(memory): 注入伴侣状态并接线关系反馈` |
| `3dd6e6b1` | `feat(agent): 接入伴侣事件与主动联系门控` |
| `49a7b5b0` | `feat(web): 增加关系阶段与伴侣状态后台接口` |
| `92fe314b` | `feat(web): 增加伴侣状态设置与关系页` |
| `a43c38b2` | `docs: 记录伴侣状态实施与默认关闭边界` |

本记录的状态更新为独立 `docs` 提交；`main` 领先 `origin/main`，尚未推送。

### 16.4 仍未完成

- 阶段阈值/评分权重的真实数据校准。
- 危机干预（自伤/自杀表达）独立立项。
- 真正多域关系状态的 Schema 变更（主键重建）。
- 完整叙事线（`memory_clusters` 摘要）；当前只有 episode 级里程碑。
- 站点 `site/` 同步：按发布门禁在正式发版时执行，本次未发布不改站点版本说明。

## 附录 A：代码事实索引（基线 `f955ab76`）

| 事实 | 位置 |
|---|---|
| `relationship_state` 主键全局 `key` | `pkg/memstore/store.go:163-175` |
| 历史表主键 `(key,valid_from)` | `pkg/memstore/store.go:176-188` |
| 关系状态写入只允许 legacy 域 | `pkg/memstore/relationship.go:113-118` |
| 关系状态读取只匹配当前域/空串 | `pkg/memstore/relationship.go:33-41` |
| 固定块基础/边界预算与顺序 | `pkg/memstore/retrieve.go:411-499` |
| 预算顺序裁剪 | `pkg/memstore/retrieve.go:703-727` |
| `FixedUsage` 七个字段 | `pkg/memstore/types.go:287-295` |
| `memory` 工具 `add` 接受任意 layer | `pkg/tools/memory.go:200-236` |
| `memory update_state` 直接拒绝 | `pkg/tools/memory.go:411-412` |
| 主动联系四类触发器 | `pkg/agent/proactive_recall.go:17-90` |
| `moodProactive` 未分 low/high | `pkg/agent/proactive_recall.go:171-201` |
| `mood_concern` 解析 | `pkg/agent/memory_extraction_llm.go:130-183` |
| 入站记录 last channel/chat type | `pkg/agent/agent.go:554-578` |
| state 时间戳更新 | `pkg/state/state.go:110-140` |
| LLM 抽取严格 JSON 解析 | `pkg/agent/memory_extraction_llm.go:137-166` |
| 条目 attributes 持久化 | `pkg/memstore/store.go:866,890-904` |
| `List` 支持 facet/domain/audience | `pkg/memstore/store.go:1090-1171` |
| recall feedback 表 | `pkg/memstore/migrate.go:953-958` |
| 反馈写入无查询方法 | `pkg/memstore/commitment.go:295-304` |
| 主动联系默认值 | `pkg/config/defaults.go:548-549` |
| 心跳默认 30 分钟 | `pkg/config/defaults.go:523-525` |
| 配置构造点 7 处 | `pkg/agent/memory_runtime.go:14`、`pkg/agent/instance.go:200`、`web/backend/api/memory.go:75,796`、`cmd/picoclaw/internal/memory/command.go:313`、`pkg/tools/memory.go:158,178` |
| 后台条目请求已支持 layer/facet/attributes | `web/backend/api/memory.go:175-199,226-248` |
| 后台设置 GET/PUT 使用整份 MemoryConfig + 严格解码 | `web/backend/api/memory.go:984-1053` |
| 后台 review 路由 | `web/backend/api/memory.go:48-49` |
| 前端 `MemorySettings` 逐字段类型 | `web/frontend/src/lib/memory-api.ts:332-357` |
| 前端设置页组件 | `web/frontend/src/components/memory/memory-page.tsx:1922` |
| 前端关系页组件 | `web/frontend/src/components/memory/memory-page.tsx:1072` |