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
        "max_attachment_bytes": 10485760,
        "authserv_id": "mx.example.com",
        "allowed_auth_results": ["dmarc", "dkim", "spf"]
      }
    }
  }
}
```

## 行为说明

- 必须配置 `authserv_id`，声明本地邮件网关的可信 `Authentication-Results` 来源（`PICOCLAW_CHANNELS_EMAIL_AUTHSERV_ID`）。
- `allowed_auth_results` 中的每项（默认 `dmarc`、`dkim`、`spf`；`PICOCLAW_CHANNELS_EMAIL_ALLOWED_AUTH_RESULTS`）都必须报告 `pass`，且认证域名与规范化 `From` 域名对齐；SPF 仅按 `smtp.mailfrom` 校验。缺失、来自其他跳点或未对齐的认证结果会在进入受信会话前被拒绝，即使 `From` 地址命中 `allow_from`。
- `From` 头只接受单个格式正确的邮箱。
- 只处理 `UNSEEN` 邮件，处理成功后标记 `\Seen`。
- 首次启动记录当前 `UIDNEXT`，不回灌历史邮件。
- `allow_from` 在认证通过后按发件人邮箱限制。
- 优先读取 `text/plain`，缺失时从 HTML 粗略提取正文。
- 附件解码后写入统一媒体库并交给 Agent。
- 回复保留 `In-Reply-To` / `References` 以维持邮件线程。

## 说明

- 邮件网关必须添加可信的 `Authentication-Results` 头，不能信任远端发件人自带的值。
- `imap_tls` 使用隐式 TLS（通常 993）；`imap_starttls` 会在明文连接上升级 TLS。
- `smtp_ssl` 使用隐式 TLS（通常 465）；`smtp_starttls` 会在明文 SMTP 上升级 TLS。
- 最小 IMAP 客户端支持 `LOGIN`，未实现 `AUTHENTICATE PLAIN`。
- 密码请放在 `.security.yml` 或使用应用专用密码。
