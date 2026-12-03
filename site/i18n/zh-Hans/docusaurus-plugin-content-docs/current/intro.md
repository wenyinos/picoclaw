---
id: intro
title: 简介
sidebar_label: 简介
slug: /
---

# PicoClaw：会记住事情的私人 AI 助手

PicoClaw 是用 Go 编写的自托管私人 AI 助手。它可以运行在笔记本、家庭服务器或小板上，接入你常用的聊天应用，执行工具，并维护一个属于你的 workspace。

本站文档对应 **`wenyinos/picoclaw` fork** 的 **0.8.10** 版本。上游项目为 [`sipeed/picoclaw`](https://github.com/sipeed/picoclaw)。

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

## 0.8.10 新特性

- **按意图语音回复**：“讲个笑话”“唱个歌”等明确请求会调用 `send_tts`；语音就是整条回复，不再重复文字。
- **停止生成**：对话页可发送静默控制帧中止当前回合，不生成 `/stop` 用户消息或停止确认文字。
- **自定义或自动生成**：MiMo 设计模式与 Qwen 风格模式可固定使用后台预设，或根据 `voice_request` 生成一句话；自定义预设优先且不能为空。
- **渠道投递**：QQ 入站语音只使用平台 `asr_refer_text`，缺失时回复“没听清，再说一遍”；微信发送原生 `VoiceItem` MP3。
- **5 语言后台**：Voice 与 Memory 页面支持英文、简体中文、巴西葡萄牙语、孟加拉语和捷克语。

0.8.0 的语音基础仍然保留：全局语音页、独立 MiMo/Qwen-Audio-TTS 档案、渠道级手动开启、QQ MP3 语音条与 TTS 缓存清理。0.7.26 的一次性数据库修复向导仍然可用。历史版本变更见[更新日志](./changelog.md)。

## 核心能力

- **聊天通道** —— Telegram、Discord、Slack、飞书/Lark、企业微信、微信、QQ、钉钉、LINE、Matrix、IRC、MQTT、VK、DeltaChat、WhatsApp（bridge 或原生）以及 Pico WebSocket UI。
- **模型 Provider** —— 42 个 Provider ID，支持 OpenAI 兼容端点、Anthropic、Gemini、Bedrock、Azure、OAuth Provider、本地运行时与 fallback 链。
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
