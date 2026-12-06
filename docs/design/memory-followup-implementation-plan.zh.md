# PicoClaw 记忆增强后续实施计划（P0 / P1 实施，P2 排期）

> **状态：P0/P1 已于 0.9.16 实施；P2 仅排期。** 基线：`main` @ `492d4b22`（0.9.15）。实施记录：`a9bb83fb`（P0）、`922c9449`（P1）。
> 范围：P0 = memory 工具语义检索；P1 = persona 域列；P2 = 关系叙事与里程碑（仅排期）。
> 已确认前提：四项反馈中，P0/P1 实施；P2 单独立项排期；向量规模为"可选功能容量边界"（语义检索默认关闭），仅补文档说明，不做量化工程。

## 1. 现状核实（代码证据）

### 1.1 P0：memory 工具语义检索缺失

- `pkg/tools/memory.go` 的 `search` 分支调用 `svc.Search(ctx, mc, memstore.SearchOptions{...})`，未设置 `QueryVector` / `EmbeddingModel`，因此只走四通道词面/时间检索。
- `MemoryService.Search`（`pkg/memstore/service.go:124`）只覆盖 `DomainID/Channel/ChatKindHint/ExcludeExpired/PrivateChannelExclusions`，**其余 SearchOptions 字段原样透传**——`QueryVector`/`EmbeddingModel` 可直接使用，无需改 service 层。
- 工具构造：`NewMemoryTool(workspace, dbPath, reviewRequired)`（`pkg/tools/memory.go:23`）不持有 provider/config，需要在构造时注入查询向量解析器。
- 基础设施已就绪：`entry_embeddings` 表、`providers.EmbeddingProvider`、`queryEmbeddingVector()`（`pkg/agent/memory_embedding.go`）与 `queryEmbeddingCache`（LRU 128 / TTL 10 分钟）。

### 1.2 P1：persona 无域列

- `personas` 表（`pkg/memstore/store.go:189`）字段为 `id,name,version,content,active,realm,audience,scope,created_at`，**无 `domain_id`**。
- `GetActivePersonaForChat`（`pkg/memstore/relationship.go:262`）按 `active=1` + realm/audience 可见性取**全局第一个** active persona——并非按 chat 绑定，多域下"恋人/朋友"人格必然串味。
- `BuildFixedContextForDomain` 已按域读取 profile/relationship/boundary，但调用 persona 时未传域。
- persona 写入口：`PUT /api/memory/persona`（`web/backend/api/memory.go:927`），body 含 `id/name/content/activate/realm/audience/scope`；owner-only，经 `MemoryService.UpsertPersona`。

### 1.3 P2：叙事与里程碑现状

- 有 `memory_clusters`（主题簇：`title/topic/generation/stage_start/stage_end`）与 `memory_relations`（类型化边）可作叙事基础；无 `milestone` 结构、无"关系叙事线"注入。
- 现状注入只有 profile/relationship/boundary 固定块 + 查询相关检索，没有"我们的故事"类摘要。

## 2. P0：memory 工具语义检索（先实施，无 schema）

### 2.1 设计

- **共享查询向量解析器**：把 `queryEmbeddingCache` 实例提升为 AgentInstance 级，创建 `AgentInstance` 时同时注入 `ContextBuilder`（`WithQueryEmbedding`）与 `MemoryTool`（新构造参数），保证提示词检索与工具检索共享同一份 LRU 缓存，同一 query 不重复调用 Provider。
- **MemoryTool 注入**：`NewMemoryTool` 增加可选参数 `queryVector func(ctx context.Context, query string) ([]float32, string, bool)`；instance 构造时用 `queryEmbeddingVector(cfg.Memory, cache)` 闭包包装（复用 `semantic_retrieval_enabled` + `embedding_model` 判定）。
- **search 分支**：在构造 `SearchOptions` 时：
  ```go
  if t.queryVector != nil {
      if vec, model, ok := t.queryVector(ctx, query); ok {
          opts.QueryVector, opts.EmbeddingModel = vec, model
      }
  }
  ```
- **权限不变**：仍然走 `svc.Search`，由 `MemoryService` 覆盖 DomainID/Channel/ChatKind；向量通道在 `retrieveCandidates` 内与四通道共享 SQL 权限过滤。
- **降级**：无模型、provider 不支持、超时（5 秒）、维度错误 → `ok=false` → 四通道词面/时间检索，工具不报错。
- **覆盖边界（已拍板）**：仅 `search` action 接入语义通道；`inspect`、`add`、`correct` 等不涉及检索，保持现状。
- 无 UI、无新配置字段（复用 `semantic_retrieval_enabled` / `embedding_model`）。

