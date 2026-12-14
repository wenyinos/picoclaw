---
id: email
title: 邮件
sidebar_label: 邮件
---

# 邮件（IMAP + SMTP）

通过 IMAP 轮询未读邮件，并通过 SMTP 回复，支持文本、HTML 回退与附件。

## 配置

```json
{
  "channel_list": {
    "email": {
      "enabled": true,
      "type": "email",
      "allow_from": ["boss@example.com"],
      "settings": {
        "imap_host": "imap.example.com",
        "imap_port": 993,
        "imap_tls": true,
        "smtp_host": "smtp.example.com",
        "smtp_port": 465,
        "smtp_ssl": true,
        "username": "bot@example.com",
        "password": "应用专用密码",
        "from": "bot@example.com",
        "folder": "INBOX",
        "poll_interval_secs": 30,
        "authserv_id": "mx.example.com",
        "allowed_auth_results": ["dmarc", "dkim", "spf"]
      }
    }
  }
}
```

## 行为说明

- **发件人认证故障关闭**：入站邮件只有在配置了可信 `authserv_id`，且来自该服务的 `Authentication-Results` 中每个必需方法（`allowed_auth_results`，默认 `["dmarc","dkim","spf"]`）均为 `pass` 并与规范化 `From` 域对齐时才会被接收。对齐规则为 DMARC `header.from`、DKIM `header.d`/`header.i`、SPF `smtp.mailfrom`（信封发件人）与 From 域一致。未配置 `authserv_id`、缺少可信头、认证未通过或域不对齐都会被忽略，不会进入 Agent 或私聊会话。`From` 头按单个邮箱解析，显示名不作为身份。
- 只处理 `UNSEEN` 邮件并标记 `\Seen`。
- 首次启动记录当前 `UIDNEXT`，不回灌历史。
- 附件写入统一媒体库。
- 回复保留 `In-Reply-To` / `References`。
- `imap_tls` / `smtp_ssl` 使用隐式 TLS（默认 993/465）；`imap_starttls` / `smtp_starttls` 可升级明文连接。
