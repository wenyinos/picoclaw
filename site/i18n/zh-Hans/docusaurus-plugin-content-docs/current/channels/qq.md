---
id: qq
title: QQ
---

# QQ

PicoClaw 通过 [QQ 开放平台](https://q.qq.com/) Bot API v2 接入 QQ 群聊与 C2C 单聊。默认使用 WebSocket，也可选 Webhook 模式。QQ 频道（Guild）不在本接入范围内。

## 设置流程

### 1. 创建机器人应用

1. 前往 [QQ 开放平台](https://q.qq.com/#)注册/登录
2. 点击 **创建应用** → 选择 **机器人**
3. 填写应用信息并提交审核

### 2. 获取凭据

1. 应用审核通过后，进入应用仪表盘
2. 在凭据页面复制 **AppID** 和 **AppSecret**

### 3. 配置沙箱模式

:::info
新创建的机器人默认处于 **沙箱模式**。必须先将测试用户和群添加到沙箱中，才能与机器人交互。
:::

1. 在应用仪表盘中，进入 **沙箱配置**
2. 将你的测试 QQ 用户添加到沙箱
3. 将测试群添加到沙箱
4. 在通过审核之前，机器人只会响应沙箱中的用户和群

### 4. 配置 PicoClaw

```json
{
  "channel_list": {
    "qq": {
      "enabled": true,
      "type": "qq",
      "allow_from": [],
      "reasoning_channel_id": "",
      "group_trigger": {
        "mention_only": true
      },
      "settings": {
        "app_id": "YOUR_APP_ID",
        "app_secret": "YOUR_APP_SECRET",
        "send_markdown": false,
        "receive_all_group_messages": false,
        "notify_group_events": false,
        "allowed_groups": [],
        "transport": "websocket",
        "webhook_path": "/webhook/qq"
      }
    }
  }
}
```

### 5. 运行

```bash
picoclaw gateway
```

Launcher 的 QQ 设置页已提供下列字段，无需手工编辑 JSON。

## 字段参考

| 字段 | 类型 | 必填 | 描述 |
| --- | --- | --- | --- |
| `app_id` | string | 是 | QQ 机器人 AppID |
| `app_secret` | string | 是 | QQ 机器人 AppSecret |
| `allow_from` | array | 否 | 用户 ID 白名单（空数组 = 允许所有用户） |
| `group_trigger` | object | 否 | 群聊触发设置（见[通用通道字段](../#通用通道字段)） |
| `reasoning_channel_id` | string | 否 | 将推理过程输出到单独的聊天 |
| `send_markdown` | bool | 否 | 使用 Markdown 而不是纯文本 |
| `receive_all_group_messages` | bool | 否 | 接收群内所有消息（`GROUP_MESSAGE_CREATE`），需要平台权限 |
| `notify_group_events` | bool | 否 | 把群/好友生命周期事件通知到会话 |
| `allowed_groups` | array | 否 | 可选的 QQ 群 OpenID 白名单；留空允许所有群。其他群的消息与定时任务会被忽略 |
| `transport` | string | 否 | `websocket`（默认）或 `webhook` |
| `webhook_path` | string | 否 | Webhook 模式在共享 gateway 上的路径（默认 `/webhook/qq`） |

## 工作原理

### 消息类型

PicoClaw 处理以下 QQ 机器人消息类型：

| 类型 | 场景 | 触发条件 |
| --- | --- | --- |
| **C2C** | 私聊（一对一） | 用户的任意消息 |
| **GroupAT** | 群聊 | 用户 @机器人 |
| **群全量** | 群聊 | `receive_all_group_messages=true` 时的所有消息，遵循 `group_trigger` |
| **互动** | 群聊/C2C | 按钮、快捷菜单或消息反馈回调 |

### 关键行为

- **群白名单**：`allowed_groups` 是可选的群 OpenID 白名单。留空允许所有群；其他群的消息、互动回调和定时任务会被拒绝。`group:<openid>` 这类会话作用域 ID 会在持久化和发送前归一化为裸 `group_openid`。
- **群聊默认 @提及**：AT 事件始终视为 mention；群全量消息遵循 `group_trigger`，未配置触发条件时会响应所有消息。
- **消息去重**：PicoClaw 跟踪已处理的消息 ID，防止重复处理
- **Token 自动刷新**：Bot SDK 自动管理 access token 的续期
- **WebSocket 模式**：使用 QQ Bot SDK 的 WebSocket 连接实现实时消息投递
- **被动回复**：回复复用入站 `msg_id`（或互动的 `event_id`）并递增 `msg_seq`

### 沙箱 vs 正式环境

| | 沙箱 | 正式环境 |
| --- | --- | --- |
| 访问范围 | 仅沙箱注册的用户/群 | 所有用户 |
| 启用条件 | 新机器人默认 | 审核通过后 |
| 用途 | 开发和测试 | 正式上线 |

## 消息操作与互动

除通用渠道接口外，`QQChannel` 还暴露 QQ 原生操作：

| 操作 | 方法 | 说明 |
| --- | --- | --- |
| 撤回消息 | `RecallMessage(ctx, chatID, messageID)` | 自动路由到群聊或 C2C 撤回 |
| 发送键盘 | `SendStructured` + `Keyboard` | 模板 ID 或自定义 rows |
| 发送 Markdown 模板 | `SendStructured` + `Markdown` | `custom_template_id` + `params` |
| 引用消息 | `SendStructured` + `Reference` | `message_reference` |
| 发送 Ark/Embed | `SendStructured` + `Ark` / `Embed` | 需要平台能力 |

按钮与快捷菜单回调以 `INTERACTION_CREATE` 到达。type 11（内联键盘）与 type 12（快捷菜单）会调用 `PUT /interactions/{id}` 回应；`button_data` 或 `feature_id` 作为普通用户输入进入 agent。type 13（消息反馈）只记录日志，不回复。互动事件仍经过 `allow_from` 与群触发过滤。

## 生命周期事件

`notify_group_events=true` 时，PicoClaw 会尽力发送以下通知：

- 机器人入群/退群；
- 群成员加入/退出；
- 入群申请；
- C2C 与群消息接收开启/关闭；
- 好友添加/删除。

通知是主动消息，不是被动回复；不会进入长期记忆自动抽取。`GROUP_DEL_ROBOT` 只写日志，因为机器人已经退群。

## 语音回复

所有渠道默认关闭语音。先在后台上“语音”页配置 MiMo、Qwen-Audio-TTS 或 Voice Studio，再在 QQ 渠道页开启“允许语音回复”。

`send_tts` 生成非流式 MP3。1.1.2 起原始 MP3（经过完整 MP3 结构校验，不只是文件头前缀）直接作为 QQ `file_type=3` 语音上传；平台拒绝时按文件发送。旧配置中的 SILK 字段（`voice_silk_enabled`、`voice_max_seconds`）为兼容而保留并被忽略，不存在 SILK 转换路径。开启语音不会把每条助手回复自动转成音频。

QQ 入站语音只使用平台提供的 `asr_refer_text`。字段缺失或为空时直接回复“没听清，再说一遍”，不下载 SILK/WAV，也不运行本地 ASR。

## Webhook 模式

设置 `transport: "webhook"`，并在 QQ 开放平台配置回调地址。共享 gateway HTTP 服务必须运行；QQ 仅允许 80、443、8080、8443 端口。处理器会：

1. 使用 AppSecret 派生 Ed25519 密钥回应 `op=13` 验证；
2. 校验 `X-Bot-Appid`，并要求有效的 `X-Signature-Ed25519` 签名；
3. 先确认事件，再异步分发。

WebSocket 与 Webhook 模式互斥。

## 不支持

QQ 频道（Guild）、频道/身份组/权限管理、群管理写接口、群/C2C 表情回应与历史消息均未接入。

## 原生菜单

在 QQ 渠道设置中开启 `menu_keyboard: true` 后，`/menu` 会返回原生 QQ 键盘。按钮点击通过交互回调回传命令文本，仍然受正常命令权限约束。

## 引用消息

用户回复一条消息时，PicoClaw 会把一层引用消息作为当前 turn 的不可信参考数据传给模型：引用文字和作者会进入引用块，引用图片会下载并沿用现有图片限制，引用文件/语音/视频只保留类型和文件名。引用文字不会参与命令、审批或问题回答判定。