### 2.2 改动清单（约 3 文件）

| 文件 | 改动 |
|---|---|
| `pkg/tools/memory.go` | `MemoryTool` 增加 `queryVector` 字段与构造参数；`search` 分支填充 `QueryVector/EmbeddingModel` |
| `pkg/agent/instance.go` | 创建 `MemoryTool` 时注入共享 cache 的查询函数；`WithQueryEmbedding` 改为接收 cache |
| `pkg/agent/context.go` / `memory_embedding.go` | `WithQueryEmbedding(cfg, cache)` 签名调整；cache 构造位置移到 instance 装配 |
| 测试 | `pkg/tools/memory_test.go`（fake 向量函数：语义命中、禁用降级、缓存命中）；`pkg/agent/memory_embedding_test.go` 补共享 cache 用例 |

### 2.3 验证

- `go test -tags 'stdjson' ./pkg/tools ./pkg/agent ./pkg/memstore -count=1`。
- 合成 fixture：词面完全无关但向量相近的条目在工具 search 中命中；无 provider 时结果与现状一致。
- 延迟：工具路径可能增加一次 query embedding（缓存未命中时 100–300ms，5 秒超时后降级）；不改变聊天主路径。

### 2.4 风险 / 回滚

- 风险：工具调用延迟增加（有缓存 + 超时）；共享 cache 的并发安全（现有 mutex 覆盖）。回滚：单 commit revert，无数据变更。

## 3. P1：persona 域列（实施，schema 变更）

### 3.1 Schema 决策（已拍板 2026-12-06：方案 A，required，fail-closed）

**方案 A（已采用）**：`personas.domain_id` 纳入 v4 修复列检测（`v4PersonaColumns`）——旧 v4 库 Open 进入 `ErrMigrationRequired`，显式 `picoclaw memory migrate` 执行：

```sql
ALTER TABLE personas ADD COLUMN domain_id TEXT NOT NULL DEFAULT 'legacy_unassigned';
CREATE INDEX IF NOT EXISTS ix_personas_domain ON personas(domain_id, active, realm, audience);
```

- 与 §4.2 fail-closed 语义一致；persona 是注入必读路径，缺列不应静默降级。
- 代价：升级 0.9.16 后需一次显式迁移（自动备份，幂等）。
- 方案 B（可选列、双路径）已排除，不实施。

### 3.2 读取路径

- 新增 `GetActivePersonaForChatDomain(ctx, domainID, channel, chatKind, privateChannels, injectFictional)`：先查 `WHERE active=1 AND domain_id=?` 的可见 persona；**该域没有 active persona 时回退查询 `domain_id='legacy_unassigned'` 的 active persona**（已拍板：回退全局默认，旧配置升级后行为不变；新域配置自己的 persona 后按域隔离）。旧方法 `GetActivePersonaForChat` 委托 `domainID=legacy`（CLI/测试兼容）。
- `BuildFixedContextForDomain` 调用新方法并传 `domainID`（当前固定块已传域，只差 persona 这一处）。

### 3.3 写入与管理

- `UpsertPersonaScoped` 增加 `domainID` 参数（新方法，旧方法委托 legacy）；写入校验：`domain_id` 为空 → legacy；域必须存在（`GetDomain`）或归属 legacy。
- `PUT /api/memory/persona` body 增加 `domain_id`；`GET /api/memory/persona` 返回 `domain_id`；保持 owner-only（不开放模型写入）。
- 前端 `/memory` 的 persona 编辑区增加「记忆域」下拉（数据源 `GET /api/memory/domains`），五语言文案。
- 迁移：旧 personas 回填 `legacy_unassigned`（DDL 默认值覆盖）。

### 3.4 改动清单（约 7 文件）

