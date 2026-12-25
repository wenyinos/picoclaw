# Matrix

Matrix 渠道使用 Client-Server API 长轮询，支持文本、HTML 格式、线程、媒体上传下载、
编辑式流式、typing 与 reaction。

## 配置

```json
{
  "channel_list": {
    "matrix": {
      "enabled": true,
      "type": "matrix",
      "allow_from": [],
      "settings": {
        "homeserver": "https://matrix.org",
        "user_id": "@picoclaw:matrix.org",
        "access_token": "syt_...",
        "e2ee_mode": "off",
        "threads_mode": "inherit",
        "trigger_on_reply": "never",
        "sync_store_path": "matrix-sync.json"
      }
    }
  }
}
```

如果未填 `access_token`，可填写 `password`，PicoClaw 会用 `m.login.password` 登录。

## 行为说明

- 群房间只有明确提及（用户 ID localpart）或命令才会响应；`trigger_on_reply`
  可选 `never`、`any`、`bot-only`。
- 私聊每条消息都响应。
- 消息以 `m.text` 发送并提供 HTML 回退；线程回复使用 `m.relates_to` 的
  `rel_type: m.thread`。
- 图片/文件通过媒体接口上传；图片被拒绝时降级为 `m.file`。
- 编辑使用 `m.replace`；流式先发占位消息，再节流编辑。
- sync token 保存在 `sync_store_path`（0600）。

## E2EE

`e2ee_mode` 支持 `off`、`optional`、`required`。加密房间通过纯 Go 的 goolm
实现 Olm/Megolm；默认构建已包含 `goolm` 标签。

- `optional`：能初始化加密时启用，失败则继续明文房间。
- `required`：加密初始化失败时拒绝启动。
- 加密存储写入 `crypto_database_path`（默认 `<workspace>/matrix-crypto.gob`，
  权限 0600）。`crypto_passphrase` 控制 pickle key；为空时使用由 token 派生的
  密钥并记录警告。
- 1.1.0 的加密房间支持 text、notice、image、file、audio、video 事件。媒体使用 AES-256-CTR 加密后上传为密文，事件携带 `file` 对象而不是
  明文 `url`；明文媒体事件会在加密前被拒绝，保证附件不会以明文发出。
- 不提供设备验证、密钥备份、SSSS 或交叉签名 UI。

## 引用消息

本渠道暂不支持把引用原文传给模型；当前 turn 只能看到用户本次回复的正文。后续接入条件见 `docs/design/im-reply-reference-followup.zh.md`。
