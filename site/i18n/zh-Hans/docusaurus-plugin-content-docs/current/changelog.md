---
id: changelog
title: 更新日志
---

# 更新日志

## 0.8.0 —— 当前稳定版

### 语音合成

- **全局语音页**：独立 MiMo 与 Qwen-Audio-TTS 配置档案，Base URL、模型、音色可编辑，API Key 只写保存，并统一管理音频缓存。
- **MiMo 三种模式**：预置音色、自然语言风格指令、文本音色设计，支持设计文本自动优化。
- **独立 Qwen-Audio-TTS**：原生非流式 `SpeechSynthesizer` Endpoint，公共 `/compatible-mode/v1` Base 固定映射，立即下载并校验 MP3。
- **渠道级授权**：所有渠道默认关闭语音，QQ 也需手动开启；不支持音频的渠道保持禁用。
- **QQ MP3**：纯 Go CBR/VBR 时长解析，不超过 60 秒发送语音条，超长降级文件。
- **缓存清理**：复用 MediaStore TTL，并清理过期未注册的 TTS MP3。

### 工具与搜索

- 新增 DeepSeek 搜索渠道。
- 网页搜索收敛为 Tavily、搜狗与 DeepSeek；旧配置字段保留，保证历史 `config.json` 仍可加载。

### 升级

- 主库 Schema 不变（v4），配置无需迁移（schema v3）。
- 旧 `voice.tts_model_name` 与 `model_list` TTS 配置继续可用。
- 全局和所有渠道默认关闭语音。

## 0.7.30 —— 上一稳定版

### QQ 群聊与单聊

- **群全量消息**：`receive_all_group_messages` 可选开启 `GROUP_MESSAGE_CREATE`，遵循 `group_trigger`，并与 @ 消息共用去重；群路由使用官方 `group_openid` / `member_openid`。
- **消息操作**：群聊/C2C 撤回；支持键盘、引用、Markdown 模板、Ark 与 Embed 的结构化发送。
- **互动**：按钮与快捷菜单的 `INTERACTION_CREATE` 使用 `PUT /interactions/{id}` 回应；消息反馈只写审计。
- **生命周期事件**：可选通知机器人入退群、成员变化、入群申请、好友与 C2C 接收开关；通知不进入记忆抽取。
- **Webhook**：`transport=webhook`，支持 `op=13` 验证、`X-Bot-Appid` 与 Ed25519 签名校验；WebSocket 仍为默认。

### 文档

- 新增中英双语文档站 [wenyinos.github.io/picoclaw](https://wenyinos.github.io/picoclaw/)，移除葡萄牙语。
- 首页与当前版本页面同步更新；Launcher 文档链接指向新站。

### 升级

- 主库 Schema 不变（v4），配置无需迁移（schema v3）；新增 QQ 配置全部可选，默认保持原行为。

## 0.7.26

### 一次性修复向导

- **数据库修复 → 一次性升级向导**，处理 0.7.20 → 0.7.25 常见的 `default_domain_missing`、`entries_without_domain` 与历史 `cancelled_cleanup_jobs`。
- 修改前只读预览 Schema、默认域、孤儿条目、历史清理任务和所有剩余阻塞项。
- 执行前要求 owner 显式确认（`confirm=true`）。
- 强制对 `memory.db` 与 `forget-ledger.db` 执行 `VACUUM INTO` 备份；备份失败即停止。
- 需要时执行 v3 → v4，并只恢复已知的 `legacy_unassigned` 默认域，不猜 owner。
- 把 `cancelled`、`blocked`、`failed` 清理任务结案为 `legacy_closed`，审计 operation 为 `legacy_cleanup_close`，reason code 为 `legacy_cleanup_unverified`。报告保留 `residual_risk`，不宣称副本已验证删除。
- 存在 pending/running cleanup、pending/blocked ledger intent、不支持的 Schema 或账本不可用时拒绝完成。
- 重新计算恢复门禁，并返回 `restart_required=true`。

### 运行时与界面修复

- `/memory` 展示向导步骤、阻塞原因、备份路径、历史结案数量和残余风险，并提示重启 gateway/launcher。
- `runRecoveryPreflight` 不再关闭 `OpenForWorkspace` 返回的进程级缓存 Store，修复预检后 `sql: database is closed`。
- 设置保存不再回传只读字段 `available_channels`，修复 `json: unknown field "available_channels"`。保存后仍需 `/reload` 或重启，因为 `gateway.hot_reload` 默认关闭。
- 新增 `GET /api/memory/upgrade/preview` 与 `POST /api/memory/upgrade/apply`。
- 任务状态新增 `legacy_closed`；恢复状态显示历史结案数，但不把它当作阻塞。

## 0.7.25

- **恢复门禁**：未决 intent、未完成清理、缺默认域或账本不可用时，长期记忆故障关闭；普通聊天可在无记忆状态下运行。
- **账本回执**：按 `backend + locator_key` 记录 `forget_receipts`，状态包括 `removed/verified_absent/unavailable/outcome_unknown`；缺回执或 `removed=0` 不算完成。
- **Replay 门禁**：manifest v2 保存 domain 与 `expected_revision`；blocked、unsupported、unapproved intent 不执行。
- **任务重排**：`memory requeue-job` 为 blocked/failed/cancelled 任务创建 successor，并把旧行标记 `superseded`。
- **Realm 与导入隔离**：群聊/公开会话只接受 `realm=real`；HTTP 导入返回 `410`，CLI 导入默认 private/pending/legacy。
- **来源事件**：入站抽取和 `memory` 工具由宿主生成 `origin_event_id`，保留多个 sources。
- **清理与运行时**：修复 Seahorse race、渠道停止死锁，转义 LIKE，真实赋值 `FixedUsage`，补全 egress 检查。

## 0.7.20

- 强制执行 Correct 墓碑检查；`Update` 不能改正文、生命周期状态或直接提升 pinned。
- 模型治理改为 owner-only，写入 DTO 严格校验，补齐 actor/request/reason 审计。
- Seahorse 会话隔离与逐条消息清理。
- egress 覆盖 `/btw`、摘要与子代理循环。
- 来源根证据与 `LIMIT` 前的 TTL/layer 过滤。

## 0.7.10

- 在 prompt 与工具路径执行 chat-kind 约束。
- `Store.Add` 层拒绝秘密内容。
- 账本备份与 `ledger-verify`。
- 单 Provider egress 修复。
- `Correct`、摘要与清理一致性修复。

## 0.7.4

- 恢复已废弃的 `private_channels` 字段，确保 0.7.2 配置仍可加载，并修复 0.7.3 启动阻塞。

## 0.7.3

- 私密渠道可见性改为排除制：`private_channel_exclusions`。
- 群聊/公开会话跳过自动抽取。

## 0.7.2

- 显式 v3 → v4 迁移；v3 或缺对象的 v4 库故障关闭。
- v1/v2 库必须先用 0.6.x 构建升级。

## 0.7.1

- 为 fallback 与流式调用增加初始 egress 门禁。
- JSONL 遗忘清理与治理 dashboard。

## 0.7.0

- 记忆 Schema v4：归属域、actor binding、处理授权、独立遗忘账本、来源事件、摘要证据、承诺/回忆与持久任务。

更早版本见 [GitHub Releases](https://github.com/wenyinos/picoclaw/releases)。
