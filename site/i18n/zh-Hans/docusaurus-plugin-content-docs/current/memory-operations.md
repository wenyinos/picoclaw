---
id: memory-operations
title: 记忆运维、恢复与遗忘
sidebar_label: 运维与恢复
---

# 记忆运维、恢复与遗忘

长期记忆采用故障关闭策略。缺对象的数据库、身份损坏的账本、未解决的遗忘义务或不完整的清理，都会让长期记忆在 owner 处理前不可用。普通聊天可以在无记忆状态下继续，dashboard 与 CLI 仍可用于修复。

## 1.3.5 账本、备份与导出更新

- **HMAC 密钥轮换与撤回同步**：`forget-ledger.db` 新增 `ledger_keys`（HMAC 密钥轮换）与 `origin_retractions`（跨备份与还原的撤回同步）。
- **持久化 `MemoryUseManifest`**：记忆依赖跨回合与摘要持久化，便于审计失效与重放。
- **备份上传/下载与导出筛选**：Dashboard 支持上传/下载记忆与整机备份归档，并提供按条件筛选的记忆导出。
- **`/incognito` 临时无记忆会话**：开启后该会话不写入长期记忆，也不触发记忆抽取。

## 遗忘流程

`picoclaw memory forget` 与 owner API 按以下顺序执行：

1. 校验请求与可信 actor。
2. 在独立 `forget-ledger.db` 写入 pending intent：版本化 HMAC 选择器、目标清单与 request ID。
3. 在**同一个主库事务**中删除条目、失效派生摘要并入队 `forget_cleanup`。
4. 在账本中标记 intent 已应用。

两个 SQLite 数据库没有共同原子事务。两步之间崩溃时，下次打开由账本对账处理；账本不会被改写成主库已提交。

`applied` 只描述主库阶段，不证明会话文件、摘要、Seahorse 行、导出或备份已清理。

账本不保存记忆正文。选择器是版本化 HMAC。账本身份缺失或损坏时读取仍可用，但 `forget` 与 `replay-forget` 故障关闭；PicoClaw 不会静默创建空账本或新身份。

## 清理回执

0.7.25 起，独立账本按 `backend + locator_key` 记录 `forget_receipts`：

| 状态 | 含义 |
| --- | --- |
| `pending` | 尚未处理 |
| `running` | 清理进行中 |
| `removed` | 找到并删除 |
| `verified_absent` | 已检查且内容不存在 |
| `blocked` | 该 locator 的清理被阻塞 |
| `unavailable` | 后端或 locator 无法检查 |
| `outcome_unknown` | 已执行但结果无法证明 |

缺失 locator 回执按 missing 计。`done`、退出码 `0` 或 `removed=0` 都不是完成证明。在声称成功前检查 `CleanupOutcome.Details`、`Unavailable`、`OutcomeUnknown`。

崩溃遗留的 `running` 回执不会被自动提升为 `verified_absent`：只有后端给出目标确实不存在的显式证明才能标记 `verified_absent`。没有该证明的 `root_no_match` 保持 `unavailable` 并阻塞任务；恢复门禁会保持关闭，直到 owner 处理或重排。

清理任务使用逐次领取的租约围栏。每次领取生成唯一 lease token；worker 运行期间续租，续租/完成/失败/阻塞/回执写入都必须匹配当前 lease token 与 attempt。如果租约过期并被另一个 worker 重新领取，迟到的旧 worker 会收到 `ErrJobLeaseLost`，不能覆盖新尝试的终态或回执。

JSONL 清理依赖 session locator，并对完整 `Content` / `ReasoningContent` 做规范化 HMAC 匹配；它不是逐词语义删除，也不能只凭 `MessageID` 定位消息。Seahorse 清理在同一事务中删除消息、part、上下文项与依赖摘要。无法验证的内容报告为 `partial` 或 `unavailable`，绝不猜测。

## 从备份恢复后重放

`picoclaw memory replay-forget` 在数据库恢复后重放 eligible 账本 intent。它不依赖数据库级墓碑扫描。

- 默认只读预览。
- CLI 需要 `--yes` 才执行；API 在请求体设置 `dry_run: false` 时执行，`confirm=true` 会被接受，但当前未在该端点强制要求。
- Manifest v2 逐目标记录 domain 与 `expected_revision`。没有 revision 的 legacy manifest 需要 content HMAC digest proof。
- `blocked`、`unsupported`、`unapproved` intent 永不执行。
- 多目标冲突会整批中止，零修改。

只恢复旧主库而不重放最新账本，可能复活快照之后被遗忘的内容。始终成对恢复数据库与账本，并先运行 `ledger-verify`。

