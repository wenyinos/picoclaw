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
        "poll_interval_secs": 30,
        "authserv_id": "mx.example.com",
        "allowed_auth_results": ["dmarc", "dkim", "spf"]
      }
    }
  }
}
```

## Behavior

- **Sender authentication fails closed**: inbound mail is accepted only when an `Authentication-Results` header from the configured trusted `authserv_id` reports every required method (`allowed_auth_results`, default `["dmarc","dkim","spf"]`) as `pass` and aligned with the canonical `From` domain. Alignment checks DMARC `header.from`, DKIM `header.d`/`header.i`, and SPF `smtp.mailfrom` (envelope sender) against the From domain. A missing `authserv_id`, missing trusted header, non-pass result or unaligned domain is ignored and never reaches the agent/private session. The `From` header is parsed as a single mailbox; display names are not used as identity.
- Processes `UNSEEN` messages and marks them `\Seen`.
- The first start records the current `UIDNEXT`; history is not backfilled.
- Attachments are stored in the shared media store.
- Replies keep `In-Reply-To` and `References`.
- `imap_tls`/`smtp_ssl` use implicit TLS (993/465 by default); `imap_starttls`/`smtp_starttls` upgrade plaintext connections.
