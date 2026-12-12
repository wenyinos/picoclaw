# 主动投递

主动投递让外部调用方通过稳定的 `bot_id + target_id` 发送文本，无需了解各平台的
chat ID。该能力默认关闭。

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

- `enabled`：创建目标注册表，并把每个运行中的渠道注册为 bot。
- `allow_http`：在 gateway HTTP 服务上开放 `POST /api/proactive/send`。
- `mirror_user_input` / `deliver_model_answers`：开启可选的会话双向同步。

修改后请重载或重启 Gateway。

## 目标

在控制台 **工具 → 主动投递** 中添加、删除和测试目标。目标字段：

| 字段 | 含义 |
| --- | --- |
| `bot_id` | 渠道实例名，例如 `telegram` |
| `target_id` | 稳定别名，形如 `tgt_<hex>`，创建后不变 |
| `channel` | 实际投递使用的渠道实例 |
| `chat_id` | 平台 chat/user/group ID |
| `chat_type` | `direct`、`group` 或 `channel` |
| `thread_id` | 可选的 topic/thread |
| `sync_session` | 是否允许会话同步 |

目标保存在 `<workspace>/proactive-targets.json`（0600）。

## 发送接口

```bash
curl -sS http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"你好","format":"plain"}'
```

Gateway token 位于运行中 Gateway 的 PID 文件 `.picoclaw.pid`。`format` 为
`plain` 或 `markdown`；不支持 Markdown 的渠道会降级为纯文本。响应中的
`outcome` 为 `sent|failed|unknown`；`unknown` 表示平台可能已送达，调用方不得
盲目重试。

控制台还提供 `/api/proactive/targets` 与 `/api/proactive/settings`；测试发送由
控制台转发到运行中的 Gateway。

## 会话双向同步

同步需要同时满足全局开关、目标 `sync_session` 和会话绑定：

```text
/delivery bind <bot_id> <target_id>
```

解除：

```text
/delivery unbind
```

绑定后，用户文本（命令除外）与最终回答会镜像到目标。不要把会话绑定到正在回复
该会话的聊天，否则会重复发送；群聊目标不支持同步。

## 限制

- 失败/重启场景下为至少一次语义；`unknown` 结果不要自动重试。
- 平台权限与配额仍然生效。
- HTTP 接口只在 Gateway 进程提供，不在 Launcher 进程。
