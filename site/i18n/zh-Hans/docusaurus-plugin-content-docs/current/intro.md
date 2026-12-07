---
id: intro
title: 简介
sidebar_label: 简介
slug: /
---

# PicoClaw：会记住事情的私人 AI 助手

PicoClaw 是用 Go 编写的自托管私人 AI 助手。它可以运行在笔记本、家庭服务器或小板上，接入你常用的聊天应用，执行工具，并维护一个属于你的 workspace。

本站文档对应 **`wenyinos/picoclaw` fork** 的 **0.9.21** 版本。上游项目为 [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)。

## 这个分支的重点

0.7 系列把记忆 V4 基础变成受治理、故障关闭的记忆系统：

| 领域 | 能力 |
| --- | --- |
| 🧠 **长期记忆** | SQLite 是唯一运行时来源。Schema v4 提供归属域、复核队列和版本化人设。 |
| 🔐 **遗忘** | 删除前先把义务写入独立 HMAC 账本；备份/恢复与重放都是显式操作。 |
| 🛡️ **外发控制** | 每次真实 Provider 调用（主调用、fallback、重试、流式、`/btw`、子代理、摘要）都可按 `allowed_chat_recipients` 检查。 |
| 🚦 **恢复门禁** | 未决 intent 或未完成清理会让记忆故障关闭，而不是返回旧状态。 |
| 🧾 **清理回执** | JSONL 与 Seahorse 清理按 locator 报告结果；缺回执不视为成功。 |
| 🖥️ **陪伴控制台** | `/memory` 提供总览、搜索、复核、关系/人设编辑、设置、迁移、修复以及 0.7.26 升级向导。 |
| 📦 **可迁移 workspace** | 相对路径、成对迁移 `memory.db` + `forget-ledger.db`，不写入机器相关绝对路径。 |

## 0.9.21 新特性

- **Agent 全局温度** —— 后台配置页新增 `agents.defaults.temperature`（0–2，留空使用 Provider 默认值），作用于所有 agent 模型调用。
- **`memory` search 的 `limit`** —— 工具现支持 `limit`（1–50，默认 20，越界钳制），不再拒绝模型传入的分页参数。

## 0.9.20 保留能力

- **QQ 稳定重连** —— GoQQBot v0.3.0 传输层负责 access-token 刷新与 WebSocket 重连；部署验证的 10 小时窗口内 4004/9005 错误为零。

## 0.9.16 保留能力

- **memory 工具语义检索** —— 工具 `search` 装配查询向量并与提示词检索共享 LRU 缓存，失败退回词面通道。
- **persona 按域隔离** —— `personas.domain_id`（required 修复列，需显式迁移）让每个记忆域保有独立 active persona，并回退 legacy 全局默认。

## 0.9.15 保留能力

- **模型记忆抽取（可选）** —— `llm_extraction_enabled` + `extract_model`：由模型生成结构化记忆候选，失败自动降级规则抽取。候选沿用受治理写入路径：层白名单、分数裁剪、按需进入审核队列，并在 `sources` 记录 `extraction_model`/`prompt_version` 溯源。
- **主动联系（可选）** —— `proactive_recall_enabled`：承诺到期、计划记忆、抽取标记的语气问候与静默问候（`proactive_silence_hours`，默认 72 小时）四类触发器；每轮 heartbeat 最多一条，共享每日上限与话题冷却，群聊/公开渠道跳过，投递状态 fail-closed。
- **语义检索（可选）** —— `semantic_retrieval_enabled` + `embedding_model`：新增第六检索通道，对本地向量（`entry_embeddings`）做余弦召回；SQL 权限过滤、内容哈希新鲜度、模型隔离与查询向量 LRU 缓存，失败自动退回词面通道。旧 v4 库需执行可选 `picoclaw memory migrate`（记忆设置页也提供内联按钮）。
- **记忆域（可选）** —— `domain_routes` 把渠道（可指定单个会话）映射到记忆域，让不同关系各自保有独立记忆；未映射会话留在隔离的 legacy 域。persona 仍按聊天绑定。
- **保留能力**：0.9.6 的知乎搜索与 workspace/memory 文件策略、0.9.5 的私聊执行策略与严格 bwrap 隔离、0.9.0 的 Go 1.27.4 运行时、API Key 认证、QQ 路由、`/cron` 页面、V4 记忆、语音/Telegram 投递与统一搜索继续可用。

0.7.26 的一次性数据库修复向导仍然可用。历史版本变更见[更新日志](./changelog.md)。

## 核心能力

- **聊天通道** —— Telegram、Discord、Slack、飞书/Lark、企业微信、微信、QQ、钉钉、LINE、IRC、MQTT、VK、DeltaChat、WhatsApp（bridge 或原生）以及 Pico WebSocket UI。
- **模型 Provider** —— 40 个 Provider ID，支持 OpenAI 兼容端点、Anthropic、Gemini、Bedrock、Azure、本地运行时与 fallback 链。
- **工具** —— 文件、Shell、网页搜索/抓取、消息、媒体、MCP、Skills、Cron、Heartbeat、Hooks 与异步子代理。
- **语音** —— MiMo 与 Qwen-Audio-TTS Provider、基于意图的语音回复、自定义/自动来源、MP3 输出、渠道级手动开启和音频缓存自动清理。
- **入口** —— CLI（`onboard`、`agent`、`gateway`）、桌面 launcher、Docker 与 Android/Termux。

## 从这里开始

- [快速开始](./getting-started.md) —— 安装并运行 PicoClaw。
- [长期记忆](/docs/memory) —— 记忆模型与配置。
- [记忆运维](/docs/memory-operations) —— 遗忘、恢复与 0.7.26 升级向导。
- [Schema v4 与迁移](/docs/memory-schema-v4) —— 显式数据库迁移。
- [聊天通道](./channels/index.md) —— 接入聊天应用。
- [Provider](./providers/index.md) —— 配置模型。

## 项目链接

- GitHub：[`wenyinos/picoclaw`](https://github.com/wenyinos/picoclaw)
- Issues：[`wenyinos/picoclaw/issues`](https://github.com/wenyinos/picoclaw/issues)
- 上游：[`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)

记忆系统会在本地保存个人数据。请保护 workspace 与备份，不要把 launcher 暴露到不可信网络。
