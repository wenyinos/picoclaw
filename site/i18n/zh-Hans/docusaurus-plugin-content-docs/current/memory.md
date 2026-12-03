---
id: memory
title: 长期记忆
sidebar_label: 概览
slug: /memory
---

# 长期记忆

PicoClaw 把长期事实保存在本地 SQLite 数据库，而不是自由格式的 `MEMORY.md`。数据库是唯一运行时来源。`MEMORY.md` 只是 `picoclaw memory render` 生成的可选导出，PicoClaw 运行时从不读取它，包括 `memory.enabled` 为 `false` 时。

当前 Schema 为 **v4**。0.7.25、0.7.26、0.8.0、0.8.10 与 0.8.11 不改变主库 Schema，只给独立遗忘账本增加表。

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
    "episodic_retention_days": 365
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
| `private_channel_exclusions` | `[]` | 默认所有渠道可读 `audience=private` 记忆；列出要排除的渠道。 |
| `inject_fictional` | `false` | 角色扮演记忆是否可进入真实对话。 |
| `episodic_retention_days` | `365` | episodic 条目的保留天数。`0` 表示保留。 |
| `ledger_path` | `memory/forget-ledger.db` | 独立遗忘账本路径。 |
| `allowed_chat_recipients` | `[]` | 非空时，每次真实 Provider 调用都必须匹配 `provider` 或 `provider/model`。空列表是兼容模式，不是严格默认拒绝。 |

已废弃的 `private_channels` 仍会被接受以保证旧配置可加载，但值会被忽略。请使用 `private_channel_exclusions`。

若干 V4 策略开关存在于配置结构，但 0.8.11 运行时大多不读取：`summary_enabled`、`llm_extraction_enabled`、`semantic_retrieval_enabled`、`proactive_recall_enabled`、`proactive_daily_limit`（默认 `1`）、`proactive_topic_cooldown_days`（默认 `7`）与 `allow_tool_forwarding`。`sensitivity_capture` 默认 `explicit_only`。缺失字段保持安全默认值；旧配置不会静默开启外发。自动抽取与摘要使用本地规则；`extract_model` 不参与规则抽取。外部 LLM 抽取、Embedding 与向量检索在 0.8.11 未接线。上述开关中只有 `allowed_chat_recipients` 会被生产代码强制执行。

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

1. **Anchor** —— `facet`、`predicate`、`subject` 或首行 `【...】` 标题的精确/包含匹配。
2. **FTS5** —— 三个及以上字符的短语匹配。
3. **LIKE** —— 一两个汉字查询，以及 FTS 命中不足时的回退。
4. **Temporal** —— 相对时间短语转为与 `event_at` 或 `valid_from` / `valid_to` 重叠的区间。
5. **1-Hop** —— 从顶层种子扩展 related、caused、fulfilled、next-scene 边；目标重新检查状态、realm、scope 与受众。

固定块（基础内容 + boundary）正常获得总预算的 50%，基础内容最多占固定块的 70%。Boundary 参与固定块预算，但首条核心规则即使自身超限也会保留；此时固定块可能超出分配，检索预算变为 0。裁剪与溢出通过 `FixedUsage.BoundaryCut`、`OverflowTokens`、`CoreOverflow` 暴露。

## 复核与治理

- 人工复核队列在 `/memory` → Review。不确定的记忆停在 `pending_review`，不注入。
- 治理动作包括 `inspect`、`confirm`、`correct`、`archive`、`restore`、`forget`。正文变更创建新版本并保留旧证据。
- 模型只保留受控白名单：`add`、`search`、`inspect`、非核心 `correct`、legacy capsule、`forget` 预览。确认、归档/恢复、关系更新以及任何 force、pinned、boundary 变更都是 owner-only。
- 密码、验证码、API Key、私钥与常见凭证格式在 `Store.Add` 层拒绝，而不是只在一个调用方拒绝。
- 每次 owner 写入记录宿主 actor、request ID、reason code 与 policy revision。模型提供的 `force` 或 `confirmed` 标志不构成批准。

## 控制台

Launcher 的 `/memory` 页面提供：

- **总览** —— 条目数、数据库大小、关系状态与待复核数量。
- **数据库迁移** —— Schema 版本、待处理对象、关系数、FTS 行数与 tokenizer、一键备份与迁移。
- **记忆库** —— 服务端分页、搜索、过滤、编辑、归档与恢复。
- **复核** —— 确认真实、标记虚构、标记工作、忽略。
- **关系与人设** —— 称呼、阶段、纪念日、边界与人设版本。
- **设置** —— 预算、自动抽取、私密渠道排除与保留策略。
- **数据库修复** —— 预览与批量重分类，以及 0.7.26 一次性升级向导。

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

0.8.11 未接线完整持久化 `MemoryUseManifest`、临时无记忆会话、外部 LLM 抽取、Embedding/向量检索、MMR、主动投递调度、完整多域 relationship，以及长文档分块与时间抽取。部分未来 V4 能力已有配置字段，但字段存在不代表能力已接通。

长期记忆本身不是安全边界：同 UID 且可访问文件系统的进程可以绕过应用层。宿主隔离与可信批准必须独立于 prompt 层控制。