| 文件 | 改动 |
|---|---|
| `pkg/memstore/store.go` / `migrate.go` | personas 建表加列、`v4PersonaColumns` 检测、ALTER + 索引、幂等 |
| `pkg/memstore/relationship.go` | `GetActivePersonaForChatDomain`、`UpsertPersonaScopedDomain`（旧方法委托） |
| `pkg/memstore/retrieve.go` | `BuildFixedContextForDomain` 使用域 persona |
| `web/backend/api/memory.go` | persona GET/PUT 增加 `domain_id` |
| `web/frontend/src/components/memory/memory-page.tsx` | persona 编辑加域下拉 |
| `web/frontend/src/i18n/locales/*.json`（5 个） | 新文案 |
| 测试 | migrate（缺列→pending/自愈/幂等）、域隔离读取、API 写域、旧 API 兼容 |

### 3.5 验证

- `go test -tags 'stdjson' ./pkg/memstore ./web/backend/api ./pkg/agent -count=1`。
- 迁移：模拟旧库缺列 → `PendingMigration`、`ApplyMigration` 后列存在、第二次零变更。
- 端到端：域 A 的 persona 只在域 A 的固定块出现；域 B 使用自己的 active persona；`legacy` 旧 persona 保持原样。
- 前端 `pnpm run lint` + `pnpm run build`；`make lint-docs`；site 文档同步。

### 3.6 风险 / 回滚

- 风险：旧库升级需一次显式迁移（方案 A）；persona 变更走 owner API，模型不可写，治理不变。
- 回滚：恢复迁移前备份（`memory/backups/memory.db.bak-*`）+ 旧二进制；新列对旧代码无影响（旧代码 SELECT 指定列）。
- 文档：guides（memory 域）、schema 参考、CHANGELOG、site 中英。

## 4. P2：关系叙事与里程碑（仅排期，单独立项）

### 4.1 目标

把"事实集合"升级为"我们的故事"：叙事线（共同经历按时间/主题连成章节）+ 关系锚点（第一次见面、第一次争吵后和好、认识一周年等 milestone），并在固定块/检索中按预算注入叙事摘要。

### 4.2 排期（已拍板：目标 0.10.0）

| 阶段 | 时长 | 产出 |
|---|---|---|
| 需求定义 | 1 周 | 叙事线口径、milestone 类型清单（可扩展）、注入策略（摘要 vs 事件）、owner/模型权限边界 |
| 设计 | 1 周 | schema 方案（`memory_milestones` 新表或 `memory_clusters` 扩展：kind/at/participants/evidence_entry_ids）、按域/受众隔离、预算、遗忘联动、API/UI |
| 实施 | 2–3 周 | memstore（表/治理/检索）、agent 固定块注入、API/前端、五语言、测试 |
| 灰度 | 1 周 | 默认关闭（`narrative_enabled=false`）、owner 预览、真实数据验证 |

- 依赖：P1 域列（叙事按域隔离）。
- 验收：milestone CRUD、叙事注入受 `budget_tokens` 约束、遗忘条目联动移除叙事引用、五语言、文档同步。
- 明确不做：自动生成"关系结论"、情绪推断式叙事、跨域共享叙事。

## 5. 执行顺序与门禁

1. **P0**（无 schema）：实施 + 测试 + 文档（guides 搜索语义小节补"工具搜索也走语义通道"）→ 本地提交。
2. **P1**（schema）：按 §3.1 拍板方案 → 迁移 + 读取 + 写入 + UI + 测试 + 文档（schema 参考/guides/site/CHANGELOG）→ 本地提交；涉及 schema 变更按 AGENTS §4.2 走显式迁移与备份。
3. **P2**：需求评审通过后单独立项，不阻塞 0.9.x 补丁。
4. 向量规模：在 guides/site/release 的语义检索小节补"默认关闭；仅在开启后适用，万级内无感、十万级需评估内存"，不做量化工程。

## 6. 决策记录（全部已落定，2026-12-06）

| # | 决策 | 结论 |
|---|---|---|
| 1 | P1 schema 方案 | **方案 A：required（fail-closed）**——`personas.domain_id` 纳入 v4 修复列；旧库升级需一次显式 migrate（自动备份、幂等）；方案 B 已排除 |
| 2 | 多域 persona 回退 | **域无 active persona 时回退 `legacy_unassigned` 的 active persona**；新域配置自己的 persona 后按域隔离 |
| 3 | P0 覆盖边界 | **仅 `search` action 接入语义通道**；`inspect`/`add`/`correct` 保持现状 |
| 4 | P2 目标版本 | **0.10.0**；P0/P1 作为 0.9.16 补丁先行 |
| 5 | P2 需求评审 | 0.9.16 发布后启动，具体日期由 owner 指定 |
