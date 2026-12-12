---
id: email
title: Email
sidebar_label: Email
---

# Email (IMAP + SMTP)

Poll an IMAP folder for unseen mail and reply through SMTP. Text, HTML fallback
and attachments are supported.

## Configuration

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
        "password": "app-password",
        "from": "bot@example.com",
        "folder": "INBOX",
        "poll_interval_secs": 30
      }
    }
  }
}
```

## Behavior

- Processes `UNSEEN` messages and marks them `\Seen`.
- The first start records the current `UIDNEXT`; history is not backfilled.
- Attachments are stored in the shared media store.
- Replies keep `In-Reply-To` and `References`.
- `imap_tls`/`smtp_ssl` use implicit TLS (993/465 by default); `imap_starttls`/`smtp_starttls` upgrade plaintext connections.
