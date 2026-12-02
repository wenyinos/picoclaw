---
id: index
title: 提供商概览
sidebar_label: 概览
---

# 提供商

PicoClaw 通过 `model_list` 支持 42 个模型 Provider ID。日常配置优先使用 launcher 的 Web UI，也可以直接编辑 `config.json`。

![Web UI 模型配置](/img/providers/webuimodel.png)

## 模型条目

```json
{
  "model_list": [
    {
      "model_name": "my-model",
      "provider": "openai",
      "model": "gpt-5.4",
      "api_keys": ["sk-..."]
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "my-model"
    }
  }
}
```

- `model_name` 是 Agent 引用的别名。
- `model` 已带已知 Provider 前缀（如 `openai/gpt-5.4`）时，`provider` 可省略；新配置建议显式填写 `provider`。
- `api_keys` 接受一个或多个 key。多 key 可以先在同模型内 failover。
- 只有非默认端点时才需要 `api_base`。
- `agents.defaults.model_name` 指定默认模型；跨模型 fallback 使用 `agents.defaults.model_fallbacks`。旧的 `agents.defaults.model` 对象已在配置 schema 版本 3 中移除。

完整字段与 `.security.yml` 凭证规则见[模型配置](../configuration/model-list.md)。

## 支持的 Provider ID

| ID | Provider | 默认 API Base |
| --- | --- | --- |
| `openai` | OpenAI | `https://api.openai.com/v1` |
| `anthropic` | Anthropic | `https://api.anthropic.com/v1` |
| `anthropic-messages` | Anthropic Messages | `https://api.anthropic.com/v1` |
| `gemini` | Google Gemini | `https://generativelanguage.googleapis.com/v1beta` |
| `deepseek` | DeepSeek | `https://api.deepseek.com/v1` |
| `openrouter` | OpenRouter | `https://openrouter.ai/api/v1` |
| `qwen-portal` | Qwen | `https://dashscope.aliyuncs.com/compatible-mode/v1` |
| `qwen-intl` | Qwen International | `https://dashscope-intl.aliyuncs.com/compatible-mode/v1` |
| `qwen-us` | Qwen US | `https://dashscope-us.aliyuncs.com/compatible-mode/v1` |
| `moonshot` | Moonshot | `https://api.moonshot.cn/v1` |
| `volcengine` | Volcengine | `https://ark.cn-beijing.volces.com/api/v3` |
| `zhipu` | Zhipu AI | `https://open.bigmodel.cn/api/paas/v4` |
| `zai` | Z.ai | `https://api.z.ai/api/coding/paas/v4` |
| `alibaba-coding` | Alibaba Coding Plan | `https://coding-intl.dashscope.aliyuncs.com/v1` |
| `alibaba-coding-anthropic` | Alibaba Coding Plan (Anthropic) | `https://coding-intl.dashscope.aliyuncs.com/apps/anthropic` |
| `groq` | Groq | `https://api.groq.com/openai/v1` |
| `mistral` | Mistral AI | `https://api.mistral.ai/v1` |
| `nvidia` | NVIDIA | `https://integrate.api.nvidia.com/v1` |
| `cerebras` | Cerebras | `https://api.cerebras.ai/v1` |
| `siliconflow` | SiliconFlow | `https://api.siliconflow.cn/v1` |
| `minimax` | MiniMax | `https://api.minimaxi.com/v1` |
| `longcat` | LongCat | `https://api.longcat.chat/openai` |
| `modelscope` | ModelScope | `https://api-inference.modelscope.cn/v1` |
| `mimo` | Xiaomi MiMo | `https://api.xiaomimimo.com/v1` |
| `avian` | Avian | `https://api.avian.io/v1` |
| `novita` | Novita AI | `https://api.novita.ai/openai` |
| `nearai` | NEAR AI Cloud | `https://cloud-api.near.ai/v1` |
| `shengsuanyun` | ShengsuanYun | `https://router.shengsuanyun.com/api/v1` |
| `vivgrid` | Vivgrid | `https://api.vivgrid.com/v1` |
| `venice` | Venice AI | `https://api.venice.ai/api/v1` |
| `elevenlabs` | ElevenLabs ASR | `https://api.elevenlabs.io` |
| `azure` | Azure OpenAI | 配置 `api_base` |
| `bedrock` | AWS Bedrock | AWS 配置 |
| `antigravity` | Google Code Assist | OAuth |
| `github-copilot` | GitHub Copilot | 本地 bridge |
| `claude-cli` | Claude CLI | 本地 CLI 登录 |
| `codex-cli` | Codex CLI | 本地 CLI 登录 |
| `ollama` | Ollama | `http://localhost:11434/v1` |
| `vllm` | vLLM | `http://localhost:8000/v1` |
| `lmstudio` | LM Studio | `http://localhost:1234/v1` |
| `litellm` | LiteLLM | `http://localhost:4000/v1` |
| `gpt4free` | GPT4Free | `http://localhost:1337/v1` |

