> 返回 [README](../../project/README.zh.md)

# 飞书

飞书（国际版名称：Lark）是字节跳动旗下的企业协作平台。它通过事件驱动的 Webhook 同时支持中国和全球市场。

## 配置

```json
{
  "channel_list": {
    "feishu": {
      "enabled": true,
      "type": "feishu",
      "app_id": "cli_xxx",
      "app_secret": "xxx",
      "encrypt_key": "",
      "verification_token": "",
      "allow_from": [],
      "is_lark": false
    }
  }
}
```

| 字段                  | 类型   | 必填 | 描述                                                                                             |
| --------------------- | ------ | ---- | ------------------------------------------------------------------------------------------------ |
| enabled               | bool   | 是   | 是否启用飞书频道                                                                                 |
| app_id                | string | 是   | 飞书应用的 App ID(以cli\_开头)                                                                   |
| app_secret            | string | 是   | 飞书应用的 App Secret                                                                            |
| encrypt_key           | string | 否   | 事件回调加密密钥                                                                                 |
| verification_token    | string | 否   | 用于Webhook事件验证的Token                                                                       |
| allow_from            | array  | 否   | 用户ID白名单，空表示所有用户                                                                     |
| random_reaction_emoji | array  | 否   | 随机添加的表情列表，空则使用默认 "Pin"                                                           |
| is_lark               | bool   | 否   | 是否使用 Lark 国际版域名（`open.larksuite.com`），默认为 `false`（使用飞书域名 `open.feishu.cn`） |

## 设置流程

1. 前往 [飞书开放平台](https://open.feishu.cn/)（国际版用户请前往 [Lark 开放平台](https://open.larksuite.com/)）创建应用程序
2. 获取 App ID 和 App Secret
3. 配置事件订阅和Webhook URL
4. 设置加密(可选,生产环境建议启用)
5. 将 App ID、App Secret、Encrypt Key 和 Verification Token(如果启用加密) 填入配置文件中
6. 自定义你希望 PicoClaw react 你消息时的表情（可选, Reference URL: [Feishu Emoji List](https://open.larkoffice.com/document/server-docs/im-v1/message-reaction/emojis-introduce))

## 平台限制

> ⚠️ **飞书通道不支持 32 位设备。** 飞书官方 SDK 仅提供 64 位构建，armv6 / armv7 / mipsle 等 32 位架构无法使用飞书通道。如需在 32 位设备上接入即时通讯，请改用 Telegram、Discord 或 OneBot 等通道。

## 流式展示

`step_push_mode` 控制任务过程的呈现方式：

| 值 | 行为 |
| --- | --- |
| `card`（默认） | 发送一张交互卡片，并在回答生成过程中持续更新。 |
| `live` | 打开飞书原生思考过程（COT）消息，追加 RUN/TEXT/REASONING 事件；COT 创建失败时自动回退到卡片模式。 |
| `messages` | 关闭流式，只发送最终回答。 |

`card`/`live` 需要 `streaming.enabled=true`。`reply_in_thread` 控制群聊线程回复，`card_menu` 开启 `/menu` 交互卡片。

## 1.1.0 话题与命令面板

- `auto_topic_on_mention`：群聊 @ 机器人时开启话题线程，后续同线程消息视为已提及。
- `native_command_panel`：让 `/menu` 卡片按钮执行命令，回调只接受菜单白名单命令。
- `assistant_center_card`：`/new` 后发送命令菜单卡片。
- 渠道级 `voice_enabled` 开启时，语音输入会提示模型用 `send_tts` 回复；TTS 不可用时回退文字。

## 引用消息

用户回复一条消息时，PicoClaw 会把一层引用消息作为当前 turn 的不可信参考数据传给模型：引用文字和作者会进入引用块，引用图片会下载并沿用现有图片限制，引用文件/语音/视频只保留类型和文件名。引用文字不会参与命令、审批或问题回答判定。
