---
id: openai-api
title: OpenAI API
---

# OpenAI API Configuration Guide

## Overview

**OpenAI API** is a general-purpose AI interface provided by OpenAI, supporting text generation, conversations, code generation, and more. It offers a highly unified interface specification and is widely supported.

OpenAI provides multiple model series for different performance and cost scenarios:

## Supported Models

| Model | Features | Use Cases |
|-------|----------|-----------|
| gpt-5.5 | Flagship reasoning and coding | Complex tasks, long-running work |
| gpt-5.4 | Balanced quality and cost | Daily conversations, multimodal tasks |
| gpt-5.4-mini | Fast, low cost | High concurrency, classification, extraction |

## Getting API Key

### Step 1: Visit OpenAI Platform

Go to [OpenAI Platform](https://platform.openai.com/) and log in to your account.

### Step 2: Generate API Key

1. Navigate to **Dashboard → API Keys**
2. Click **"Create new secret key"**
3. **Copy and save** your API Key

> ⚠️ **Note**: The API Key is only shown once. Keep it secure and do not share it with others.

![API Keys Page](/img/providers/openaiapi.png)

![Create New API Key](/img/providers/openaiapi1.png)

## Configuring PicoClaw

### Option 1: Using WebUI (Recommended)

PicoClaw provides a WebUI interface where you can easily configure models without manually editing configuration files.

Edit preset settings, or click the **"Add Model"** button in the top right corner:

![Add Model](/img/providers/webuimodel.png)

| Field | Value |
|-------|-------|
| Model Alias | Custom name, e.g., `gpt-5.4` |
| Model Identifier | `gpt-5.4` with provider `openai` (or `openai/gpt-5.4`) |
| API Key | OpenAI API Key (`sk-xxxxx`) |
| API Base URL | Leave empty (default: `https://api.openai.com/v1`) |

### Option 2: Edit Configuration File

Add OpenAI models in `config.json` (schema v3 keeps model structure in config but stores credentials separately):

```json
{
  "model_list": [
    {
      "model_name": "gpt-5.4-mini",
      "provider": "openai",
      "model": "gpt-5.4-mini"
    },
    {
      "model_name": "gpt-5.4",
      "provider": "openai",
      "model": "gpt-5.4"
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "gpt-5.4-mini"
    }
  }
}
```

Store API keys in `~/.picoclaw/.security.yml`:

```yaml
model_list:
  gpt-5.4-mini:
    api_keys:
      - "YOUR_OPENAI_API_KEY_HERE"
  gpt-5.4:
    api_keys:
      - "YOUR_OPENAI_API_KEY_HERE"
```

For production, keep keys in `~/.picoclaw/.security.yml` and keep `config.json` focused on model structure.

## Notes

### Billing

OpenAI uses a **Pay-as-you-go** model, charging based on actual token usage.

### Rate Limits

Different account tiers and models have different rate limits:

- **RPM** (Requests Per Minute): Number of requests per minute
- **TPM** (Tokens Per Minute): Number of tokens per minute

When exceeding limits, you will receive a `429 Too Many Requests` error.

---

## Common Issues

### max_tokens Error

```
Invalid max_tokens value
```

**Cause**: Exceeds model limit

**Solution**: Reduce the `max_tokens` parameter value (e.g., 1024 or 2048)

### 429 Rate Limit Error

**Solutions**:

- Reduce request frequency
- Upgrade your OpenAI account tier
- Enable request rate limiting in PicoClaw

### Cannot Connect to API

**Check the following**:

- Is `base_url` correct? (Default: `https://api.openai.com/v1`)
- Do you need a proxy? (For users in China mainland)
- Is DNS resolution working properly?
- Network connectivity