常规记忆还原与整机还原在移动文件前会校验归档的账本配对证明：归档必须具有相同的账本 UUID/key ID，且包含所有活动义务、状态相同或更新；活动账本缺失、损坏、无法读取，水位落后，或义务缺失/降级时拒绝还原。只有目标确实是未初始化安装时才允许不同账本身份。安装后的结构校验失败会回滚到 pre-restore 旧副本；仍有 pending cleanup/intent 时报告 `health.ready=false`，不会宣称已就绪。库内灾备替换路径要求精确短语 `REPLACE-UNVERIFIED-MEMORY-LEDGER`（记忆库/账本）或 `REPLACE-UNVERIFIED-FULL-INSTALL`（整机安装）；Dashboard 与 CLI 未暴露这些灾备入口。详见[备份与还原](./memory.md#备份与还原)。

## 重排未完成的清理

`blocked`、`failed`、`cancelled` 清理任务不能被编辑成成功，也不会自动重试。

```bash
picoclaw memory requeue-job <job-id> --yes
```

命令创建 successor 任务，并把旧行标记 `superseded`。原始审计行与账本批准保持不变。API 等价接口为 `POST /api/memory/jobs/{id}/requeue`。1.1.0 只校验任务状态，不校验 job kind；请把它当作清理任务的操作工具，而不是通用任务编辑器。

## 修复预览守卫

`POST /api/memory/repair/preview` 返回匹配数量、样例外加 `filter_fingerprint` 与当前 Store `revision`。`POST /api/memory/repair/apply` 必须携带 `filter_fingerprint` 与 `expected_count`（提供 `expected_revision` 时也会校验）。缺少守卫字段返回 HTTP 400；若筛选指纹、匹配数量或 revision 在预览后发生变化，apply 会在备份和修改条目前返回 HTTP 409（`memstore: repair preview is stale`）。Dashboard 将确认绑定到已预览的筛选快照，过期预览不能提交。

## 恢复门禁

`picoclaw memory recovery-status` 报告长期记忆是否就绪，未就绪时非零退出。启动预检与状态命令聚合：

- pending 或 blocked 账本 intent；
- pending、running、blocked、cancelled 清理任务；
- 缺失默认域或孤儿 domain 行；
- 账本不可用或损坏。

存在任一情况时，长期记忆返回 `ErrMemoryNotReady`，而不是返回旧状态。普通聊天可以在无记忆状态下运行。0.7.26 之前启动预检可能关闭进程级缓存 Store；0.7.26 及以后会保持该共享 Store 打开。

`picoclaw memory cleanup` 排空 `forget_cleanup` 队列。gateway PID 存活时拒绝运行；覆盖 JSONL 与 Seahorse；存在 pending/running/blocked/cancelled 积压或回执不完整时非零退出。

## 0.7.26 一次性升级向导

当 0.7.20–0.7.25 升级报告 `default_domain_missing`、`entries_without_domain` 或历史 `cancelled_cleanup_jobs` 时使用。

打开 `/memory` → **数据库维护 → 修复** → **一次性升级向导**。这是显式 owner 操作，启动时绝不运行。

1. **预览**（`GET /api/memory/upgrade/preview`）：Schema 状态、默认域、孤儿条目、历史清理任务与所有剩余阻塞项。
2. **确认**（`POST /api/memory/upgrade/apply`，`confirm=true`）。
3. **备份**：先备份主库与独立账本；备份失败即停止。
4. **修复**：需要时执行 v3 → v4，并只恢复已知 `legacy_unassigned` 默认域。不从姓名或会话猜 owner。
5. **历史结案**：向导发现的每个 `cancelled`、`blocked`、`failed` cleanup 任务变为 `legacy_closed`。审计 operation 为 `legacy_cleanup_close`，reason code 为 `legacy_cleanup_unverified`。pending 与 running cleanup 不结案。
6. **复核**：重新计算恢复门禁并返回 `restart_required=true`。

存在 pending/running cleanup、pending/blocked 账本 intent、不支持或未来 Schema、账本不可用时，向导拒绝完成。这些情况仍需人工处理。

`legacy_closed` 表示“不再阻塞长期记忆”，**不**表示源副本已验证删除。报告保留 `residual_risk` 与备份路径，界面不得把它描述为已验证删除。

**数据库就绪不等于运行进程已重载。** 按提示重启 gateway 或 launcher，然后重新检查 `picoclaw memory recovery-status`。

### 向导后的设置

0.7.26 的设置修复阻止只读字段 `available_channels` 被回传，保存设置不再报 `json: unknown field "available_channels"`。保存后仍需 `/reload` 或重启，因为 `gateway.hot_reload` 默认关闭。

## 发送点外发门禁

读取记忆不等于允许发送。`memory.allowed_chat_recipients` 非空时，每次真实 Provider 调用都必须匹配列表中的 `provider` 或 `provider/model`（不区分大小写），覆盖：

- 主调用；
- fallback Provider；
- 重试；
- 流式调用；
- `/btw` 旁路问题；
- 子代理循环；
- legacy 与 Seahorse 后台摘要。

不匹配返回不可重试的 `memory egress denied`。PicoClaw 不会静默切换 Provider 或复用旧上下文。

空列表是兼容模式，不是严格默认拒绝。该列表也不等同于数据库处理授权或 endpoint 级授权。`budget_tokens=0` 不是可靠的关闭记忆方式：上下文装配会回退到默认预算，而当前 egress 检查以正预算为条件。请使用显式启用与权限控制。

## Owner API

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
POST   /api/memory/compact
POST   /api/memory/repair/preview
POST   /api/memory/repair/apply
GET    /api/memory/upgrade/preview
POST   /api/memory/upgrade/apply
GET    /api/memory/migration/status
POST   /api/memory/migration/apply
GET    /api/memory/ops
GET    /api/memory/capsule/{id}
POST   /api/memory/import          # 410: 仅 CLI
GET    /api/memory/export
GET    /api/memory/stats
GET    /api/memory/recovery
POST   /api/memory/origins/{id}/unavailable
POST   /api/memory/jobs/{id}/requeue
```

完整契约见源码仓库的 `docs/reference/memory-v4.openapi.yaml`。

## 运维检查清单

升级前：

1. 停止 gateway 与 launcher。
2. 成对备份 `memory.db` 与 `forget-ledger.db`。
3. 运行 `picoclaw memory recovery-status`。
4. 报告 v3 时运行 `picoclaw memory migrate` 或使用 dashboard 迁移。
5. 仍有 domain 或历史 cleanup 阻塞时运行一次性升级向导。
6. 重启 gateway 并重新检查 `recovery-status`。
7. 运行 `picoclaw memory cleanup`，在声称完成前检查回执。