`model` 前缀也接受 Provider 别名，例如 `google/...`、`claude/...`、`glm/...`、
`qwen/...`、`z.ai/...`、`copilot/...`、`codexcli/...`。`provider` 字段建议使用上表的规范 ID。

## 模型 failover

PicoClaw 对 HTTP 429、配额/限流错误和超时等可重试失败会尝试下一个候选，并按候选记录冷却时间。

```json
{
  "model_list": [
    {
      "model_name": "qwen-main",
      "provider": "qwen-portal",
      "model": "qwen3.6-plus",
      "api_keys": ["sk-main"]
    },
    {
      "model_name": "deepseek-backup",
      "provider": "deepseek",
      "model": "deepseek-v4-flash",
      "api_keys": ["sk-backup-1"]
    },
    {
      "model_name": "gemini-backup",
      "provider": "gemini",
      "model": "gemini-3-flash-preview",
      "api_keys": ["sk-backup-2"]
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "qwen-main",
      "model_fallbacks": ["deepseek-backup", "gemini-backup"]
    }
  }
}
```

同一模型的 `api_keys` 配置多个 key 时，可以先在同模型的多个 key 之间 failover，再切换到其他模型。

## Z.AI Coding Plan

`zai` 与 `zhipu` 是独立 Provider，拥有各自的默认端点和计费：

```json
{
  "model_name": "glm-coding",
  "provider": "zai",
  "model": "glm-4.7",
  "api_keys": ["your-z.ai-key"]
}
```

如果标准智谱端点返回 429（余额不足），Z.AI Coding Plan 端点可能有可用余额，因为计费相互独立。

## 记忆外发与 Provider

读取记忆不等于允许外发。`memory.allowed_chat_recipients` 非空时，每次真实 Provider 调用都必须匹配列表中的 `provider` 或 `provider/model`（不区分大小写），包括主调用、fallback、重试、流式、`/btw`、子代理和后台摘要。拒绝会返回不可重试的 `memory egress denied`，并终止 fallback 链。空列表是兼容模式，不是严格默认拒绝。

## 语音与转写

`voice.model_name` 可以复用支持音频输入的多模态模型做语音转写。未配置时，如果有 Groq API Key，会回退到 Groq Whisper。`elevenlabs` 是 ASR 专用 Provider 条目，不能作为 gateway 默认模型。

```json
{
  "voice": {
    "model_name": "voice-gemini",
    "echo_transcription": false
  }
}
```

## 本地模型选择

本地模型效果取决于具体模型、量化方式和运行时，没有通用参数量门槛。用于 Agent 前先检查上下文窗口与工具调用行为。Ollama、vLLM、LM Studio 与 LiteLLM 都通过各自的本地 OpenAI 兼容端点接入。

## 特殊 Provider

- **[Antigravity](./antigravity.md)** —— Google Code Assist，使用 OAuth 而不是 API Key。
- **[Antigravity 用量](./antigravity-usage.md)** —— 配额与用量查询。
- **Groq** —— 同时提供 Whisper 语音转写。
- **ElevenLabs** —— 用于 `voice.model_name` 的 ASR 专用条目。
