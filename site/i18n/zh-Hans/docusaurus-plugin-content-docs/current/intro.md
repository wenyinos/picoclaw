---
id: intro
title: 简介
sidebar_label: 简介
slug: /
---

# PicoClaw：会记住事情的私人 AI 助手

PicoClaw 是用 Go 编写的自托管私人 AI 助手。它可以运行在笔记本、家庭服务器或小板上，接入你常用的聊天应用，执行工具，并维护一个属于你的 workspace。

本站文档对应 **`wenyinos/picoclaw` fork** 的 **0.9.0** 版本。上游项目为 [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)。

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

## 0.9.0 新特性

- **Go 1.27.4 运行时**：最低工具链与直接依赖同步升级，保留 `stdjson`/`goolm` 构建标签与纯 Go SQLite 路径。
- **只保留 API Key 认证**：移除 OAuth/Token 登录、凭据页与本地 token 存储；模型、语音和搜索统一使用后台 API Key。
- **渠道精简**：移除 Copilot 与 Matrix 运行时。旧 `matrix` 配置字段仍可加载，`config.json` 不会因严格字段校验失败，但该通道不再注册。
- **QQ 群路由**：发送使用裸 `group_openid`，会话作用域前缀会在发送前归一化；定时任务保存 `chat_type`，`message` 工具不能跨会话改投。
- **QQ `allowed_groups`**：可选的群 OpenID 白名单，覆盖入站消息、互动回调与群内 cron 创建；留空保持允许所有群。
- **定时任务管理页**：`/cron` 可查看、创建、编辑、启停和删除与 CLI、gateway 共用的 `<workspace>/cron/jobs.json`。
- **保留能力**：V4 记忆系统、语音/Telegram 投递、workspace 工具、统一 Tavily/SerpAPI 搜索与五语言后台继续可用。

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
