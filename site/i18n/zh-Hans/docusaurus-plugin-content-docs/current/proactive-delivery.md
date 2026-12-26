---
id: proactive-delivery
title: 主动投递
sidebar_label: 主动投递
---

# 主动投递

通过稳定的 `bot_id + target_id` 发送文本，无需平台 chat ID。默认关闭。

## 1.3.5 主动关怀

- **勿扰时段（Quiet Hours）**：配置勿扰时段后，活跃窗口外的主动消息会被延后。
- **承诺提议与纪念日扫描**：将待跟进承诺生成为提议，并扫描生日/纪念日触发提醒。
- **多目标私聊主动召回**：主动召回支持投递至多个已配置的私聊目标。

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

修改后 Gateway 重载（或重启）即生效：关闭 `enabled` 后新发送返回 `not-enabled`，`allow_http: false` 拒绝 HTTP 请求，会话镜像停止，无需等待重启。

## 目标

在 **工具 → 主动投递** 管理目标。目标包含 `bot_id`、自动生成的 `target_id`、
`channel`、`chat_id`、可选 `chat_type` / `thread_id` 与 `sync_session`。
注册表保存在 `<workspace>/proactive-targets.json`（0600），带有持久单调递增的
`generation`，写入时使用跨进程锁。

每次查找、发送与列表都会从磁盘刷新注册表，因此 Dashboard 提交的撤销或修改会立即对运行中的 Gateway 生效。旧实例不能覆盖较新的编辑或复活已删除目标；缺失或已撤销目标故障关闭（`unknown-target`）。

## 发送接口

```bash
curl http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"你好"}'
```

`outcome` 为 `sent`、`partial`、`unknown` 或 `failed`。只有确认 `sent` 才返回 HTTP 200 与 `ok: true`；`partial`/`unknown`/`failed` 返回 HTTP 502 并带上 outcome，绝不报告成功。稳定错误码包括 `not-enabled`、`unknown-bot`、`unknown-target`、`target-not-connected` 与 `invalid-request`。`unknown` 不要自动重试。

## 受众与重试

由心跳驱动的主动候选只会在明确的私聊（`direct`/`private`）目标快照上评估；群聊、频道、未知或空目标会在任何模型回合或候选创建前故障关闭。只有确认投递才记为 `sent`；精确的 `HEARTBEAT_OK` 记为取消。失败或 `unknown` 的主动召回最多重试 3 次，每次间隔 10 分钟，之后停止，不会无限循环。

## 会话同步

1. 开启 `mirror_user_input` / `deliver_model_answers`。
2. 目标勾选 `sync_session`。
3. 在会话中执行 `/delivery bind <bot_id> <target_id>`。

使用 `/delivery unbind` 解除。不要把会话绑定到正在回复该会话的同一聊天。
