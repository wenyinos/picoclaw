---
id: security-reference
title: .security.yml 配置参考
---

# .security.yml 配置参考

使用 `.security.yml` 存放敏感值，并将结构配置保留在 `config.json`。

对于配置 schema `3`，推荐采用如下分层：

- `config.json`：模型结构、路由、渠道开关、行为配置
- `.security.yml`：API 密钥、Token、Secret

## 与 config.json 的协作方式

PicoClaw 的加载顺序是：

1. `config.json`
2. `.security.yml`（与当前生效的 `config.json` 同目录）
3. 环境变量

因此生效优先级为：

1. 环境变量
2. `.security.yml`
3. `config.json`

`.security.yml` 是覆盖层，不是独立配置：

- 它不会替代 `config.json`
- 它应只存放敏感字段
- 它依赖 `config.json` 里已经定义好的结构（尤其是 `model_list`）

## 文件位置

- 默认配置路径：`~/.picoclaw/config.json`
- 默认安全文件路径：`~/.picoclaw/.security.yml`

若通过 `PICOCLAW_CONFIG` 指定了自定义配置路径，`.security.yml` 也从该配置文件所在目录加载。

示例：

- `PICOCLAW_CONFIG=/etc/picoclaw/production.json`
- 安全文件路径：`/etc/picoclaw/.security.yml`

## .security.yml 顶层区块

注意：`.security.yml` 的部分顶层区块会映射到 `config.json` 的嵌套路径。

| `.security.yml` 顶层区块 | 映射到 `config.json` |
| --- | --- |
| `model_list` | `model_list` |
| `channel_list` | `channel_list` |
| `web` | `tools.web` |
| `skills` | `tools.skills` |

## 模型映射规则

对于 schema v3：

- `config.json` 中的 `model_list[].api_key` 是非法未知字段，会触发严格校验失败
- 请在 `.security.yml` 中使用 `model_list.<name>[:index].api_keys`

`.security.yml` 中的 `model_list` 键支持两种形式：

1. 索引键（精确匹配）：`<model_name>:<index>`
2. 基础键（回退匹配）：`<model_name>`

解析行为：

- 先尝试 `<model_name>:<index>`
- 未命中时再回退到 `<model_name>`

当同一 `model_name` 在 `config.json` 中出现多次时，建议使用索引键分别配置。

### 示例：为负载均衡条目分别配置密钥

```yaml
model_list:
  loadbalanced-gpt-5.4:0:
    api_keys:
      - "sk-key-1"
  loadbalanced-gpt-5.4:1:
    api_keys:
      - "sk-key-2"
```

### 示例：同名模型共享一组密钥

```yaml
model_list:
  loadbalanced-gpt-5.4:
    api_keys:
      - "sk-shared-1"
      - "sk-shared-2"
```

## 支持的敏感字段路径

只有代码中声明了 YAML 标签的字段，才会从 `.security.yml` 读取。

### model_list

| 路径 | 类型 |
| --- | --- |
| `model_list.<model_name_or_model_name:index>.api_keys` | `string[]` |

### channel_list

| 路径 | 类型 |
| --- | --- |
| `channel_list.telegram.token` | `string` |
| `channel_list.feishu.app_secret` | `string` |
| `channel_list.feishu.encrypt_key` | `string` |
| `channel_list.feishu.verification_token` | `string` |
| `channel_list.discord.token` | `string` |
| `channel_list.qq.app_secret` | `string` |
| `channel_list.dingtalk.client_secret` | `string` |
| `channel_list.slack.bot_token` | `string` |
| `channel_list.slack.app_token` | `string` |
| `channel_list.line.channel_secret` | `string` |
| `channel_list.line.channel_access_token` | `string` |
| `channel_list.onebot.access_token` | `string` |
| `channel_list.wecom.secret` | `string` |
| `channel_list.weixin.token` | `string` |
| `channel_list.pico.token` | `string` |
| `channel_list.pico_client.token` | `string` |
| `channel_list.irc.password` | `string` |
| `channel_list.irc.nickserv_password` | `string` |
| `channel_list.irc.sasl_password` | `string` |
| `channel_list.vk.token` | `string` |
| `channel_list.teams_webhook.webhooks.<name>.webhook_url` | `string` |

### web（映射到 `tools.web`）

| 路径 | 类型 |
| --- | --- |
| `web.tavily.api_keys` | `string[]` |
| `web.deepseek_search.api_key` | `string` |
| `web.zhihu_search.access_secret` | `string` |

同一个知乎 Access Secret 也用于知乎内容、知识库与小工具 API（`zhihu_site_search`/`zhihu_hotlist`/`zhihu_zhida`/`zhihu_knowledge`/`zhihu_tools`），没有独立密钥字段。

### skills（映射到 `tools.skills`）

| 路径 | 类型 |
| --- | --- |
| `skills.github.token` | `string` |
| `skills.clawhub.auth_token` | `string` |

## 支持的值格式

敏感值支持与 SecureString 一致的格式：

- 明文：`sk-...`
- 加密值：`enc://...`
- 文件引用：`file://filename.key`

`file://` 路径相对于配置目录解析，且不能越界到配置目录之外。

关于 `enc://` 的使用与密钥管理，请参考[凭证加密](../credential-encryption.md)。

## 推荐的成对示例

### `config.json`

```json
{
  "version": 3,
  "model_list": [
    {
      "model_name": "gpt-5.4",
      "model": "openai/gpt-5.4"
    },
    {
      "model_name": "claude-sonnet-4.6",
      "model": "anthropic/claude-sonnet-4-6"
    }
  ],
  "tools": {
    "web": {
      "tavily": {
        "enabled": true
      }
    },
    "skills": {
      "github": {}
    }
  },
  "channel_list": {
    "telegram": {
      "enabled": true,
      "type": "telegram"
    },
    "wecom": {
      "enabled": true,
      "type": "wecom",
      "settings": {
        "bot_id": "YOUR_BOT_ID"
      }
    }
  }
}
```

### `.security.yml`

```yaml
model_list:
  gpt-5.4:0:
    api_keys:
      - "sk-openai-..."
  claude-sonnet-4.6:0:
    api_keys:
      - "sk-ant-..."

channel_list:
  telegram:
    token: "123456:telegram-token"
  wecom:
    secret: "wecom-secret"

web:
  tavily:
    api_keys:
      - "tvly-..."

skills:
  github:
    token: "ghp-..."
```

## 运维建议

- 将 `.security.yml` 添加到 `.gitignore`
- 限制权限（`chmod 600 ~/.picoclaw/.security.yml`）
- 在 `config.json` 保留可共享结构，在 `.security.yml` 放真实凭证
- Dashboard/API/CLI 写入配置时在独立 `config-write` 命名空间内通过跨进程锁串行化，
  锁目录位于配置文件同目录（默认 `PICOCLAW_HOME/.locks`），运行中 Gateway 的共享数据锁
  不会阻塞保存。`config.json` 与 `.security.yml` 先备份为 `.bak-*` 再通过原子 rename 成对
  发布；第二次发布失败时会恢复旧的配置对，避免元数据与密钥错配。`LoadConfig` 获取共享读锁，
  读者不会看到文件缺失或混合代次。并发编辑或迁移会重试或拒绝，而不是静默覆盖较新的值。
