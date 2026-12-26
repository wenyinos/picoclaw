---
id: memory-schema-v4
title: 记忆 Schema v4 与迁移
sidebar_label: Schema v4 与迁移
---

# 记忆 Schema v4 与迁移

PicoClaw 主库 Schema 为 **v4**。0.7.0 引入唯一的 `v3 → v4` 迁移段。从 0.7.25 到 1.3.5 都不改变主库版本，只给独立 `forget-ledger.db` 增加表与列。1.3.5 在账本中新增 `ledger_keys`（HMAC 密钥轮换）与 `origin_retractions`（跨备份撤回同步），多域关系状态与 capsules 复用现有 v4 表，保持零迁移。

旧的 `v1 → v2 → v3` 链已移除。v1 或 v2 数据库会被明确拒绝，必须先用 0.6.x 构建打开一次升级到 v3。

## v4 新增内容

| 领域 | 对象 |
| --- | --- |
| 归属 | `memory_domains`、`memory_actor_bindings`、`memory_processing_grants` |
| 条目治理 | `entries.domain_id`、`row_revision`、`archived_from`、`event_start`、`event_end`、`sensitivity`、`qualifiers`、`qualifiers_hash`、`evidence_status`、`freshness` |
| 证据 | `sources.origin_event_id`、`origin_revision`、`confirmation_event_id`、`evidence_root`；`memory_origin_events` |
| 派生视图 | `memory_summary_evidence`、`memory_dependencies`、cluster/summary 的 `generation` 与 domain 列 |
| 持久任务 | `memory_jobs`、`memory_change_plans` |
| 陪伴 | `memory_commitments`、`memory_recalls`、`memory_recall_feedback` |
| 语义检索（可选增量） | `entry_embeddings`（整条向量；`entry_id, model` 主键，`dim`、`vector` BLOB、`content_hash`）与 `entry_embedding_chunks`（分块向量；`entry_id, model, chunk_index` 主键，`chunk_hash`、`content_hash`）；两个删除触发器随条目清理向量 |
| 人格域（0.9.16） | `personas.domain_id` + `ix_personas_domain`；required 修复列，旧库缺列时 fail-closed，显式 migrate 建列 |
| 遗忘安全 | 独立 `memory/forget-ledger.db`，保存 HMAC 选择器与可恢复目标清单 |

`entry_embeddings` 与 `entry_embedding_chunks` 为可选表：旧 v4 库正常打开、语义通道自动禁用，显式 `picoclaw memory migrate` 幂等建表（先备份）。只有与条目当前 `content_hash` 匹配的向量参与检索；其他模型的向量按 `model` 列隔离。检索取同一 entry 的最佳块余弦；分块回填完成前继续使用整条向量。

## 0.9.30 伴侣状态（Schema 仍为 v4）

- 不新增表、列或 `schema_version`。派生状态使用 `relationship_state` 的四个内部键：`ai_mood`、`relationship_evidence`、`relationship_stage`、`relationship_stage_candidate`。
- 主键仍为 `key` / `(key, valid_from)`，因此伴侣状态只支持单 `legacy_unassigned` 域；真正多域需重建主键，单独立项。
- 关系里程碑复用 `entries`（`layer=episodic`、`facet=关系里程碑`、`attributes.milestone_kind`）；模型/规则候选保持 pending，owner 复核后才 active。
- 四个伴侣配置默认关闭；关闭时无派生写入与固定块注入。

## 0.7.25 账本增量

主库 `memory.db` 的 `schema_version` 仍为 `4`，不要因此增加 v5。

| 对象 | 用途 |
| --- | --- |
| `forget_receipts` | 按 `backend + locator_key` 记录清理回执，状态包括 `pending`、`running`、`removed`、`verified_absent`、`blocked`、`unavailable`、`outcome_unknown` |
| `forget_journal.blocked_reason` | 阻塞原因码，只存在独立账本 |
| `forget_journal.updated_at` | 最后状态更新时间 |

账本增量在打开时幂等应用（`CREATE TABLE IF NOT EXISTS` 加带守卫的 `ALTER TABLE`），不写主库版本号。

## 前置条件

1. 数据库报告 `schema_version = 3`：

   ```bash
   sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"
   ```

