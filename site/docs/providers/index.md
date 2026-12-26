---
id: index
title: Providers Overview
sidebar_label: Overview
---

# Providers

PicoClaw supports 40 model provider IDs through `model_list`. Use the Web UI in the
launcher for the shortest setup path, or edit `config.json` directly.

![Web UI Model Setup](/img/providers/webuimodel.png)

## 1.3.5 Updates

- **Anthropic native streaming & prompt caching** — native streaming support and prompt-cache usage tracking for Anthropic models.
- **Gemini cache token usage** — cached token counts are reported in usage records.
- **Persistent streaming cooldowns** — provider streaming cooldown state persists across turns and feeds into the standalone token usage ledger.

## Model entries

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

- `model_name` is the alias used by agents.
- `provider` is optional when `model` already carries a known provider prefix such as
  `openai/gpt-5.4`. Prefer the explicit `provider` field for new configs.
- `api_keys` accepts one or more keys. Multiple keys can fail over before a different
  model is tried.
- `api_base` is only needed for a non-default endpoint.
- `agents.defaults.model_name` selects the default model. Use
  `agents.defaults.model_fallbacks` for a cross-model fallback chain. The old
  `agents.defaults.model` object was removed in config schema version 3.

See [Model Configuration](../configuration/model-list.md) for all fields and
`.security.yml` credential handling.

## Supported provider IDs

| ID | Provider | Default API base |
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
| `azure` | Azure OpenAI | Configure `api_base` |
| `bedrock` | AWS Bedrock | AWS configuration |
| `claude-cli` | Claude CLI | Local CLI auth |
| `codex-cli` | Codex CLI | Local CLI auth |
| `ollama` | Ollama | `http://localhost:11434/v1` |
| `vllm` | vLLM | `http://localhost:8000/v1` |
| `lmstudio` | LM Studio | `http://localhost:1234/v1` |
| `litellm` | LiteLLM | `http://localhost:4000/v1` |
| `gpt4free` | GPT4Free | `http://localhost:1337/v1` |

Provider aliases are accepted in `model` prefixes, for example `google/...`,
`claude/...`, `glm/...`, `qwen/...`, `z.ai/...` and `codexcli/...`.
The canonical ID above is preferred in `provider`.

## Model failover

PicoClaw retries the next candidate for retriable failures such as HTTP 429,
quota/rate-limit errors and timeouts, with per-candidate cooldown tracking.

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

If you use key-level failover for the same model (multiple keys in `api_keys`),
PicoClaw can chain through the additional key-backed candidates before moving to
another model.

## Z.AI Coding Plan

`zai` is a separate provider from `zhipu`, with its own default endpoint and billing:

```json
{
  "model_name": "glm-coding",
  "provider": "zai",
  "model": "glm-4.7",
  "api_keys": ["your-z.ai-key"]
}
```

If the standard Zhipu endpoint returns 429 (insufficient balance), the Z.AI Coding
Plan endpoint may have available balance because billing is separate.

## Memory egress and providers

Reading memory does not grant permission to send it. When
`memory.allowed_chat_recipients` is non-empty, every actual provider call must match a
listed `provider` or `provider/model` (case-insensitive), including primary calls,
fallbacks, retries, streaming, `/btw`, sub-agents and background summaries. A denial
returns the non-retryable `memory egress denied` error and stops the fallback chain.
An empty list is compatibility mode, not strict default-deny.

## Voice and transcription

`voice.model_name` can reuse an existing multimodal provider for audio transcription.
If it is not configured, Groq Whisper remains the fallback when a Groq API key is
available. `elevenlabs` is exposed as an ASR-only provider entry and is not a valid
gateway default model.

```json
{
  "voice": {
    "model_name": "voice-gemini",
    "echo_transcription": false
  }
}
```

## Local model selection

Local model quality varies by task and quantization. There is no universal minimum
size; check the model's context window and tool-calling behavior before using it for
agent workflows. Ollama, vLLM, LM Studio and LiteLLM are reached through their local
OpenAI-compatible endpoints.

## Special providers

- **Groq** — also provides voice transcription (Whisper).
- **ElevenLabs** — ASR-only entry for `voice.model_name`.
