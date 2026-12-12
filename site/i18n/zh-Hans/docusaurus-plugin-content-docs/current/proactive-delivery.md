---
id: proactive-delivery
title: 主动投递
sidebar_label: 主动投递
---

# 主动投递

通过稳定的 `bot_id + target_id` 发送文本，无需平台 chat ID。默认关闭。

## 启用

```json
{
  "proactive_delivery": {
    "enabled": true,
    "allow_http": true,
    "mirror_user_input": false,
    "deliver_model_answers": false
  }
}
```

修改后请重载或重启 Gateway。

## 目标

在 **工具 → 主动投递** 管理目标。目标包含 `bot_id`、自动生成的 `target_id`、
`channel`、`chat_id`、可选 `chat_type` / `thread_id` 与 `sync_session`。
注册表保存在 `<workspace>/proactive-targets.json`（0600）。

## 发送接口

```bash
curl http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"你好"}'
```

`outcome` 为 `sent`、`failed` 或 `unknown`；`unknown` 不要自动重试。

## 会话同步

1. 开启 `mirror_user_input` / `deliver_model_answers`。
2. 目标勾选 `sync_session`。
3. 在会话中执行 `/delivery bind <bot_id> <target_id>`。

使用 `/delivery unbind` 解除。不要把会话绑定到正在回复该会话的同一聊天。
