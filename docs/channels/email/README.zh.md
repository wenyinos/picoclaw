# 邮件（IMAP + SMTP）

邮件渠道通过 IMAP 轮询未读邮件，并通过 SMTP 回复，支持文本、HTML 回退与附件。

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
        "subject_prefix": "[PicoClaw] ",
        "max_attachment_bytes": 10485760
      }
    }
  }
}
```

## 行为说明

- 只处理 `UNSEEN` 邮件，处理成功后标记 `\Seen`。
- 首次启动记录当前 `UIDNEXT`，不回灌历史邮件。
- `allow_from` 按发件人邮箱限制。
- 优先读取 `text/plain`，缺失时从 HTML 粗略提取正文。
- 附件解码后写入统一媒体库并交给 Agent。
- 回复保留 `In-Reply-To` / `References` 以维持邮件线程。

## 说明

- `imap_tls` 使用隐式 TLS（通常 993）；`imap_starttls` 会在明文连接上升级 TLS。
- `smtp_ssl` 使用隐式 TLS（通常 465）；`smtp_starttls` 会在明文 SMTP 上升级 TLS。
- 最小 IMAP 客户端支持 `LOGIN`，未实现 `AUTHENTICATE PLAIN`。
- 密码请放在 `.security.yml` 或使用应用专用密码。
