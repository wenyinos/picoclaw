---
id: getting-started
title: 快速开始
---

# 快速开始

2 分钟内启动 PicoClaw。

:::tip 提醒
请先获取并确保您的 API Key 可用。支持的模型列表请见 [Model 配置](./configuration/model-list.md)。网络搜索是**可选的**，可获取免费的 [Tavily API](https://tavily.com)（每月 1000 次免费查询），或使用需要 API Key 的 SerpAPI。
:::

## 使用 WebUI（`picoclaw-launcher`）进行配置

对大多数用户，推荐通过 **Launcher WebUI** 完成配置，而不是先手动改配置文件。

1. 直接启动 WebUI 启动器（无需预初始化），可用命令行：

```bash
picoclaw-launcher
```

或双击 `picoclaw-launcher`（Windows 为 `picoclaw-launcher.exe`）。

<div style={{textAlign: 'center'}}>
  <img src="/img/launcher.png" alt="picoclaw-launcher 图标" width="120" />
</div>

>`picoclaw onboard` 已停止维护，正在逐步淘汰，建议优先使用 `picoclaw-launcher`。

2. 打开 `http://localhost:18800`。首次启动时先用 `~/.picoclaw/launcher-setup-token`
   中的一次性令牌（或环境变量 `PICOCLAW_LAUNCHER_SETUP_TOKEN`）完成 `/launcher-setup`，然后在界面内完成：
- 至少添加一个模型并设为默认模型
- 配置网络搜索（当前需通过配置文件，见 [网络搜索配置](./configuration/web-search-setup.md) ）
- 打开 `/memory` 检查长期记忆状态
- 在 Launcher 中启动 Gateway

Launcher 默认只监听回环地址。远程访问必须显式绑定 `-public`/`-host` 或
`PICOCLAW_LAUNCHER_HOST`，并配合自己的 TLS/访问层；见[认证](./configuration/token_authentication.md#launcher-控制台密码)。

![WebUI](/img/picoclaw-launcher.png)

- 更多模型字段与完整配置文件见 [Model 配置](./configuration/model-list.md#配置文件))。

配置完成后就可以使用PicoClaw了。
![WebUI](/img/Hello.png)

## 启用网络搜索
如果不启用网络搜索，很多真实场景（查最新信息、找链接、事实核验）会明显受限。
建议在首次配置时至少启用一个搜索引擎。

可以在 launcher 的 Web Search 设置中配置搜索，也可以直接编辑 `config.json` 与 `.security.yml`。完整说明见 [网络搜索配置](./configuration/web-search-setup.md)。

## CLI 命令参考

CLI 命令与 `picoclaw-launcher` 参数详见 [CLI 命令与参数](./configuration/cli-parameters.md)。

## 定时任务

PicoClaw 通过 `cron` 工具支持提醒和周期性任务：

- **一次性提醒**："10 分钟后提醒我"
- **周期性任务**："每 2 小时提醒我"
- **Cron 表达式**："每天早上 9 点提醒我"

任务存储在 `~/.picoclaw/workspace/cron/` 目录下，自动处理。

## 故障排查

### 网络搜索显示“API 配置问题”

如果还没有配置搜索 API Key，这是正常现象。

启用网络搜索：

1. **方式一（推荐）**：获取免费的 [Tavily API Key](https://tavily.com)（每月 1000 次查询）。
2. **方式二**：配置 [SerpAPI](https://serpapi.com/)，同时支持 Google 网页与图片搜索。
3. **方式三（付费）**：DeepSeek 搜索使用 DeepSeek API Key，按成功请求计费。

### 内容过滤错误

某些提供商（如智谱）有内容过滤，请尝试更换表达方式或使用其他模型。

### Telegram 机器人提示 “Conflict: terminated by other getUpdates”

同一时间只能运行一个 `picoclaw gateway` 实例，请停止其他实例。

## API Key 对比

| 服务 | 免费额度 | 用途 |
| --- | --- | --- |
| **OpenRouter** | 每月 20 万 token | 多模型聚合（Claude、GPT-5 等） |
| **火山引擎 CodingPlan** | 9.9 元首月 | 适合国内用户，多种 SOTA 模型（豆包、DeepSeek 等） |
| **智谱 AI** | 每月 20 万 token | 适合国内用户 |
| [**Tavily**](https://tavily.com) | 每月 1000 次查询 | AI Agent 优化搜索 |
| [**DeepSeek 搜索**](https://api-docs.deepseek.com/zh-cn/guides/search/) | 按成功请求计费 | 高质量排序结果 |
| **Groq** | 提供免费层级 | 极速推理（Llama、Mixtral） |
| **Cerebras** | 提供免费层级 | 极速推理（Llama、Qwen） |
