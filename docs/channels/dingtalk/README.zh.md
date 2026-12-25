> 返回 [README](../../project/README.zh.md)

# 钉钉

钉钉是阿里巴巴的企业通讯平台，在中国职场中广受欢迎。它采用流式 SDK 来维持持久连接。

## 配置

```json
{
  "channel_list": {
    "dingtalk": {
      "enabled": true,
      "type": "dingtalk",
      "client_id": "YOUR_CLIENT_ID",
      "client_secret": "YOUR_CLIENT_SECRET",
      "allow_from": []
    }
  }
}
```

| 字段          | 类型   | 必填 | 描述                             |
| ------------- | ------ | ---- | -------------------------------- |
| enabled       | bool   | 是   | 是否启用钉钉频道                 |
| client_id     | string | 是   | 钉钉应用的 Client ID             |
| client_secret | string | 是   | 钉钉应用的 Client Secret         |
| allow_from    | array  | 否   | 用户ID白名单，空表示允许所有用户 |

## 设置流程

1. 前往 [钉钉开放平台](https://open.dingtalk.com/)
2. 创建一个企业内部应用
3. 从应用设置中获取 Client ID 和 Client Secret
4. 配置OAuth和事件订阅(如需要)
5. 将 Client ID 和 Client Secret 填入配置文件中

## 1.1.0 回复格式与菜单

- `reply_format`：`card`（默认，Markdown）或 `text`（只发纯文本）。
- `card_menu`：配置 `card_template_id` 与 `robot_code` 后把 `/menu` 渲染为 AI 卡片；失败回退文字菜单。

## 引用消息

本渠道暂不支持把引用原文传给模型；当前 turn 只能看到用户本次回复的正文。后续接入条件见 `docs/design/im-reply-reference-followup.zh.md`。
