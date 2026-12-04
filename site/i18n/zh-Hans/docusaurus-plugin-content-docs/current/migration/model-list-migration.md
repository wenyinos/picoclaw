---
id: model-list-migration
title: 迁移指南：providers → model_list
---

# 迁移指南：`providers` → `model_list`

PicoClaw 0.8.20 使用 **配置 schema 版本 3**。本页同时说明旧的 `providers` →
`model_list` 变更，以及 schema v2 → v3 中影响模型的改动。

## 当前 schema 变更

| Schema | 变更 |
| --- | --- |
| v1 → v2 | 移除 `providers`，`model_list` 成为现行格式 |
| v2 → v3 | 移除顶层 `bindings`；`channels` 改名为 `channel_list`；渠道专属字段移入 `settings`；`agents.defaults.model` 改为 `model_name` 与 `model_fallbacks` |

现有配置会在加载时自动迁移。新配置应在顶层写入 `"version": 3`。

## 迁移前：旧版 `providers`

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

## 迁移后：`model_list`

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

## Provider 与模型解析

推荐写法：

```json
{
  "provider": "openai",
  "model": "gpt-5.4"
}
```

兼容写法：

```json
{
  "model": "openai/gpt-5.4"
}
```

解析规则：

1. 设置了 `provider` 时，`model` 原样发送。
2. 未设置 `provider` 时，`model` 第一个 `/` 之前的部分作为 provider，其余部分作为运行时模型 ID。
3. 未知前缀视为模型 ID 的一部分，回退到默认 provider。

| 配置 | Provider | 发送给上游的模型 |
| --- | --- | --- |
| `"provider": "openai", "model": "gpt-5.4"` | `openai` | `gpt-5.4` |
| `"model": "openai/gpt-5.4"` | `openai` | `gpt-5.4` |
| `"provider": "openrouter", "model": "google/gemini-3.1-pro-preview"` | `openrouter` | `google/gemini-3.1-pro-preview` |
| `"model": "openrouter/google/gemini-3.1-pro-preview"` | `openrouter` | `google/gemini-3.1-pro-preview` |

## 模型字段

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `model_name` | 是 | Agent 使用的别名 |
| `provider` | 否 | Provider ID；设置后 `model` 原样发送 |
| `model` | 是 | 原生模型 ID；省略 `provider` 时为旧的 `provider/model` |
| `api_base` | 否 | 覆盖 Provider 默认端点 |
| `api_keys` | 否 | 一个或多个 API Key |
| `enabled` | 否 | 是否启用该条目 |
| `proxy` | 否 | HTTP 代理地址 |
| `auth_method` | 否 | 特殊 Provider 的 `oauth` 或 `token` |
| `connect_mode` | 否 | CLI Provider 的 `stdio` 或 `grpc` |
| `rpm` | 否 | 每分钟请求上限 |
| `request_timeout` | 否 | 请求超时（秒） |
| `fallbacks` | 否 | 该模型条目自己的 fallback 别名 |

schema v3 中单数 `api_key` **不合法**，会触发严格未知字段校验失败。请使用 `api_keys`，真实凭证优先放入 `.security.yml`。

## 负载均衡

同一个模型配置多个 key：

```json
{
  "model_name": "gpt",
  "provider": "openai",
  "model": "gpt-5.4",
  "api_keys": ["sk-key1", "sk-key2", "sk-key3"]
}
```

也可以为同一模型配置多个端点，再用 `agents.defaults.model_fallbacks` 引用：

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

## 迁移检查清单

1. 停止 gateway。
2. 备份 `config.json` 与 `.security.yml`。
3. 启动一次 0.8.20，让加载器迁移配置文件。
4. 确认保存后的配置包含 `"version": 3` 与 `channel_list`。
5. 把残留的 `agents.defaults.model` 对象改为 `model_name` 与 `model_fallbacks`。
6. 删除 `model_list` 中的单数 `api_key`，把凭证移到 `api_keys` 或 `.security.yml`。
7. 重启 gateway 并运行 `picoclaw status` 检查。
