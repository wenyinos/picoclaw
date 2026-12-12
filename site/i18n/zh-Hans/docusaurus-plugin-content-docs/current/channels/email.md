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
        "poll_interval_secs": 30
      }
    }
  }
}
```

## 行为说明

- 只处理 `UNSEEN` 邮件并标记 `\Seen`。
- 首次启动记录当前 `UIDNEXT`，不回灌历史。
- 附件写入统一媒体库。
- 回复保留 `In-Reply-To` / `References`。
- `imap_tls` / `smtp_ssl` 使用隐式 TLS（默认 993/465）；`imap_starttls` / `smtp_starttls` 可升级明文连接。
