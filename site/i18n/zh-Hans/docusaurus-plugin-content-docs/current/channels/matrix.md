---
id: matrix
title: Matrix
sidebar_label: Matrix
---

# Matrix

Matrix 使用 Client-Server API 长轮询，支持文本、HTML、线程、媒体、编辑式流式、
typing 与 reaction。

## 配置

```json
{
  "channel_list": {
    "matrix": {
      "enabled": true,
      "type": "matrix",
      "settings": {
        "homeserver": "https://matrix.org",
        "user_id": "@picoclaw:matrix.org",
        "access_token": "syt_...",
        "e2ee_mode": "off",
        "threads_mode": "inherit",
        "trigger_on_reply": "never"
      }
    }
  }
}
```

也可以用 `password` 代替 `access_token`，通过 `m.login.password` 登录。

## 行为说明

- 群房间只响应提及或命令；私聊响应全部消息。
- 线程回复使用 `m.relates_to` 的 `rel_type: m.thread`。
- 图片/文件走媒体接口，图片被拒绝时降级 `m.file`。
- 流式先发占位消息，再节流编辑。

## E2EE

`e2ee_mode` 支持 `off`、`optional`、`required`。加密房间通过纯 Go 的 goolm
实现 Olm/Megolm（默认构建已包含）。

- `optional`：能初始化加密时启用，失败继续明文房间；`required` 初始化失败时拒绝启动。
- 加密存储写入 `crypto_database_path`（默认 `<workspace>/matrix-crypto.gob`，
  权限 0600）。`crypto_passphrase` 控制 pickle key；为空时使用 token 派生密钥并告警。
- 1.1.0 的加密房间支持 text、notice、image、file、audio、video 事件。媒体使用 AES-256-CTR 加密后上传为密文，事件携带 `file` 对象而不是明文
  `url`；明文媒体会在加密前被拒绝。
- 不提供设备验证、密钥备份、SSSS 或交叉签名 UI。

## 引用消息

本渠道暂不支持把引用原文传给模型；当前 turn 只能看到用户本次回复的正文。后续接入条件见 `docs/design/im-reply-reference-followup.zh.md`。
