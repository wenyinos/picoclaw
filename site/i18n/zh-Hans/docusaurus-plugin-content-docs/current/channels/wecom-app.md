---
id: wecom-app
title: 企业微信应用
sidebar_label: 企业微信应用
---

# 企业微信自建应用

通过 HTTP 回调接入企业微信自建应用，支持文本、Markdown 回退、入站图片/文件与出站媒体。

## 配置

```json
{
  "channel_list": {
    "wecom_app": {
      "enabled": true,
      "type": "wecom_app",
      "settings": {
        "corp_id": "ww...",
        "agent_id": "1000002",
        "secret": "应用 Secret",
        "token": "回调 Token",
        "encoding_aes_key": "43 位 EncodingAESKey",
        "webhook_path": "/webhook/wecom-app",
        "api_base_url": "https://qyapi.weixin.qq.com",
        "send_thinking_message": true
      }
    }
  }
}
```

回调地址：`https://<你的域名>/webhook/wecom-app`。

## 行为说明

- GET 校验签名并解密 `echostr`。
- POST 使用 AES-256-CBC 解密、校验 `corp_id`，先返回 `success` 再异步处理。
- 长回复按 2048 字符分段，Markdown 失败回退纯文本。
- 媒体通过企微素材接口收发。
- 企微应用接口不支持编辑消息，流式仅为分段尽力实现。
