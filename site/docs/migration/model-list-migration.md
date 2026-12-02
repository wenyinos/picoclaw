---
id: model-list-migration
title: "Migration: providers → model_list"
---

# Migration: `providers` → `model_list`

PicoClaw 0.7.30 uses **config schema version 3**. This page covers both the legacy
`providers` → `model_list` change and the schema v2 → v3 changes that affect models.

## Current schema changes

| Schema | Change |
| --- | --- |
| v1 → v2 | `providers` removed; `model_list` becomes the active format |
| v2 → v3 | Top-level `bindings` removed; `channels` renamed to `channel_list`; channel-specific fields nested under `settings`; `agents.defaults.model` replaced by `model_name` and `model_fallbacks` |

Existing configs are migrated when loaded. New configs should contain
`"version": 3` at the top level.

## Before: legacy `providers`

```json
{
  "providers": {
    "openai": {
      "api_key": "sk-your-openai-key",
      "api_base": "https://api.openai.com/v1"
    },
    "anthropic": {
      "api_key": "sk-ant-your-key"
    }
  },
  "agents": {
    "defaults": {
      "provider": "openai",
      "model": "gpt-5.4"
    }
  }
}
```

## After: `model_list`

```json
{
  "version": 3,
  "model_list": [
    {
      "model_name": "gpt",
      "provider": "openai",
      "model": "gpt-5.4",
      "api_keys": ["sk-your-openai-key"]
    },
    {
      "model_name": "claude",
      "provider": "anthropic",
      "model": "claude-sonnet-4-6",
      "api_keys": ["sk-ant-your-key"]
    }
  ],
  "agents": {
    "defaults": {
      "model_name": "gpt"
    }
  }
}
```

## Provider and model resolution

Preferred format:

```json
{
  "provider": "openai",
  "model": "gpt-5.4"
}
```

Legacy compatibility format:

```json
{
  "model": "openai/gpt-5.4"
}
```

Resolution rules:

1. If `provider` is set, PicoClaw sends `model` unchanged.
2. If `provider` is omitted, the first `/` segment is treated as the provider and the
   rest as the runtime model ID.
3. An unknown prefix is treated as part of the model ID and falls back to the default
   provider.

| Config | Provider | Model sent upstream |
| --- | --- | --- |
| `"provider": "openai", "model": "gpt-5.4"` | `openai` | `gpt-5.4` |
| `"model": "openai/gpt-5.4"` | `openai` | `gpt-5.4` |
| `"provider": "openrouter", "model": "google/gemini-3.1-pro-preview"` | `openrouter` | `google/gemini-3.1-pro-preview` |
| `"model": "openrouter/google/gemini-3.1-pro-preview"` | `openrouter` | `google/gemini-3.1-pro-preview` |

## Model fields

| Field | Required | Description |
| --- | --- | --- |
| `model_name` | Yes | Alias used by agents |
| `provider` | No | Provider ID; when set, `model` is sent unchanged |
| `model` | Yes | Native model ID, or legacy `provider/model` when `provider` is omitted |
| `api_base` | No | Override the provider's default endpoint |
| `api_keys` | No | One or more API keys |
| `enabled` | No | Whether the entry is active |
| `proxy` | No | HTTP proxy URL |
| `auth_method` | No | `oauth` or `token` for special providers |
| `connect_mode` | No | `stdio` or `grpc` for CLI providers |
| `rpm` | No | Requests-per-minute limit |
| `request_timeout` | No | Request timeout in seconds |
| `fallbacks` | No | Per-model fallback aliases |

A singular `api_key` is **not valid** in schema v3 and fails strict unknown-field
validation. Use `api_keys`, and prefer `.security.yml` for real credentials.

## Load balancing

Multiple keys on one model:

```json
{
  "model_name": "gpt",
  "provider": "openai",
  "model": "gpt-5.4",
  "api_keys": ["sk-key1", "sk-key2", "sk-key3"]
}
```

Or multiple entries for the same model behind different endpoints, then reference them
from `agents.defaults.model_fallbacks`:

```json
{
  "model_name": "gpt-a",
  "provider": "openai",
  "model": "gpt-5.4",
  "api_base": "https://api1.example.com/v1",
  "api_keys": ["sk-key1"]
}
```

```json
{
  "model_name": "gpt-b",
  "provider": "openai",
  "model": "gpt-5.4",
  "api_base": "https://api2.example.com/v1",
  "api_keys": ["sk-key2"]
}
```

```json
{
  "agents": {
    "defaults": {
      "model_name": "gpt-a",
      "model_fallbacks": ["gpt-b"]
    }
  }
}
```

## Migration checklist

1. Stop the gateway.
2. Back up `config.json` and `.security.yml`.
3. Start 0.7.30 once and let the loader migrate the file.
4. Confirm `"version": 3` and `channel_list` in the saved config.
5. Replace any remaining `agents.defaults.model` object with `model_name` and
   `model_fallbacks`.
6. Remove any singular `api_key` from `model_list`; move credentials to `api_keys` or
   `.security.yml`.
7. Restart the gateway and check `picoclaw status`.