2. 没有写入进程。迁移或复制前停止 gateway 与 launcher。
3. 为 `VACUUM INTO` 快照预留磁盘空间，约等于 `memory.db` 大小。

v1 或 v2 数据库会被拒绝。先用 0.6.x 构建升级到 v3，再升级 PicoClaw。

## 如何迁移

**0.7.2 及以后不会在启动时迁移。** 已存在的 v3 库，或缺对象的 v4 库，以故障关闭模式打开：dashboard 与 CLI 仍能打开它来执行迁移，但普通记忆读写返回 `schema migration required`。全新空库直接初始化为 v4。

执行显式迁移：

```bash
picoclaw memory migrate
```

或在 launcher 使用 `/memory` → **数据库维护 → 迁移**。页面会在确认前展示当前 Schema、待处理状态、备份路径与迁移后计数。

迁移在一个受守卫的段中完成：

1. 用 `VACUUM INTO` 把 `memory.db.bak-<timestamp>` 与 `forget-ledger.db.bak-<timestamp>` 写入 `memory/backups/`。
2. 用 `CREATE TABLE IF NOT EXISTS` 创建 v4 表。
3. 用带守卫的 `ALTER TABLE` 添加 v4 列，使用预计算的存在性计划。
4. 逐字段重建 `sources`，保留 evidence text、model、prompt version、confidence、确认标志与 `message_id`。缺失旧列使用显式默认值，不丢弃已有数据。
5. 创建隔离的 `legacy_unassigned` 域，并把精确指纹索引替换为 `(domain_id, content_hash)`。
6. 缺失时重建 FTS 投影。
7. 整个段成功后才在同一事务中写入 `schema_version = 4`。

重复执行是安全的：所有语句幂等，第二次运行报告零变更。

## 验证

```bash
sqlite3 memory.db "SELECT value FROM meta WHERE key='schema_version'"   # 4
sqlite3 memory.db "PRAGMA integrity_check"                              # ok
sqlite3 memory.db "SELECT COUNT(*) FROM entries"                        # 不变
sqlite3 memory.db "SELECT COUNT(*) FROM sources"                        # 不变
picoclaw memory inspect <entry-id>                                      # sources 保留 evidence_text
picoclaw memory ledger-verify --backup memory/backups/forget-ledger.db.bak-<timestamp>
```

`ledger-verify` 比较备份 UUID/key ID 与活动账本，并报告 backup/active max seq、applied seq 与 pending 计数。不匹配时非零退出，不能用于遗忘重放。

## 0.7.26 一次性升级向导

主库 Schema 仍为 v4；向导不增加表或版本。`/memory` → **数据库维护 → 修复** 提供：

- 只读预览，之后由 owner 显式确认；
- 强制备份主库与账本；
- 需要时执行 v3 → v4，并只恢复已知 `legacy_unassigned` 默认域；
- 把向导发现的每个 `cancelled`、`blocked`、`failed` cleanup 任务结案为 `legacy_closed`；
- 审计 operation `legacy_cleanup_close` 与 reason code `legacy_cleanup_unverified`，并重新计算恢复状态。

`legacy_closed` 不表示“已验证删除”。它只是让未解决的清理义务不再阻塞记忆。pending 或 running cleanup 不会被结案。报告保留 `residual_risk` 与备份路径。向导返回 `restart_required=true`；重启 gateway/launcher 后重新检查 `picoclaw memory recovery-status`。完整流程见[记忆运维](/docs/memory-operations)。

## 备份配对与还原校验

记忆备份与整机安装会在 manifest 中记录配对证明（`pairing_version: 1`）：主库 Schema/revision 以及账本 UUID、key ID、水位、pending/blocked/applied 计数与义务摘要；两个快照在共享写屏障下用 `VACUUM INTO` 生成。校验时会回读归档并重新计算证明，不匹配即拒绝归档。

常规还原在移动任何文件前会比较归档账本与活动账本：UUID 与 key ID 相同，且包含所有活动义务、身份一致、状态相同或更新。活动账本缺失、损坏、无法读取，水位落后，或义务缺失/降级时拒绝；只有目标确实是未初始化安装时才允许不同身份。整机还原按归档自身配置解析账本。安装后必须通过 v4 结构校验（必需表/列/索引、默认域、账本身份），否则回滚到原路径的旧文件。结构有效但仍有 pending 义务时可以完成，但 `health.ready=false`，恢复门禁保持关闭。

