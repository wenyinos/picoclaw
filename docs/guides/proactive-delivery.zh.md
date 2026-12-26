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

重载会原子地应用这些开关：运行中的服务、HTTP 门禁和会话同步门禁一起更新；关闭后新的发送会被拒绝，不需要等到重启。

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

目标保存在 `<workspace>/proactive-targets.json`（0600）。文件带单调递增的 generation，写入使用跨进程锁；每次读取都会从磁盘刷新，因此控制台或其他进程新增、修改、删除目标会立即生效，并发写入不会复活已删除记录。遇到更高版本且不支持的注册表格式会拒绝，不会静默降级。

## 发送接口

```bash
curl -sS http://127.0.0.1:18790/api/proactive/send \
  -H "Authorization: Bearer $PICOCLAW_GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"bot_id":"telegram","target_id":"tgt_0123456789abcdef","text":"你好","format":"plain"}'
```

Gateway token 位于运行中 Gateway 的 PID 文件 `.picoclaw.pid`。`format` 为
`plain` 或 `markdown`；不支持 Markdown 的渠道会降级为纯文本。成功投递返回
HTTP 200 与 `outcome=sent`。投递结果分为 `sent`、`partial`、`failed` 与
`unknown`；只有 `sent` 返回 200/`ok:true`，其他结果返回 HTTP 502 并携带实际
`outcome`。`unknown` 表示平台可能已送达，调用方不得盲目重试。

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
该会话的聊天，否则会重复发送；群聊目标不支持同步。关闭全局开关或目标后，有效绑定
会立即失效；不再获授权的镜像发送不会重试。

## 心跳护栏

心跳投递仅限私聊/直聊。PicoClaw 从同一个状态快照读取最近渠道、chat ID 与 chat
type；chat type 为空或未知、群聊/频道、内部渠道都会在创建任何模型回合或主动候选
之前被跳过。心跳回合不会写回“最近入站”渠道/聊天，因此不能把历史群聊变成私聊
投递目标。失败或结果未知的主动候选最多重试 3 次，间隔 10 分钟（`retry:1`…
`retry:3`）；只有去除空白后文本恰好为 `HEARTBEAT_OK` 才视为静默。普通心跳回复与
其他发送共用确认终态路径，`partial`、`failed`、`unknown` 不会报成已发送。

### 勿扰时段（`heartbeat.quiet_hours`）

在每日指定本地时间窗口内抑制主动心跳检查与主动关怀发送：

```json
{
  "heartbeat": {
    "quiet_hours": {
      "enabled": true,
      "start": "23:00",
      "end": "07:30",
      "timezone": "Asia/Shanghai"
    }
  }
}
```

`start` 与 `end` 使用 `HH:MM` 格式（`00:00`–`23:59`，支持跨午夜区间）。
`timezone` 为可选 IANA 时区名；留空时默认使用宿主本地时区。

### 多目标私聊主动关怀与纪念日扫描（1.3.5）

- **多目标私聊主动关怀**：主动关怀会评估所有符合条件的 private/direct 目标，不再局限于单一最近入站渠道；群聊、频道、空/未知 `chat_type` 与内部渠道始终严格排除。
- **生日/纪念日年度循环扫描**：支持生日与纪念日的年度循环扫描，并可通过 `memory.proactive_anniversary_advance_days` 配置提前提醒天数。

## 限制

- 失败/重启场景下为至少一次语义；`unknown` 结果不要自动重试。
- 平台权限与配额仍然生效。
- HTTP 接口只在 Gateway 进程提供，不在 Launcher 进程。
- Evolution 的模型调用独立于主动投递；只有设置 `evolution.llm_enabled` 与
  `evolution.llm_allowed_receivers` 后才允许外发，详见配置指南。
