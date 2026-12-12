# 企业微信自建应用

企业微信自建应用渠道通过 HTTP 回调接入 PicoClaw，支持文本、Markdown 回退、
入站图片/文件与出站媒体。

## 前提

- 企业微信自建应用，准备 `corp_id`、`agent_id`、`secret`。
- 在企微后台配置回调 `Token` 与 `EncodingAESKey`。
- 一个可访问网关 HTTP 服务的公网地址或反向代理。

## 配置

```json
{
  "channel_list": {
    "wecom_app": {
      "enabled": true,
      "type": "wecom_app",
      "allow_from": [],
      "settings": {
        "corp_id": "ww...",
        "agent_id": "1000002",
        "secret": "app-secret",
        "token": "callback-token",
        "encoding_aes_key": "43 位 EncodingAESKey",
        "webhook_path": "/webhook/wecom-app",
        "api_base_url": "https://qyapi.weixin.qq.com",
        "streaming": { "enabled": true },
        "send_thinking_message": true
      }
    }
  }
}
```

回调地址：`https://<你的域名>/webhook/wecom-app`。

## 行为说明

- GET 校验会验证 `msg_signature`、解密 `echostr` 并原样返回。
- POST 消息使用 AES-256-CBC 解密、校验 `corp_id`，先返回 `success` 再异步处理。
- 入站媒体使用应用 `access_token` 下载并写入统一媒体库。
- 长回复按 2048 字符分段；优先 Markdown，失败回退纯文本。
- `send_thinking_message` 会发送一次“正在思考中”；企微应用接口不支持消息编辑，
  流式仅在支持时按分段尽力实现。

密钥也可以放在 `.security.yml`，控制台不会回显。