Dashboard 与 CLI 还原只走常规路径。库内灾备替换路径要求精确的 owner 短语：记忆数据库/账本使用 `REPLACE-UNVERIFIED-MEMORY-LEDGER`，整机安装使用 `REPLACE-UNVERIFIED-FULL-INSTALL`；它们仍校验归档本身，并把旧文件移入隔离的 pre-restore 回滚目录。Dashboard 与 CLI 未暴露这些入口。

## 回滚

- 应用回滚意味着关闭新能力，而不是降级 Schema。0.6.x 二进制不得写入 v4 数据库。
- 数据回滚需要离线操作：把数据库快照恢复到新路径，再重放最新 `forget-ledger.db`。只恢复快照可能复活快照之后被遗忘的内容。
- 0.7.10 起，迁移与修复备份同时包含数据库与账本；成对恢复，并用 `picoclaw memory ledger-verify --backup <ledger snapshot>` 验证。
- 0.7.25 起，`replay-forget` 默认预览，只重放 eligible intent。`blocked`、`unsupported`、`unapproved` 不执行。Manifest v2 逐目标记录 domain 与 revision；legacy manifest 需要 HMAC digest proof。
- 历史操作只通过 `picoclaw memory forget-audit` 审计，不伪造账本行或删除。

## 故障处理

| 故障 | 行为 |
| --- | --- |
| v1 或 v2 数据库 | 明确拒绝，不产生部分写入 |
| 数据库版本高于二进制 | 在任何 DDL 前拒绝 |
| 迁移中断 | 事务回滚；数据库保持故障关闭，直到 owner 再次执行迁移 |
| 缺失索引、触发器或 FTS | 备份后由显式幂等段修复 |
| 缺失业务、义务或审计表 | 返回 `non_repairable`；恢复备份，不创建空表 |
| 账本缺失 | 记忆读取可用；`forget` 故障关闭 |
| 账本身份损坏 | 读取可用；`forget` 与 `replay-forget` 故障关闭，身份不会被重置 |
| journal 已写、主库未清理 | 下次启动做账本对账；只重放 eligible intent |
| pending/blocked intent 或未完成清理 | 长期记忆故障关闭；普通聊天可在无记忆状态下运行 |
| 缺清理回执或 `outcome_unknown` | `memory cleanup` 非零退出，不能声称完成；遗留的 `running` 回执没有证明时保持 unavailable/blocked |
| 备份/还原账本证明或活动账本无效 | 常规还原在移动任何文件前拒绝；只能使用带精确确认短语的库内灾备路径 |
| 还原后的数据库未通过 v4 结构校验 | 安装/迁移回滚到 pre-restore 原文件，不报告 `Applied` 成功 |
| 结构有效但带 pending cleanup/intent | 安装完成但 `health.ready=false`；恢复门禁保持关闭，直到义务清理完成 |
| 主库从备份恢复 | 先看 dry run，再执行 `picoclaw memory replay-forget --yes` |

## 哪些内容不迁移

- 不从姓名、会话或“只有一个用户”猜测 owner。现有行留在 `legacy_unassigned`，直到 owner 认领。
- 没有 `origin_event_id` 的旧行保留空 origin；迁移不会伪造消息身份。
- 已移除的 v3 数据修复（硬编码条目重分类、生日恢复）不会重放。需要时先用 0.6.x。

## 从旧版本升级

- **0.3.x**：`picoclaw memory import --from <old-workspace>` 把旧 `MEMORY.md` 一次性导入 SQLite。导入内容默认 `private`、`pending`、`legacy_unassigned`。HTTP 导入返回 `410`。
- **0.4.x 到 0.5.x**：0.5.0 引入 schema v2，0.5.10 引入 schema v3。这些版本在首次打开时自动迁移；0.7.2 及以后不会。
- **0.5.x 到 0.7.x**：v3 到 v4 必须显式执行。停止服务，备份包含 `forget-ledger.db` 的 memory 目录，启动 0.7.x，执行迁移，然后用 `PRAGMA integrity_check`、`picoclaw memory audit` 与条目计数验证。
